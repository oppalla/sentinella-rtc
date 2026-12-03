#!/usr/bin/env python3
"""Protecao continua: mesmos limites do ensaio, sem prazo de desligamento."""
from settings import load
CONFIG = load()
import argparse
import importlib.util
import datetime as dt
import json
import logging
from logging.handlers import RotatingFileHandler
import os
from pathlib import Path
import signal
import stat
import tempfile
import time

VIEWER = CONFIG['unit_base'] + '.service'
STATE = Path(CONFIG['nvr_state'])
spec = importlib.util.spec_from_file_location('nvr_readiness', Path(__file__).with_name('aguardar-nvr.py'))
readiness = importlib.util.module_from_spec(spec)
spec.loader.exec_module(readiness)
CG = (Path('/sys/fs/cgroup/system.slice') / (CONFIG['unit_base'] + '.service'))
CPU_GROUPS = {
    'viewer':'system.slice/' + CONFIG['unit_base'] + '.service',
    'nvr':'system.slice/' + CONFIG['nvr_unit'],
    'sshd':'system.slice/sshd.service',
    'smbd':'system.slice/smbd.service',
    'journald':'system.slice/systemd-journald.service',
    'guard':'system.slice/' + CONFIG['unit_base'] + '-protecao.service',
    'user.slice':'user.slice','system.slice':'system.slice','root':''}

def group_usage():
    result={}
    for name,relative in CPU_GROUPS.items():
        try:
            values=dict(line.split() for line in (Path('/sys/fs/cgroup')/relative/'cpu.stat').read_text().splitlines())
            if 'usage_usec' in values:result[name]=int(values['usage_usec'])
        except (OSError,ValueError):
            pass # Atribuicao opcional; desaparecimento de cgroup nao desativa a guarda.
    return result

def group_percent(first,last,seconds,cpus):
    return {name:(value-first[name])/1e6/seconds/cpus*100
            for name,value in last.items() if name in first and value>=first[name]}

def process_snapshot():
    result={}
    for p in Path('/proc').iterdir():
        if not p.name.isdigit():continue
        try:
            raw=(p/'stat').read_text()
            fields=raw.rsplit(')',1)[1].split()
            result[int(p.name)]=(raw.split('(',1)[1].rsplit(')',1)[0],int(fields[11])+int(fields[12]),int(fields[19]))
        except (OSError,ValueError,IndexError,UnicodeError):
            pass
    return result

def process_percent(first,last,seconds,ticks_per_second,cpus):
    return [{'pid':pid,'comm':name,'cpuPercentMachine':(ticks-first[pid][1])/ticks_per_second/seconds/cpus*100}
            for pid,(name,ticks,born) in last.items() if pid in first and born==first[pid][2] and ticks>=first[pid][1]]

def clocks():
    result={'policies':{},'cooling':{}}
    for p in Path('/sys/devices/system/cpu/cpufreq').glob('policy*'):
        values={}
        for name in ['scaling_governor','scaling_cur_freq','scaling_max_freq','cpuinfo_max_freq','related_cpus']:
            try:values[name]=(p/name).read_text().strip()
            except OSError:pass
        result['policies'][p.name]=values
    for p in Path('/sys/class/thermal').glob('cooling_device*'):
        try:result['cooling'][p.name]={'type':(p/'type').read_text().strip(),'state':(p/'cur_state').read_text().strip()}
        except OSError:pass
    return result

def network():
    try:
        p=Path('/sys/class/net/end0/statistics')
        return {n:int((p/n).read_text()) for n in ['rx_bytes','tx_bytes','rx_errors','tx_errors','rx_dropped','tx_dropped']}
    except (OSError,ValueError):
        return {}

class Limits:
    def __init__(self, session):
        self.session = session
        self.cpu_since = self.memory_since = None

    def evaluate(self, row, now):
        if row['cpuPercentMachine'] > 85:
            if self.cpu_since is None:
                self.cpu_since = now
        else:
            self.cpu_since = None
        if row['availableMiB'] < 200:
            if self.memory_since is None:
                self.memory_since = now
        else:
            self.memory_since = None
        if self.cpu_since is not None and now-self.cpu_since >= 30:
            return 'cpu_total_acima85por30s'
        if self.memory_since is not None and now-self.memory_since >= 15:
            return 'memoria_disponivel_abaixo200por15s'
        if row['temperatureC'] > 70:
            return 'temperatura_acima70'
        if not 0 <= row['nvrStateAge'] <= 90 and not row.get('recordingProgressHealthy', False):
            return 'estado_do_gravador_desatualizado'
        if row.get('viewerOomKills', 0) > 0:
            return 'oom_viewer'
        return None

def counters():
    return [int(x) for x in Path('/proc/stat').read_text().splitlines()[0].split()[1:9]]

