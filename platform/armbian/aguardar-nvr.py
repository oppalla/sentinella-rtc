#!/usr/bin/env python3
"""Pre-start: espera estado recente e processo ativo do gravador, sem exigir cameras."""
from settings import load
CONFIG = load()
import datetime as dt
import json
from pathlib import Path
import sys
import time

def recording_progress():
    try:
        data=json.loads(Path(CONFIG['nvr_heartbeat']).read_text())
        age=time.time()-dt.datetime.fromisoformat(data['time']).timestamp()
        live={int(n) for n in (Path('/sys/fs/cgroup/system.slice') / CONFIG['nvr_unit'] / 'cgroup.procs').read_text().split()}
        return (0<=age<=15 and data['supervisor'] in live and
                any(r['pid'] in live and 0<=r['age']+age<=30 for r in data['recorders']))
    except (OSError,ValueError,KeyError,TypeError):
        return False

def ready():
    if recording_progress():
        return True
    try:
        state=json.loads(Path(CONFIG['nvr_state']).read_text())
        age=time.time()-dt.datetime.fromisoformat(state['time']).timestamp()
        live={int(n) for n in (Path('/sys/fs/cgroup/system.slice') / CONFIG['nvr_unit'] / 'cgroup.procs').read_text().split()}
        return 0<=age<=60 and bool(live) and bool(state.get('session'))
    except (OSError,ValueError,KeyError,TypeError):
        return False

if __name__=='__main__':
    check=sys.argv[1:]==['--check']
    assert not sys.argv[1:] or check
    deadline=time.monotonic()+(0 if check else 210)
    while True:
        if ready():
            print('NVR_ATIVO_ESTADO_RECENTE')
            raise SystemExit(0)
        if time.monotonic()>=deadline:
            print('NVR_AINDA_NAO_PRONTO_PARA_VIEWER',file=sys.stderr)
            raise SystemExit(1)
        time.sleep(2)
