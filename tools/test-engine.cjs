// Focused public fixtures only; captured private DVRIP replays remain skipped.
const fs=require('node:fs'),path=require('node:path'),cp=require('node:child_process');
const root=path.resolve(__dirname,'..'),args=process.argv.slice(2);
const get=(n,f)=>{const i=args.indexOf(n);return i<0?f:args[i+1];};
const given=get('--go',process.env.SENTINELLA_GO||'go'),go=/[\\/]/.test(given)?path.resolve(given):given;
const output=path.join(root,'out/engine-tests');fs.mkdirSync(output,{recursive:true});
const env={...process.env,GOENV:'off',GOWORK:'off',GOFLAGS:'',GOTOOLCHAIN:'local',CGO_ENABLED:'0',GOMAXPROCS:'2',GOOS:process.platform==='win32'?'windows':'linux',GOARCH:process.arch==='arm'?'arm':'amd64',GOARM:'7',GOAMD64:'v1'};
delete env.GOROOT;for(const n of ['NVR_FRAME_INPUT','NVR_FRAME_HASH','NVR_REPLAY_INPUT','NVR_ACTIVE_ERROR_INPUT'])delete env[n];
env.GOCACHE=path.resolve(get('--build-cache',path.join(root,'out/cache')));env.GOTMPDIR=path.join(root,'out/tmp');fs.mkdirSync(env.GOTMPDIR,{recursive:true});
if(get('--module-cache',null))env.GOMODCACHE=path.resolve(get('--module-cache'));
if(args.includes('--offline'))env.GOPROXY='off';
const overlay=path.join(output,'overlay.json');fs.writeFileSync(overlay,JSON.stringify({Replace:{[path.join(root,'src/engine/internal/webrtc/webrtc_test.go')]:''}}));
const p=cp.spawnSync(go,['test','-p','1','-mod=readonly','-timeout=5m','-count=1','-json','-overlay',overlay,'./pkg/dvrip','./internal/webrtc'],{cwd:path.join(root,'src/engine'),env,windowsHide:true,encoding:'utf8',maxBuffer:32*1024*1024});
if(p.error)throw p.error;
const events=p.stdout.trim().split('\n').filter(Boolean).map(s=>JSON.parse(s));const result={result:p.status===0?'FOCUSED_ENGINE_OK':'FAILED',passed:events.filter(e=>e.Action==='pass'&&e.Test).length,skipped:events.filter(e=>e.Action==='skip'&&e.Test).map(e=>e.Test),failed:events.filter(e=>e.Action==='fail').map(e=>e.Test||e.Package),omittedSuite:'internal/webrtc/webrtc_test.go (upstream testify dependency); viewer_session_test.go retained',privateCaptureInputs:false,fullUpstreamSuite:false};
fs.writeFileSync(path.join(output,'RESULT.json'),JSON.stringify(result,null,2)+'\n');console.log(JSON.stringify(result,null,2));if(p.status!==0){process.stderr.write(p.stderr);process.exitCode=1;}