def make_logger(folder, max_bytes=8*2**20, backups=7):
    info = folder.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o700:
        raise RuntimeError('Diretorio de estado deve ser privado do observador')
    target = folder/'observacao.jsonl'
    for p in [target]+[folder/('observacao.jsonl.'+str(i)) for i in range(1,backups+1)]:
        if p.exists() or p.is_symlink():
            s=p.lstat()
            if not stat.S_ISREG(s.st_mode) or s.st_uid != os.geteuid() or stat.S_IMODE(s.st_mode) != 0o600:
                raise RuntimeError('Log operacional inseguro')
    logger=logging.getLogger('protecao-viewer')
    logger.setLevel(logging.INFO)
    handler=RotatingFileHandler(target,maxBytes=max_bytes,backupCount=backups,encoding='utf-8')
    logger.addHandler(handler)
    return logger,handler

def run(folder):
    if not os.environ.get('INVOCATION_ID'):
        raise RuntimeError('Executar pela unidade sentinella-protecao.service')
    os.umask(0o077)
    logger,handler=make_logger(folder)
    started=dt.datetime.now().astimezone().isoformat()
    summary={'startedAt':started,'guardPid':os.getpid(),'mode':'continuous','reason':None,
             'samples':0,'cpuPeakPercent':0,'minimumAvailableMiB':None,
             'stopDelegatedToSystemd':True}
    stopping=False
    def terminate(signum,frame):
        nonlocal stopping
        stopping=True
    signal.signal(signal.SIGTERM,terminate)
    signal.signal(signal.SIGINT,terminate)
    print(json.dumps({'event':'PROTECAO_CONTINUA_INICIADA','time':started,'pid':os.getpid()}),flush=True)
    try:
        first=json.loads(STATE.read_text())
        limits=Limits(first['session'])
        previous=counters()
        previous_groups=group_usage()
        previous_network=network()
        previous_time=time.monotonic()
        clock_ticks=os.sysconf('SC_CLK_TCK')
        cpus=os.cpu_count()
        previous_processes=process_snapshot()
        process_time=previous_time
        while not stopping:
            time.sleep(2)
            if stopping:
                break
            current=counters()
            current_groups=group_usage()
            current_network=network()
            current_time=time.monotonic()
            elapsed=current_time-previous_time
            delta=[b-a for a,b in zip(previous,current)]
            total=sum(delta)
            if total<=0:
                raise RuntimeError('Contadores CPU invalidos')
            mem=dict((k,int(v.split()[0])) for k,v in
                     (line.split(':',1) for line in Path('/proc/meminfo').read_text().splitlines()))
            state=json.loads(STATE.read_text())
            row={'time':dt.datetime.now().astimezone().isoformat(),'guardPid':os.getpid(),
                 'cpuPercentMachine':(total-delta[3]-delta[4])/total*100,
                 'cpuBusyWallPercent':(total-delta[3]-delta[4])/elapsed/clock_ticks/cpus*100,
                 'cpuTicksCoverage':total/elapsed/clock_ticks/cpus,
                 'cpuTickDeltas':dict(zip(['user','nice','system','idle','iowait','irq','softirq','steal'],delta)),
                 'cpuGroupPercentMachine':group_percent(previous_groups,current_groups,elapsed,cpus),
                 'cpuAttributionNote':'root/system/user agregam outros grupos; nao somar hierarquias',
                 'availableMiB':mem['MemAvailable']/1024,
                 'temperatureC':int(Path(CONFIG['thermal_path']).read_text())/1000,
                 'nvrStateAge':time.time()-dt.datetime.fromisoformat(state['time']).timestamp(),
                 'session':state['session'],
                 'recordingProgressHealthy':readiness.recording_progress(),
                 'receiving':[n for n,c in (state.get('cameras') if isinstance(state.get('cameras'),dict) else {}).items()
                              if isinstance(c,dict) and c.get('active') and
                              isinstance(c.get('frames'),(int,float)) and c['frames']>0 and
                              isinstance(c.get('lastProgressAge'),(int,float)) and c['lastProgressAge']<60]}
            if CG.exists():
                events=dict((k,int(v)) for k,v in
                            (line.split() for line in (CG/'memory.events').read_text().splitlines()))
                row['viewerMemoryMiB']=int((CG/'memory.current').read_text())/2**20
                row['viewerOomKills']=events['oom_kill']
                row['viewerMemoryHighEvents']=events['high']
                row['viewerMemoryMaxEvents']=events['max']
            if current_network and previous_network:
                row['networkMbps']={n:(current_network[n]-previous_network[n])*8/elapsed/1e6 for n in ['rx_bytes','tx_bytes']}
                row['networkErrorTotals']={n:v for n,v in current_network.items() if n not in ['rx_bytes','tx_bytes']}
            if current_time-process_time >= (5 if row['cpuPercentMachine']>75 else 30):
                procs=process_snapshot()
                window=current_time-process_time
                top=process_percent(previous_processes,procs,window,clock_ticks,cpus)
                row['topProcessWindowSeconds']=window
                row['topCpuProcesses']=sorted(top,key=lambda x:x['cpuPercentMachine'],reverse=True)[:10]
                row['topProcessNote']='Exclui processos criados/finalizados entre snapshots; cgroups capturam descendentes'
                row['clocksAndCooling']=clocks()
                summary['lastTopSnapshot']={'time':row['time'],'windowSeconds':window,
                    'processes':row['topCpuProcesses'],'clocksAndCooling':row['clocksAndCooling']}
                previous_processes,process_time=procs,current_time
            reason=limits.evaluate(row,time.monotonic())
            row['reason']=reason
            logger.info(json.dumps(row,separators=(',',':')))
            summary['samples']+=1
            summary['cpuPeakPercent']=max(summary['cpuPeakPercent'],row['cpuPercentMachine'])
            summary['minimumAvailableMiB']=min(summary['minimumAvailableMiB'] or row['availableMiB'],row['availableMiB'])
            if reason:
                summary['reason']=reason
                summary['triggerSnapshot']=row
                break
            previous,previous_groups,previous_time=current,current_groups,current_time
            previous_network=current_network
        if stopping:
            summary['reason']='parada_administrativa'
    except Exception as e:
        summary['reason']='observador_falhou'
        summary['errorType']=type(e).__name__
        # ExecStopPost da unidade fecha o viewer em qualquer saida.
    finally:
        summary['finishedAt']=dt.datetime.now().astimezone().isoformat()
        logger.info(json.dumps({'event':'PROTECAO_ENCERRADA',**summary},separators=(',',':')))
        target=folder/'ultimo-resultado.json'
        fd,temp=tempfile.mkstemp(prefix='.resultado-',dir=folder)
        with os.fdopen(fd,'w') as f:
            json.dump(summary,f,indent=2);f.flush();os.fsync(f.fileno())
        os.replace(temp,target)
        handler.close()
        print(json.dumps(summary),flush=True)
    return 0 if summary['reason']=='parada_administrativa' else 1

