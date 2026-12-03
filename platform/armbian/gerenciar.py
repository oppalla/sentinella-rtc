#!/usr/bin/env python3
"""Renderiza e instala integracao systemd do viewer sem alterar o gravador."""
import argparse
import getpass
import hashlib
import json
import os
from pathlib import Path
import secrets
import shutil
import stat
import struct
import subprocess
import sys
from string import Template

from settings import load

HERE = Path(__file__).resolve().parent
RUNTIME_FILES = ['settings.py', 'aguardar-nvr.py', 'proteger-viewer.py',
                 'recuperar-automatico.py', 'executar-com-credencial.py', 'LICENSE']


def command(args, **kwargs):
    return subprocess.run(args, check=True, timeout=300, **kwargs)


def units(config):
    base = config['unit_base']
    names = {'viewer.service.in': base + '.service',
             'guard.service.in': base + '-protecao.service',
             'recovery.service.in': base + '-recuperacao.service',
             'recovery.timer.in': base + '-recuperacao.timer'}
    return {name: Template((HERE / source).read_text()).substitute(config)
            for source, name in names.items()}


def render(config, target):
    target.mkdir(parents=True, exist_ok=True)
    for name, text in units(config).items():
        (target / name).write_text(text, encoding='utf-8', newline='\n')
    (target / 'runtime.json').write_text(json.dumps(config, indent=2) + '\n', encoding='utf-8')


def root():
    if os.name != 'posix' or os.geteuid() != 0:
        raise RuntimeError('Esta acao exige root em Linux com systemd')


def digest(data):
    return hashlib.sha256(data).hexdigest()


def binary(path, expected):
    if path.is_symlink():
        raise RuntimeError('Binario symlink recusado')
    data = path.read_bytes()
    if digest(data) != expected.lower():
        raise RuntimeError('SHA256 diverge')
    if len(data) < 52 or data[:6] != b'\x7fELF\x01\x01' or struct.unpack_from('<H', data, 18)[0] != 40:
        raise RuntimeError('ELF32 ARM little-endian requerido')
    offset = struct.unpack_from('<I', data, 28)[0]
    width, count = struct.unpack_from('<HH', data, 42)
    if width < 32 or offset + width * count > len(data):
        raise RuntimeError('Tabela ELF invalida')
    if any(struct.unpack_from('<I', data, offset + i * width)[0] == 3 for i in range(count)):
        raise RuntimeError('Interpretador dinamico inesperado')
    return data


def directory(path, uid=0, gid=0, mode=0o755):
    # Os destinos e todos os ancestrais precisam impedir redirecionamento por symlink.
    for parent in reversed([path, *path.parents][:-1]):
        if parent.is_symlink():
            raise RuntimeError('Symlink em caminho de instalacao')
        if parent.exists() and (parent.stat().st_uid != 0 or parent.stat().st_mode & 0o022):
            if parent != path or parent.stat().st_uid != uid or stat.S_IMODE(parent.stat().st_mode) != mode:
                raise RuntimeError('Diretorio existente sem identidade/permissoes esperadas')
    if not path.exists():
        path.mkdir(parents=True, mode=mode)
        os.chown(path, uid, gid)
        path.chmod(mode)
    info = path.stat()
    if not path.is_dir() or info.st_uid != uid or stat.S_IMODE(info.st_mode) != mode:
        raise RuntimeError('Diretorio existente incompativel')


def write_owned(path, data, mode=0o644):
    if os.path.lexists(path):
        info = path.lstat()
        if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022 or path.read_bytes() != data:
            raise RuntimeError('Arquivo existente divergente; preservar e revisar: ' + str(path))
        return
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, mode)
    os.fchmod(fd, mode)
    with os.fdopen(fd, 'wb') as output:
        output.write(data)
        output.flush()
        os.fsync(output.fileno())


