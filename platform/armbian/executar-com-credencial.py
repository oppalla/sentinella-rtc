#!/usr/bin/env python3
"""Adapta credencial systemd root/ACL para chave0400 em runtime privado tmpfs.

O gateway continua estrito: nunca recebe chave em argv/env nem aceita cofre aberto.
Este processo e substituido pelo gateway via exec; RuntimeDirectory limpa a copia.
"""
import argparse
import os
from pathlib import Path
import stat
import sys


def execute(runtime, command, credential='sentinella.key'):
    os.umask(0o077)
    source_dir = Path(os.environ.get('CREDENTIALS_DIRECTORY', ''))
    if (not source_dir.is_absolute() or source_dir.parent != Path('/run/credentials')
            or not source_dir.name.startswith('sentinella-') or source_dir.is_symlink()):
        raise RuntimeError('Credencial deve ser entregue pelo systemd na unidade esperada')
    parent = source_dir.stat()
    if parent.st_uid != 0 or stat.S_IMODE(parent.st_mode) not in [0o500, 0o550]:
        raise RuntimeError('Diretorio systemd com permissoes inesperadas')
    if runtime.parent != Path('/run') or not runtime.name.startswith('sentinella-') or runtime.is_symlink():
        raise RuntimeError('Runtime privado fora do caminho esperado')
    info = runtime.stat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o700:
        raise RuntimeError('Runtime deve ser0700 da conta do servico')
    mounts = []
    for line in Path('/proc/self/mountinfo').read_text().splitlines():
        left, right = line.split(' - ', 1)
        mount = Path(left.split()[4])
        if runtime == mount or runtime.is_relative_to(mount):
            mounts.append((len(str(mount)), right.split()[0]))
    if not mounts or max(mounts)[1] not in ['tmpfs', 'ramfs']:
        raise RuntimeError('Runtime deve estar em filesystem de memoria')
    fd = os.open(source_dir / credential, os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC)
    with os.fdopen(fd, 'rb') as f:
        info = os.fstat(f.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid not in [0, os.geteuid()]
                or stat.S_IMODE(info.st_mode) not in [0o400, 0o440]):
            raise RuntimeError('Arquivo systemd inseguro')
        key = f.read(33)
    if len(key) != 32:
        raise RuntimeError('Chave deve ter32bytes')
    target_dir = runtime / 'gateway-credentials'
    target_dir.mkdir(mode=0o700)
    target = target_dir / credential
    fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC, 0o400)
    with os.fdopen(fd, 'wb') as f:
        f.write(key)
        f.flush()
        os.fsync(f.fileno())
    key = None
    env = dict(os.environ, CREDENTIALS_DIRECTORY=str(target_dir))
    if not command or not Path(command[0]).is_absolute():
        raise RuntimeError('Executavel deve ter caminho absoluto')
    os.execve(command[0], command, env)


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--runtime-dir', type=Path, required=True)
    p.add_argument('--credential-name', default='sentinella.key', choices=['sentinella.key', 'sentinella-test.key'])
    p.add_argument('command', nargs=argparse.REMAINDER)
    args = p.parse_args()
    command = args.command[1:] if args.command[:1] == ['--'] else args.command
    try:
        execute(args.runtime_dir, command, args.credential_name)
    except Exception:
        print('CREDENCIAL_RUNTIME_INDISPONIVEL. Nenhum segredo foi impresso.', file=sys.stderr)
        raise SystemExit(1)