def self_test():
    row={'cpuPercentMachine':10,'availableMiB':600,'temperatureC':55,'nvrStateAge':5,
         'receiving':list('12345'),'session':'fixture','viewerOomKills':0}
    for field,value,reason in [('temperatureC',71,'temperatura_acima70'),
        ('nvrStateAge',91,'estado_do_gravador_desatualizado'),
        ('viewerOomKills',1,'oom_viewer')]:
        assert Limits('fixture').evaluate({**row,field:value},0)==reason
    assert Limits('fixture').evaluate({**row,'receiving':[],'session':'other'},0) is None
    assert Limits('fixture').evaluate({**row,'nvrStateAge':120,'recordingProgressHealthy':True},0) is None
    policy=Limits('fixture');high={**row,'cpuPercentMachine':90}
    assert policy.evaluate(high,0) is None and policy.evaluate(high,29) is None
    assert policy.evaluate(high,30)=='cpu_total_acima85por30s'
    policy=Limits('fixture');assert policy.evaluate(high,0) is None
    assert policy.evaluate(row,29) is None and policy.evaluate(high,30) is None
    low={**row,'availableMiB':100};policy=Limits('fixture')
    assert policy.evaluate(low,0) is None and policy.evaluate(low,14) is None
    assert policy.evaluate(low,15)=='memoria_disponivel_abaixo200por15s'
    assert group_percent({'nvr':4_000_000},{'nvr':12_000_000,'new':1},2,4)=={'nvr':100.0}
    assert group_percent({'nvr':12},{'nvr':4},2,4)=={}
    assert process_percent({1:('old',10,100)},{1:('new',20,200)},1,100,4)==[]
    assert process_percent({1:('same',10,100)},{1:('same',14,100)},1,100,4)[0]['cpuPercentMachine']==1.0
    with tempfile.TemporaryDirectory() as name:
        folder=Path(name);folder.chmod(0o700)
        logger,handler=make_logger(folder,max_bytes=256,backups=2)
        for i in range(100):logger.info(json.dumps({'fixture':i,'payload':'x'*60}))
        handler.close();logger.removeHandler(handler)
        files=list(folder.iterdir())
        assert len(files)<=3 and all(stat.S_IMODE(p.stat().st_mode)==0o600 for p in files)
        assert sum(p.stat().st_size for p in files)<=3*256
    print('PROTECAO_LIMITES_ROTACAO_OK_SEM_CONTROLE_DE_SERVICOS')

if __name__=='__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state-dir',type=Path,default=Path(CONFIG['guard_state']))
    parser.add_argument('--self-test',action='store_true')
    args=parser.parse_args()
    if args.self_test:
        os.umask(0o077);self_test()
    else:
        raise SystemExit(run(args.state_dir))
