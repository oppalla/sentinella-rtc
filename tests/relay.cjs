// End-to-end only with generated video/audio, random test secrets and loopback.
// Uses a separate headless Edge profile, never the user's browser profile.
const fs=require('node:fs'),path=require('node:path'),net=require('node:net'),crypto=require('node:crypto');
const {spawn}=require('node:child_process');
const root=path.resolve(__dirname,'..');
const baseline062=false,benchmarkVersion=null;
const release=path.join(root,'out/fixture');
const exe=path.join(release,'bin/viewer.exe');
const edge=process.env.SENTINELLA_BROWSER;if(!edge)throw Error('Defina SENTINELLA_BROWSER para um navegador Chromium de testes.');
const ffmpeg=process.env.SENTINELLA_FFMPEG;if(!ffmpeg)throw Error('Defina SENTINELLA_FFMPEG para seu executavel FFmpeg de testes.');
fs.mkdirSync(path.join(root,'out/test-output'),{recursive:true});const dir=fs.mkdtempSync(path.join(root,'out/test-output/relay-'));
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const children=[],sockets=new Set();let cameraServer,browser,backend,cdp;
let cameraConnections=0,mediaMessages=0;let nvr,recorders=[],nvrSockets;
const controlEvents=[];let voicePackets=0;
const results=[];
function launch(file,args,input){const child=spawn(file,args,{windowsHide:true,stdio:['pipe','pipe','pipe']});children.push(child);child.done=new Promise((resolve,reject)=>{child.once('error',reject);child.once('close',code=>resolve(code))});child.stderrText='';child.stderr.on('data',b=>child.stderrText+=b);if(input!==undefined)child.stdin.end(input);return child;}
async function deadline(p,ms,label){let timer;try{return await Promise.race([p,new Promise((_,reject)=>{timer=setTimeout(()=>reject(Error(label)),ms)})]);}finally{clearTimeout(timer);}}
async function generateFixture(portrait=false){
 const file=path.join(dir,portrait?'synthetic-portrait.h264':'synthetic.h264');const p=launch(ffmpeg,['-hide_banner','-loglevel','error','-f','lavfi','-i',portrait?'testsrc2=size=320x640:rate=10':'testsrc2=size=640x360:rate=10','-t','4','-an','-c:v','libx264','-threads','2','-preset','ultrafast','-tune','zerolatency','-pix_fmt','yuv420p','-x264-params','keyint=10:min-keyint=10:scenecut=0:aud=1','-f','h264',file]);p.stdout.resume();if(await deadline(p.done,30000,'synthetic video generation timeout')!==0)throw Error('synthetic video generation failed');
 const raw=fs.readFileSync(file),nals=[];
 for(let i=0;i<raw.length-3;){let n=raw[i]===0&&raw[i+1]===0&&raw[i+2]===1?3:raw[i]===0&&raw[i+1]===0&&raw[i+2]===0&&raw[i+3]===1?4:0;if(n){nals.push({pos:i,len:n,type:raw[i+n]&31});i+=n}else i++;}
 const units=[];let unit=[];
 for(let i=0;i<nals.length;i++){if(nals[i].type===9&&unit.length){units.push(unit);unit=[]}unit.push({...nals[i],bytes:raw.subarray(nals[i].pos,nals[i+1]?.pos??raw.length)});}if(unit.length)units.push(unit);
 return units.map(nals=>{const key=nals.some(n=>n.type===5),body=Buffer.concat(nals.map(n=>n.bytes)),head=Buffer.alloc(key?16:8);head.set([0,0,1,key?0xfc:0xfd]);if(key){head[4]=2;head[5]=10;head[6]=portrait?40:80;head[7]=portrait?80:45;head.writeUInt32LE(body.length,12)}else head.writeUInt32LE(body.length,4);return Buffer.concat([head,body])});
}
async function fakeCamera(frames,portraitFrames){
 cameraServer=net.createServer(socket=>{
  cameraConnections++;sockets.add(socket);socket.fixtureMeta={commands:[],born:Date.now()};let pending=Buffer.alloc(0),seq=0,timer,portrait=false,cameraID='';
  socket.on('error',()=>{});socket.once('close',()=>{sockets.delete(socket);if(timer)clearInterval(timer)});
  function write(command,body,marker=0){if(socket.destroyed)return;const h=Buffer.alloc(20);h[0]=255;h[3]=marker;h.writeUInt32LE(123,4);h.writeUInt32LE(seq++,8);h.writeUInt16LE(command,14);h.writeUInt32LE(body.length,16);socket.write(Buffer.concat([h,body]));if(command===1412)mediaMessages++;}
  function reply(command){write(command,Buffer.from(JSON.stringify({Ret:100,AliveInterval:4})+'\n\0'));}
  function start(){if(timer)return;const began=performance.now();let v=0,a=0;timer=setInterval(()=>{
   if(socket.destroyed){clearInterval(timer);return;}const elapsed=performance.now()-began;
   while(v*100<=elapsed){const source=portrait?portraitFrames:frames;write(1412,source[v%source.length]);v++;}
   while(a*40<=elapsed){const audio=Buffer.alloc(328,0xd5);audio.set([0,0,1,0xfa,14,2]);audio.writeUInt16LE(320,6);write(1412,audio,128);a++;}
  },10);}
  socket.on('data',chunk=>{pending=Buffer.concat([pending,chunk]);while(pending.length>=20){const size=pending.readUInt32LE(16);if(size>65536){socket.destroy();return;}if(pending.length<size+20)return;const command=pending.readUInt16LE(14),payload=pending.subarray(20,20+size);if(command===1000){try{const auth=JSON.parse(payload.toString().replace(/[\u0000\r\n]+$/,''));cameraID=auth.UserName;portrait=['CAM01','CAM02','CAM03'].includes(auth.UserName);}catch{}}pending=pending.subarray(size+20);socket.fixtureMeta.commands.push(command);if(command===1000)reply(1001);else if(command===1413)reply(1414);else if(command===1410){reply(1411);start()}else if(command===1006)reply(1007);else if(command===1042){write(1043,Buffer.from(JSON.stringify({Ret:100,Name:'Uart.PTZPreset','Uart.PTZPreset':[[{Id:1,PresetName:cameraID+' Entrance'},{Id:7,PresetName:'<b>Patio</b>'}]]})+'\n\0'));}else if(command===1400){try{const ptz=JSON.parse(payload.toString().replace(/[\u0000\r\n]+$/,'')).OPPTZControl;if(ptz.Command==='GotoPreset')controlEvents.push('goto:'+cameraID+':'+ptz.Parameter.Preset);else controlEvents.push((ptz.Parameter.Preset===65535?'move:':ptz.Parameter.Preset===-1?'stop:':'ignored:')+ptz.Command);}catch{}reply(1401);}else if(command===1434||command===1430&&payload[0]===123){try{controlEvents.push('talk:'+JSON.parse(payload.toString().replace(/[\u0000\r\n]+$/,'')).OPTalk.Action);}catch{}reply(command+1);}else if((command===1432||command===1430)&&payload.length===328){if(payload[4]!==14||payload[5]!==2||payload.readUInt16LE(6)!==320)throw Error('invalid audio wire format');voicePackets++;}else socket.destroy();}});
 });await new Promise(r=>cameraServer.listen(0,'127.0.0.1',r));return cameraServer.address().port;
}
async function startBackend(port){
 const password=crypto.randomBytes(32).toString('base64url');
 const cameras=['CAM01','CAM02','CAM03','CAM04','CAM05'].map(id=>({id,name:id,host:'127.0.0.1',port,user:id,password:crypto.randomBytes(20).toString('hex'),prelogin:['CAM04','CAM05'].includes(id)}));
 await startMockNVR(cameras);
 const data=path.join(dir,'private');const bind=process.env.VIEWER_TEST_LAN_IP||'127.0.0.1';const setup=launch(exe,['setup','--data-dir',data],JSON.stringify({viewerPassword:password,cameras}));setup.stdout.resume();if(await deadline(setup.done,20000,'setup timeout')!==0)throw Error('test vault setup failed');
 backend=launch(exe,['serve','--data-dir',data,'--listen',bind+':0','--media-port','0','--main-source','nvr-rtsp']);
 const ready=await deadline(new Promise((resolve,reject)=>{
  let text='';
  backend.stdout.on('data',b=>{text+=b;if(text.includes('\n')){try{resolve(JSON.parse(text.split('\n')[0]));}catch{reject(Error('backend readiness invalid'));}}});
  backend.once('close',()=>reject(Error('backend exited before ready')));
 }),20000,'backend readiness timeout');
 const exporter=launch(exe,['export-cert','--data-dir',data,'--listen',bind+':0']);let certificate='';exporter.stdout.on('data',b=>certificate+=b);if(await deadline(exporter.done,10000,'public certificate export timeout')!==0)throw Error('public root export failed');
 const status=await new Promise((resolve,reject)=>{const req=require('node:https').get(ready.url+'api/cameras',{ca:certificate,rejectUnauthorized:true},r=>{r.resume();resolve(r.statusCode)});req.on('error',reject);req.setTimeout(5000,()=>req.destroy(Error('trusted TLS request timeout')));});if(status!==401)throw Error('LAN media metadata was exposed anonymously');results.push('TLS chain and IP verified with private CA; anonymous media refused at '+bind);
 return {password,url:ready.url,pid:ready.pid,mediaPid:ready.mediaPid};
}
class CDP{
 constructor(ws){this.ws=ws;this.seq=0;this.pending=new Map();this.errors=[];this.frames=[];ws.addEventListener('close',e=>{fs.appendFileSync(path.join(dir,'cdp-close.txt'),String(e.code));for(const p of this.pending.values())p.reject(Error('browser debugger disconnected'));this.pending.clear();});ws.addEventListener('message',e=>{let m;try{m=JSON.parse(String(e.data));}catch{fs.appendFileSync(path.join(dir,'cdp-unparsed.txt'),String(e.data).slice(0,200)+'\n');return;}if(m.method==='Network.webSocketFrameSent'||m.method==='Network.webSocketFrameReceived'){const r=m.params.response;let type='binary';if(r.opcode===1){try{type=JSON.parse(r.payloadData).type}catch{type='text'}}if(type!=='binary'||this.frames.length<30)this.frames.push({event:m.method,time:m.params.timestamp,type,bytes:r.payloadData.length});}if(m.id){fs.appendFileSync(path.join(dir,'cdp-replies.txt'),String(m.id)+' '+JSON.stringify(m.error||'ok')+'\n');const p=this.pending.get(m.id);if(!p)return;this.pending.delete(m.id);m.error?p.reject(Error('browser protocol command failed')):p.resolve(m.result);}else if(m.method==='Runtime.exceptionThrown')this.errors.push({text:m.params.exceptionDetails.text,description:m.params.exceptionDetails.exception?.description,url:m.params.exceptionDetails.url,line:m.params.exceptionDetails.lineNumber,stack:m.params.exceptionDetails.stackTrace?.callFrames?.slice(0,3)});});}
 send(method,params={}){if(this.ws.readyState!==WebSocket.OPEN)return Promise.reject(Error('browser debugger disconnected'));return deadline(new Promise((resolve,reject)=>{const id=++this.seq;this.pending.set(id,{resolve,reject});this.ws.send(JSON.stringify({id,method,params}));}),30000,'browser command timeout: '+method);}
 async evaluate(expression){const r=await this.send('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true,userGesture:true});if(r.exceptionDetails)throw Error('browser evaluation failed: '+(r.exceptionDetails.exception?.description||r.exceptionDetails.text));return r.result.value;}
 async wait(expression,ms,label){const end=Date.now()+ms;while(Date.now()<end){try{if(await this.evaluate(expression))return;}catch{}await sleep(200);}throw Error(label);}
 async screenshot(name){const r=await this.send('Page.captureScreenshot',{format:'png',captureBeyondViewport:false});fs.writeFileSync(path.join(dir,name+'.png'),Buffer.from(r.data,'base64'));}
}
async function startBrowser(url){
 const profile=path.join(dir,'browser-profile');
 browser=launch(edge,['--headless=new','--disable-background-timer-throttling','--disable-backgrounding-occluded-windows','--disable-renderer-backgrounding','--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream','--disable-gpu','--no-first-run','--no-default-browser-check','--disable-background-networking','--disable-sync','--mute-audio','--autoplay-policy=no-user-gesture-required','--ignore-certificate-errors','--remote-debugging-port=0','--window-size=1440,1000','--user-data-dir='+profile,'about:blank']);browser.stdout.resume();
 const portFile=path.join(profile,'DevToolsActivePort');const until=Date.now()+60000;while(!fs.existsSync(portFile)&&Date.now()<until)await sleep(200);if(!fs.existsSync(portFile)){fs.writeFileSync(path.join(dir,'edge-startup.txt'),browser.stderrText);throw Error('isolated Edge debugger unavailable; exit='+browser.exitCode);}const port=Number(fs.readFileSync(portFile,'utf8').split('\n')[0]);
 const response=await fetch('http://127.0.0.1:'+port+'/json/new?about:blank',{method:'PUT',signal:AbortSignal.timeout(10000)});const page=await response.json();const ws=new WebSocket(page.webSocketDebuggerUrl);await deadline(new Promise((r,j)=>{ws.addEventListener('open',r,{once:true});ws.addEventListener('error',j,{once:true});}),10000,'browser websocket timeout');
 cdp=new CDP(ws);await cdp.send('Runtime.enable');await cdp.send('Network.enable');await cdp.send('Page.enable');await cdp.send('Emulation.setDeviceMetricsOverride',{width:1440,height:1000,deviceScaleFactor:1,mobile:false});await cdp.send('Emulation.setFocusEmulationEnabled',{enabled:true});await cdp.send('Page.bringToFront');await cdp.send('Page.navigate',{url});await cdp.wait('!!customElements.get("camera-player")&&!document.querySelector("#login-submit").disabled',15000,'login module did not initialize');
}
async function testLayoutModule(){
 const m=await import(require('node:url').pathToFileURL(path.join(root,'src/linux/web/layout.js')).href),view={w:1200,h:800},cams=['A','B','C'].map(id=>({id}));
 const v=m.normalizeLayout({manual:true,view,tiles:{A:{x:-999,y:9999,w:-1,aspect:2,profile:'unsafe'},BAD:{w:1}}},cams,view);
 if(Object.keys(v.tiles).join(',')!=='A,B,C'||v.tiles.A.w!==96||v.tiles.A.h!==48||v.tiles.A.x!==0||v.tiles.A.y!==9999||v.tiles.A.profile!=='leve')throw Error('layout validation failed');
 const moved=m.moveRect({x:292,y:90,w:200,aspect:2},[{x:500,y:90,w:200,h:150}],view);if(moved.x!==298)throw Error('adjacent magnetic snap failed');
 const edge=m.moveRect({x:7,y:9,w:200,aspect:2},[],view);if(edge.x!==0||edge.y!==0)throw Error('canvas magnetic snap failed');
 for(const aspect of [.5,1,16/9,3])for(const direction of ['n','s','e','w','nw','ne','sw','se']){const r=m.resizeRect({x:250,y:250,w:100,h:100/aspect,aspect},60,31,direction,[],view);if(Math.abs(r.w/r.h-aspect)>1e-9||r.x<0||r.y<0||r.x+r.w>view.w+.01||r.y+r.h>view.h+.01)throw Error('aspect resize or anchor escaped bounds');}
 for(const mode of ['mosaic','columns','row','spotlight']){m.arrange(cams.map(c=>c.id),v.tiles,view,mode,'B');if(!Object.values(v.tiles).every(t=>Math.abs(t.w/t.h-t.aspect)<1e-8&&t.x>=0&&t.y>=0&&t.x+t.w<=view.w+.01&&t.y+t.h<=view.h+.01))throw Error('preset aspect/bounds failed: '+mode);}
 const lib=m.normalizeLibrary([{name:'Desk',layout:v},{name:'Desk',layout:{}},{name:'',layout:{}},{name:'x'.repeat(49),layout:{}}],cams);if(lib.length!==1||lib[0].name!=='Desk')throw Error('library validation failed');
 results.push('aspect-locked edges/corners, magnetic movement, four presets and saved layout validation');
 const portrait=m.normalizeLayout(null,cams.map(c=>({...c})),{w:390,h:800});for(const t of Object.values(portrait.tiles))t.aspect=.5;m.arrange(cams.map(c=>c.id),portrait.tiles,{w:390,h:800},'stack');if(portrait.tiles.C.y<800)throw Error('vertical canvas constrained to viewport');
 const {VoiceEncoder,linearToAlaw}=await import(require('node:url').pathToFileURL(path.join(root,'src/linux/web/microphone-worklet.js')).href);
 if(linearToAlaw(0)!==0xd5||linearToAlaw(-1)!==0x2a||linearToAlaw(1)!==0xaa)throw Error('G711 A-law reference values differ');
 for(const rate of [8000,44100,48000]){const frames=[],encoder=new VoiceEncoder(rate,b=>frames.push(b));for(let n=0;n<rate;n+=128)encoder.push(new Float32Array(Math.min(128,rate-n)).fill(.25));if(frames.length!==25||!frames.every(b=>b.length===320))throw Error('voice resampler did not preserve sample count at '+rate);}
 results.push('unbounded vertical layout and streaming 8kHz A-law resampling at 8/44.1/48 kHz');
}
async function startMockNVR(cameras){
 const l=net.createServer();await new Promise((resolve,reject)=>{l.once('error',()=>reject(Error('loopback8554 occupied; no process stopped')));l.listen(8554,'127.0.0.1',()=>l.close(resolve))});
 const streams={};for(const c of cameras){const q=new URLSearchParams({channel:'0',subtype:'0',xm_assemble:'1',xm_keepalive:'1',xm_clock:'mono'});if(c.prelogin)q.set('xm','1');streams[c.id]=['dvrip://'+encodeURIComponent(c.user)+':'+encodeURIComponent(c.password)+'@127.0.0.1:'+c.port+'?'+q];}
 const file=path.join(dir,'nvr-ficticio.json');fs.writeFileSync(file,JSON.stringify({app:{modules:['rtsp','dvrip']},api:{listen:''},rtsp:{listen:'127.0.0.1:8554'},webrtc:{listen:''},log:{level:'disabled'},streams}));
 nvr=launch(path.join(release,'bin/go2rtc.exe'),['-c',file]);nvr.stdout.resume();await sleep(800);if(nvr.exitCode!==null)throw Error('mock NVR failed');
 for(const c of cameras){const r=launch(ffmpeg,['-hide_banner','-loglevel','error','-nostats','-rtsp_transport','tcp','-i','rtsp://127.0.0.1:8554/'+c.id,'-map','0:v:0','-map','0:a:0','-c','copy','-progress','pipe:1','-f','null','-']);r.frames=0;r.stdout.on('data',b=>{for(const m of String(b).matchAll(/(?:^|\n)frame=(\d+)/g))r.frames=Number(m[1]);});recorders.push(r);}
 const end=Date.now()+20000;while(Date.now()<end&&!recorders.every(r=>r.frames>10))await sleep(200);if(!recorders.every(r=>r.frames>10))throw Error('five fake NVR copy consumers did not progress');
 if(sockets.size!==5)throw Error('mock NVR did not share five producers');nvrSockets=new Set(sockets);results.push('five persistent H264+PCMA copy consumers active on isolated fake NVR');
}
(async()=>{
 const frames=await generateFixture(),portraits=await generateFixture(true),port=await fakeCamera(frames,portraits);const app=await startBackend(port);await startBrowser(app.url);
 await cdp.evaluate(`document.querySelector('#password').value=${JSON.stringify(app.password)};document.querySelector('#login-form').requestSubmit();true`);
 await cdp.wait('[...document.querySelectorAll("camera-player")].length===5&&[...document.querySelectorAll("camera-player")].every(p=>p.video.videoWidth>0)',20000,'five secondary streams not visible');
 await cdp.evaluate("document.querySelector('#target').value='all';document.querySelector('#all-main').click();true");
 await cdp.wait('[...document.querySelectorAll("camera-player")].every(p=>p.video.currentTime>.5&&p.video.videoWidth>0&&(p.video.srcObject?.getAudioTracks().length??0)>0)',20000,'RTSP main relay video/audio failed');await sleep(2000);
 const end=Date.now()+4000;while(sockets.size!==5&&Date.now()<end)await sleep(100);
 if(sockets.size!==5||[...nvrSockets].some(s=>s.destroyed||!sockets.has(s)))throw Error('main viewer duplicated/reconnected camera producers');
 const before=recorders.map(r=>r.frames);await sleep(1500);if(!recorders.every((r,i)=>r.frames>before[i]&&r.exitCode===null))throw Error('recording consumers stalled while viewer ran');
 results.push('five main video+audio feeds via RTSP/TCP, same original camera sockets, copy consumers still progress');
 await cdp.evaluate("document.querySelector('#logout').click();true");await sleep(1000);if(sockets.size!==5||[...nvrSockets].some(s=>s.destroyed))throw Error('viewer logout affected fake NVR producers');
 backend.kill();await deadline(backend.done,6000,'gateway did not stop');const after=recorders.map(r=>r.frames);await sleep(2000);
 if(nvr.exitCode!==null||!recorders.every((r,i)=>r.frames>after[i]&&r.exitCode===null))throw Error('stopping viewer affected fake NVR');results.push('logout/abrupt gateway death preserve fake NVR and all five copy consumers');
 if(cdp.errors.length)throw Error('browser exception');
 const result={Resultado:'RELAY_RTSP_NVR_SINTETICO_OK',Testes:results,ConexoesNVRMantidas:5,QuadrosFinais:recorders.map(r=>r.frames),CameraRealAcessada:false,CredenciaisReaisUsadas:false,Limite:'Fixture Windows/loopback/H264+PCMA; validar recursos/HEVC/gravadoreal noARM.'};fs.writeFileSync(path.join(dir,'resultado.json'),JSON.stringify(result,null,2));console.log(JSON.stringify({...result,Evidencias:dir}));
})().catch(e=>{fs.writeFileSync(path.join(dir,'falha.json'),JSON.stringify({Erro:e.message,Testes:results,processos:children.map(p=>({exit:p.exitCode,stderr:p.stderrText.slice(-1800)}))},null,2));console.log(JSON.stringify({Resultado:'FALHA',Erro:e.message,Evidencias:dir}));process.exitCode=1;}).finally(async()=>{
 if(cdp){try{await cdp.send('Browser.close')}catch{}cdp.ws.close()}
 for(const p of recorders)if(p.exitCode===null)p.stdin.write('q');await sleep(500);
 for(const child of children)if(child.exitCode===null&&!child.killed)child.kill();for(const s of sockets)s.destroy();if(cameraServer)cameraServer.close();await Promise.all(children.map(p=>deadline(p.done.catch(()=>{}),5000,'cleanup').catch(()=>{})));
});
