// Portable build: only this source tree, a pinned Go SDK and its module cache.
const fs=require('node:fs'),path=require('node:path'),cp=require('node:child_process'),crypto=require('node:crypto');
const root=path.resolve(__dirname,'..');
const args=process.argv.slice(2);function value(name,fallback){const i=args.indexOf(name);if(i<0)return fallback;if(!args[i+1]||args[i+1].startsWith('--'))throw Error('Missing '+name);return args[i+1];}
const goArg=value('--go',process.env.SENTINELLA_GO||'go');
const go=/[\\/]/.test(goArg)?path.resolve(goArg):goArg;
const mode=value('--target','all'),offline=args.includes('--offline'),test=args.includes('--test');
if(!['all','windows','linux-armv7','fixture'].includes(mode))throw Error('Unknown target');
const out=path.resolve(value('--out',path.join(root,'out')));
if(!path.relative(root,out).startsWith('out')&&!args.includes('--external-output'))throw Error('Output must be under out or explicitly --external-output');
fs.mkdirSync(out,{recursive:true});
const env={...process.env,CGO_ENABLED:'0',GOTOOLCHAIN:'local',GOENV:'off',GOWORK:'off',GOFLAGS:'',GOEXPERIMENT:'',GOAMD64:'v1',GOARM:'7',GOMAXPROCS:'2'};
env.GOCACHE=path.resolve(value('--build-cache',path.join(out,'cache')));
env.GOTMPDIR=path.join(out,'tmp');fs.mkdirSync(env.GOTMPDIR,{recursive:true});
delete env.GOROOT;delete env.GOOS;delete env.GOARCH;delete env.GOPRIVATE;delete env.GONOPROXY;delete env.GONOSUMDB;
for(const name of ['NVR_FRAME_INPUT','NVR_FRAME_HASH','NVR_REPLAY_INPUT','NVR_ACTIVE_ERROR_INPUT'])delete env[name];
if(offline)env.GOPROXY='off';else{env.GOPROXY='https://proxy.golang.org';env.GOSUMDB='sum.golang.org';}
const cache=value('--module-cache',null);if(cache)env.GOMODCACHE=path.resolve(cache);
function run(argv,cwd=root,over={}){const p=cp.spawnSync(go,argv,{cwd,env:{...env,...over},windowsHide:true,encoding:'utf8',maxBuffer:32*1024*1024});if(p.error)throw p.error;if(p.status!==0){process.stderr.write(p.stderr||'');throw Error('Go command failed: '+argv.slice(0,3).join(' '));}return p.stdout;}
const version=run(['version']).trim();if(!/^go version go1\.27\.2 /.test(version))throw Error('Pinned toolchain go1.27.2 required');
const sha=file=>crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex').toUpperCase();
const expected=JSON.parse(fs.readFileSync(path.join(root,'references.json'),'utf8'));
const distribution=JSON.parse(fs.readFileSync(path.join(root,'docs/VALIDATION.json'),'utf8')).distribution;
if(!/^\d+\.\d+\.\d+(?:-[A-Za-z0-9.]+)?$/.test(distribution))throw Error('Invalid distribution version');
const report={distribution,toolchain:'go1.27.2',offline,artifacts:[],tests:[]};
function artifact(file,target,kind){const h=sha(file),reference=expected[target]?.[kind];if(reference&&h!==reference)throw Error('Reference hash mismatch: '+target+'/'+kind);report.artifacts.push({file:path.relative(out,file).split(path.sep).join('/'),sha256:h,bytes:fs.statSync(file).size,referenceMatches:reference?true:null});}
function build(target){
 const win=target!=='linux-armv7',dir=path.join(out,target),bin=win?path.join(dir,'bin'):dir;fs.mkdirSync(bin,{recursive:true});
 const over={GOOS:win?'windows':'linux',GOARCH:win?'amd64':'arm'};
 const engine=path.join(bin,win?'go2rtc.exe':'go2rtc-viewer-armv7'),gateway=path.join(bin,win?'viewer.exe':'sentinella-rtc');
 console.log('Building '+target+' engine and gateway');
 run(['build','-p','1','-mod=readonly','-trimpath','-buildvcs=false','-o',engine,'.'],path.join(root,'src/engine'),over);
 artifact(engine,target,'engine');
 run(['build','-p','1','-mod=readonly','-trimpath','-buildvcs=false','-ldflags=-s -w','-o',gateway,'.'],path.join(root,target==='windows'?'src/windows':'src/linux'),over);
 artifact(gateway,target,'gateway');
 if(win){for(const file of fs.readdirSync(path.join(root,'platform/windows')))fs.copyFileSync(path.join(root,'platform/windows',file),path.join(dir,file));}
 if(target==='linux-armv7'){
  const tests=path.join(dir,'tests');fs.mkdirSync(tests,{recursive:true});
  run(['test','-p','1','-mod=readonly','-trimpath','-c','-o',path.join(tests,'gateway-armv7.test'),'.'],path.join(root,'src/linux'),over);
  artifact(path.join(tests,'gateway-armv7.test'),target,'test');
 }
 if(test&&win&&process.platform==='win32'){
  const p=target==='windows'?'src/windows':'src/linux';const s=run(['test','-p','1','-mod=readonly','-timeout=5m','-count=1','-json','./...'],path.join(root,p),{...over,VIEWER_GO2RTC_EXE:engine});
  const events=s.trim().split('\n').map(s=>JSON.parse(s));report.tests.push({target,passed:events.filter(e=>e.Action==='pass'&&e.Test).length,failed:events.filter(e=>e.Action==='fail').length});
 }else if(test&&win){report.tests.push({target,executed:false,reason:'Windows test execution requires Windows host'});
 }
}
for(const target of mode==='all'?['windows','linux-armv7','fixture']:[mode])build(target);
// Inventories and licenses of dependencies actually linked into each build.
const dependencies=new Map();
for(const target of ['windows','linux-armv7'])for(const src of ['src/engine',target==='windows'?'src/windows':'src/linux']){
 const lines=run(['list','-deps','-mod=readonly','-f','{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}','.'],path.join(root,src),{GOOS:target==='windows'?'windows':'linux',GOARCH:target==='windows'?'amd64':'arm'});
 for(const line of lines.split(/\r?\n/)){const [module,version,dir]=line.split('|');if(!module||!version||!dir)continue;dependencies.set(module+'@'+version,{module,version,dir});}
}
let notices=fs.readFileSync(path.join(root,'licenses/Go.txt'),'utf8')+'\n';const modules=[];
for(const [id,m]of [...dependencies].sort(([a],[b])=>(a<b?-1:a>b?1:0))){
 const files=fs.readdirSync(m.dir).filter(n=>/^(LICENSE|LICENCE|COPYING|NOTICE)(\.|$)/i.test(n));if(!files.length)throw Error('Dependency missing license: '+id);
 modules.push({module:m.module,version:m.version,licenseFiles:files});for(const file of files)notices+='\n\n=== '+id+' / '+file+' ===\n'+fs.readFileSync(path.join(m.dir,file),'utf8');
}
fs.writeFileSync(path.join(out,'DEPENDENCIES.json'),JSON.stringify(modules,null,2)+'\n');fs.writeFileSync(path.join(out,'THIRD-PARTY-NOTICES.txt'),notices);
report.armExecuted=false;report.camerasAccessed=false;
fs.writeFileSync(path.join(out,'BUILD-REPORT.json'),JSON.stringify(report,null,2)+'\n');
console.log(JSON.stringify(report,null,2));