def install(config, args):
    root()
    import pwd
    import grp
    loaded = command(['systemctl', 'show', config['nvr_unit'], '-p', 'LoadState', '--value'], capture_output=True, text=True)
    if loaded.stdout.strip() != 'loaded':
        raise RuntimeError('Unidade do gravador ausente')
    nvr = pwd.getpwnam(config['nvr_user'])
    try:
        account = pwd.getpwnam(config['viewer_user'])
    except KeyError:
        command(['useradd', '--system', '--user-group', '--no-create-home',
                 '--home-dir', config['state'], '--shell', '/usr/sbin/nologin', config['viewer_user']])
        account = pwd.getpwnam(config['viewer_user'])
    if account.pw_uid == 0 or account.pw_dir != config['state'] or account.pw_shell not in ['/usr/sbin/nologin', '/sbin/nologin']:
        raise RuntimeError('Conta dedicada sem login requerida')
    if grp.getgrnam(config['viewer_user']).gr_gid != account.pw_gid or grp.getgrnam(config['nvr_user']).gr_gid != nvr.pw_gid:
        raise RuntimeError('Contas devem ter grupos primarios homonimos')
    payload = {'sentinella-rtc': binary(args.gateway, args.gateway_sha256),
               'go2rtc-viewer-armv7': binary(args.engine, args.engine_sha256)}
    prefix, helpers = Path(config['prefix']), Path(config['helpers'])
    directory(prefix)
    directory(helpers)
    directory(Path(config['state']), account.pw_uid, account.pw_gid, 0o700)
    directory(Path(config['guard_state']), nvr.pw_uid, nvr.pw_gid, 0o700)
    release = prefix / 'releases' / args.release
    directory(release)
    for name, data in payload.items():
        write_owned(release / name, data, 0o755)
    for name in ['LICENSE', 'LICENSE-go2rtc.txt', 'LICENCAS-DEPENDENCIAS.txt']:
        write_owned(release / name, (HERE / name).read_bytes())
    current = prefix / 'current'
    if os.path.lexists(current):
        if not current.is_symlink() or current.resolve() != release.resolve():
            raise RuntimeError('Release atual diferente; upgrade requer plano proprio')
    else:
        current.symlink_to(release, target_is_directory=True)
    files = {}
    for name in RUNTIME_FILES:
        files[helpers / name] = (HERE / name).read_bytes()
    files[helpers / 'runtime.json'] = (json.dumps(config, indent=2) + '\n').encode()
    for name, text in units(config).items():
        files[Path('/etc/systemd/system') / name] = text.encode()
    # Recusa divergencias antes de modificar unidades existentes.
    for path, data in files.items():
        if os.path.lexists(path) and (path.is_symlink() or path.read_bytes() != data):
            raise RuntimeError('Destino divergente: ' + str(path))
    for path, data in files.items():
        write_owned(path, data)
    key = Path(config['credential'])
    if not key.exists():
        directory(key.parent, mode=0o700)
        temporary = key.parent / ('.sentinella-' + secrets.token_hex(8))
        try:
            command(['systemd-creds', 'encrypt', '--with-key=host', '--name=sentinella.key', '-', str(temporary)],
                    input=secrets.token_bytes(32), capture_output=True)
            temporary.chmod(0o600)
            os.link(temporary, key)
        finally:
            temporary.unlink(missing_ok=True)
    info = key.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
        raise RuntimeError('Envelope de credencial inseguro')
    decrypted = command(['systemd-creds', 'decrypt', '--name=sentinella.key', str(key), '-'], capture_output=True)
    if len(decrypted.stdout) != 32:
        raise RuntimeError('Envelope de credencial invalido')
    decrypted = None
    manifest = {'config': config, 'files': {str(p): digest(d) for p, d in files.items()},
                'binary_sha256': {n: digest(d) for n, d in payload.items()}}
    write_owned(prefix / 'installation.json', (json.dumps(manifest, indent=2) + '\n').encode())
    command(['systemd-analyze', 'verify', *[str(Path('/etc/systemd/system') / name) for name in units(config)]])
    command(['systemctl', 'daemon-reload'])
    print('INSTALADO. Executar setup e start apos conferir a configuracao.')


def setup(config):
    root()
    if not sys.stdin.isatty():
        raise RuntimeError('Setup exige terminal interativo')
    state = Path(config['state'])
    if any((state / name).exists() for name in ['vault.enc', 'tls.enc']):
        raise RuntimeError('Estado privado existente; conservar para revisao')
    password = getpass.getpass('Senha web (minimo 12 caracteres): ')
    if len(password) < 12 or len(password.encode()) > 1024 or password != getpass.getpass('Repita a senha web: '):
        raise RuntimeError('Senha invalida ou divergente')
    cameras = []
    for camera in config['cameras']:
        print('Credenciais locais da camera ' + camera['id'])
        user = getpass.getpass('Usuario (entrada oculta): ')
        secret = getpass.getpass('Senha (entrada oculta): ')
        if secret != getpass.getpass('Repita a senha: '):
            raise RuntimeError('Senhas da camera divergentes')
        cameras.append(dict(camera, user=user, password=secret))
    payload = json.dumps({'viewerPassword': password, 'cameras': cameras}).encode()
    name = config['unit_base'] + '-setup-' + secrets.token_hex(4)
    options = ['User=' + config['viewer_user'], 'Group=' + config['viewer_user'],
               'LoadCredentialEncrypted=sentinella.key:' + config['credential'],
               'RuntimeDirectory=' + name, 'RuntimeDirectoryMode=0700', 'UMask=0077',
               'WorkingDirectory=' + config['state'], 'NoNewPrivileges=yes', 'PrivateTmp=yes',
               'ProtectSystem=strict', 'ProtectHome=yes', 'LimitCORE=0',
               'ReadWritePaths=' + config['state'] + ' /run/' + name,
               'RuntimeMaxSec=90', 'TimeoutStopSec=10', 'KillMode=control-group']
    args = ['systemd-run', '--quiet', '--wait', '--pipe', '--collect', '--service-type=exec', '--unit=' + name]
    for option in options:
        args.extend(['-p', option])
    args.extend(['--', '/usr/bin/python3', config['helpers'] + '/executar-com-credencial.py',
                 '--runtime-dir', '/run/' + name, '--', config['prefix'] + '/current/sentinella-rtc',
                 'setup', '--data-dir', config['state']])
    try:
        command(args, input=payload, capture_output=True)
    finally:
        subprocess.run(['systemctl', 'stop', name + '.service'], capture_output=True, timeout=30)
        payload = password = cameras = secret = user = None
    print('COFRE_CONFIGURADO')


