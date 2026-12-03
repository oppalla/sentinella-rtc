"""Configuracao publica validada antes de renderizar unidades systemd."""
import ipaddress
import json
from pathlib import Path
import re


def load(path=None):
    path = Path(path) if path else Path(__file__).with_name('runtime.json')
    config = json.loads(path.read_text(encoding='utf-8-sig'))
    expected = {'unit_base', 'prefix', 'helpers', 'state', 'guard_state', 'credential',
                'viewer_user', 'nvr_user', 'nvr_unit', 'nvr_state', 'nvr_heartbeat',
                'listen', 'media_port', 'lan_cidr', 'thermal_path', 'cpu_quota',
                'memory_high_mib', 'memory_max_mib', 'cameras'}
    if set(config) != expected:
        raise ValueError('Campos da configuracao divergentes do exemplo')
    if not re.fullmatch(r'sentinella-[a-z0-9][a-z0-9-]{0,40}', config['unit_base']):
        raise ValueError('unit_base invalido')
    for field in ['prefix', 'helpers', 'state', 'guard_state', 'credential',
                  'nvr_state', 'nvr_heartbeat', 'thermal_path']:
        value = config[field]
        if not re.fullmatch(r'/[A-Za-z0-9_./-]+', value) or '..' in value.split('/'):
            raise ValueError('Caminho absoluto simples requerido: ' + field)
        if value == '/' or value.startswith('/home/'):
            raise ValueError('Caminho incompativel com o sandbox: ' + field)
    if len({config[k] for k in ['prefix', 'helpers', 'state', 'guard_state']}) != 4:
        raise ValueError('Diretorios devem ser distintos')
    bases = {'prefix': '/opt', 'helpers': '/usr/local/libexec', 'state': '/var/lib',
             'guard_state': '/var/lib', 'credential': '/etc/credstore.encrypted'}
    for field, base in bases.items():
        if Path(config[field]).parent != Path(base):
            raise ValueError('Destino deve ser filho direto de ' + base)
    if config['credential'] != '/etc/credstore.encrypted/' + config['unit_base'] + '.key':
        raise ValueError('Credencial deve acompanhar unit_base')
    for account in ['viewer_user', 'nvr_user']:
        if not re.fullmatch(r'[a-z_][a-z0-9_-]{0,30}', config[account]) or config[account] == 'root':
            raise ValueError('Conta nao privilegiada requerida')
    if config['viewer_user'] == config['nvr_user']:
        raise ValueError('Viewer requer conta distinta do gravador')
    if not re.fullmatch(r'[A-Za-z0-9_-]+\.service', config['nvr_unit']):
        raise ValueError('Unidade NVR invalida')
    if config['nvr_unit'].startswith(config['unit_base']):
        raise ValueError('Dependencia NVR circular')
    host, port = config['listen'].rsplit(':', 1)
    address = ipaddress.IPv4Address(host)
    network = ipaddress.ip_network(config['lan_cidr'], strict=True)
    if network.version != 4 or address not in network or address.is_unspecified:
        raise ValueError('Listen deve usar IPv4 da LAN configurada')
    for number in [int(port), config['media_port']]:
        if type(number) is not int or not 1024 <= number <= 65535:
            raise ValueError('Porta nao privilegiada requerida')
    if int(port) == config['media_port']:
        raise ValueError('Portas devem ser distintas')
    for field in ['cpu_quota', 'memory_high_mib', 'memory_max_mib']:
        if type(config[field]) is not int or config[field] <= 0:
            raise ValueError('Limite positivo requerido')
    if config['memory_high_mib'] > config['memory_max_mib']:
        raise ValueError('MemoryHigh excede MemoryMax')
    cameras = config['cameras']
    if not isinstance(cameras, list) or len(cameras) != 5:
        raise ValueError('Inventario de cameras invalido')
    identifiers = set()
    for camera in cameras:
        if set(camera) != {'id', 'name', 'host', 'port', 'prelogin'}:
            raise ValueError('Inventario deve conter somente campos nao secretos')
        if not re.fullmatch(r'[A-Z][A-Z0-9_]{0,31}', camera['id']) or camera['id'].endswith('_SUB') or camera['id'] in identifiers:
            raise ValueError('Alias de camera invalido ou repetido')
        identifiers.add(camera['id'])
        if not isinstance(camera['name'], str) or not 1 <= len(camera['name'].encode('utf-8')) <= 80 or any(ord(c) < 32 for c in camera['name']):
            raise ValueError('Nome de camera invalido')
        if ipaddress.IPv4Address(camera['host']) not in network:
            raise ValueError('Camera fora da LAN')
        if type(camera['port']) is not int or not 1 <= camera['port'] <= 65535 or type(camera['prelogin']) is not bool:
            raise ValueError('Porta/prelogin invalidos')
    return config
