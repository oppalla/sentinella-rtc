#!/usr/bin/env python3
"""Recupera somente viewer quando NVR e recursos voltam a ficar saudaveis."""
from settings import load
CONFIG = load()
from pathlib import Path
import importlib.util
import subprocess as sp
import time

def run(*args):
    return sp.run(args,capture_output=True,text=True,timeout=240)

if run('systemctl','is-active',CONFIG['unit_base'] + '.service').stdout.strip()=='active':
    raise SystemExit(0)
if run('systemctl','is-enabled',CONFIG['unit_base'] + '.service').stdout.strip()!='enabled':
    raise SystemExit(0)
def cpu():return [int(x) for x in Path('/proc/stat').read_text().splitlines()[0].split()[1:9]]
spec=importlib.util.spec_from_file_location('nvr_ready',str(Path(__file__).with_name('aguardar-nvr.py')))
readiness=importlib.util.module_from_spec(spec)
spec.loader.exec_module(readiness)
previous=cpu()
for _ in range(30):
    time.sleep(2)
    if not readiness.ready():
        raise SystemExit(0)
    current=cpu();delta=[b-a for a,b in zip(previous,current)];total=sum(delta)
    memory=dict((k,int(v.split()[0])) for k,v in (line.split(':',1) for line in Path('/proc/meminfo').read_text().splitlines()))
    temperature=int(Path(CONFIG['thermal_path']).read_text())/1000
    if not total or (total-delta[3]-delta[4])/total*100>85 or memory['MemAvailable']/1024<200 or temperature>70:
        raise SystemExit(0)
    previous=current
run('systemctl','reset-failed',CONFIG['unit_base'] + '-protecao.service')
start=run('systemctl','start',CONFIG['unit_base'] + '.service')
print('RECUPERACAO_VIEWER', 'INICIADO' if start.returncode==0 else 'NAO_INICIADO')
raise SystemExit(start.returncode)