def verify(config, ca):
    import ssl
    import urllib.error
    import urllib.request
    base = config['unit_base']
    statuses = {}
    for name in [base + '.service', base + '-protecao.service', base + '-recuperacao.timer', config['nvr_unit']]:
        result = subprocess.run(['systemctl', 'is-active', name], capture_output=True, text=True, timeout=15)
        statuses[name] = result.stdout.strip()
    # TLS validado contra a CA publica gerada pelo gateway.
    if ca is None or not ca.is_file():
        raise RuntimeError('--ca deve indicar a CA publica conferida pelo operador')
    context = ssl.create_default_context(cafile=str(ca))
    codes = {}
    for route in ['/', '/api/cameras']:
        try:
            with urllib.request.urlopen('https://' + config['listen'] + route, context=context, timeout=10) as response:
                codes[route] = response.status
        except urllib.error.HTTPError as error:
            codes[route] = error.code
    report = {'services': statuses, 'https': codes}
    print(json.dumps(report, indent=2))
    if any(value != 'active' for value in statuses.values()) or codes != {'/': 200, '/api/cameras': 401}:
        raise RuntimeError('Verificacao operacional falhou')


def rollback(config):
    root()
    base = config['unit_base']
    command(['systemctl', 'disable', '--now', base + '-recuperacao.timer'])
    command(['systemctl', 'stop', base + '-recuperacao.service'])
    command(['systemctl', 'disable', '--now', base + '.service', base + '-protecao.service'])


def remove(config):
    root()
    manifest = json.loads((Path(config['prefix']) / 'installation.json').read_text())
    if manifest['config'] != config:
        raise RuntimeError('Configuracao difere da instalacao')
    allowed = {Path(config['helpers']) / name for name in [*RUNTIME_FILES, 'runtime.json']}
    allowed.update(Path('/etc/systemd/system') / name for name in units(config))
    if set(map(Path, manifest['files'])) != allowed:
        raise RuntimeError('Manifesto de remocao divergente')
    for path, expected in manifest['files'].items():
        p = Path(path)
        if os.path.lexists(p) and (p.is_symlink() or digest(p.read_bytes()) != expected):
            raise RuntimeError('Arquivo alterado; preservar para revisao')
    rollback(config)
    for path in manifest['files']:
        Path(path).unlink(missing_ok=True)
    command(['systemctl', 'daemon-reload'])
    print('INTEGRACAO_REMOVIDA. Estado, chave, releases e manifesto preservados.')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['render', 'install', 'setup', 'start', 'verify', 'rollback', 'remove'])
    parser.add_argument('--config', type=Path, required=True)
    parser.add_argument('--output', type=Path)
    parser.add_argument('--gateway', type=Path)
    parser.add_argument('--gateway-sha256')
    parser.add_argument('--engine', type=Path)
    parser.add_argument('--engine-sha256')
    parser.add_argument('--ca', type=Path)
    parser.add_argument('--release', default='0.6.3-audit.1')
    args = parser.parse_args()
    if not args.release or any(c not in 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-_' for c in args.release) or args.release in ['.', '..']:
        parser.error('Release invalido')
    config = load(args.config)
    if args.action == 'render':
        if args.output is None:
            parser.error('--output requerido')
        render(config, args.output)
    elif args.action == 'install':
        if not all([args.gateway, args.engine, args.gateway_sha256, args.engine_sha256]):
            parser.error('Binarios e hashes requeridos')
        install(config, args)
    elif args.action == 'start':
        root()
        command(['systemctl', 'enable', '--now', config['unit_base'] + '.service', config['unit_base'] + '-recuperacao.timer'])
    elif args.action == 'verify':
        verify(config, args.ca)
    else:
        {'setup': setup, 'rollback': rollback, 'remove': remove}[args.action](config)


if __name__ == '__main__':
    try:
        main()
    except (Exception, KeyboardInterrupt):
        print('ACAO_FALHOU. Preservar o estado e conferir configuracao e journal. Nenhum segredo foi impresso.', file=sys.stderr)
        raise SystemExit(1)
