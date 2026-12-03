const waitOpen=(ws)=>new Promise((resolve,reject)=>{ws.addEventListener('open',resolve,{once:true});ws.addEventListener('error',()=>reject(Error('Sem conexão com o controle. Verifique o serviço SENTINELLA e a rede.')),{once:true});ws.addEventListener('close',()=>reject(Error('Controle ocupado ou conexão encerrada.')),{once:true});});
export class CameraControl{
 constructor(id,mode,csrf,notify){this.id=id;this.mode=mode;this.csrf=csrf;this.notify=notify;this.closed=false;}
 async connect(){
  this.ws=new WebSocket(`${location.origin.replace('https:','wss:')}/api/control?camera=${encodeURIComponent(this.id)}&mode=${this.mode}`);
  this.ws.addEventListener('close',()=>this.stop());
  const ready=new Promise((resolve,reject)=>{this.rejectReady=reject;this.timeout=setTimeout(()=>reject(Error('Controle sem resposta. Verifique o serviço SENTINELLA e a rede.')),7000);this.ws.addEventListener('message',e=>{let m;try{m=JSON.parse(e.data);}catch{return;}if(m.type==='ready'){clearTimeout(this.timeout);resolve();}if(m.type==='error'){reject(Error(m.message));this.notify(m.message);this.stop();}});});
  // Install a handler before waiting for OPEN; cancellation cannot leak a rejected promise.
  ready.catch(()=>{});await waitOpen(this.ws);if(this.closed)throw Error('Controle cancelado.');
  this.ws.send(JSON.stringify({type:'hello',csrf:this.csrf,voiceMode:this.voiceMode||'standard'}));await ready;if(this.closed)throw Error('Controle cancelado.');
  this.beat=setInterval(()=>this.send({type:'beat'}),200);this.limit=setTimeout(()=>this.stop(),this.mode==='talk'?60000:15000);return this;
 }
 send(m){if(!this.closed&&this.ws?.readyState===WebSocket.OPEN)this.ws.send(JSON.stringify(m));}
 audio(frame){if(this.closed||this.ws?.readyState!==WebSocket.OPEN)return;if(this.ws.bufferedAmount>2560){this.notify('Voz interrompida: conexão lenta.');this.stop();return;}this.ws.send(frame);}
 stop(){if(this.closed)return;this.closed=true;clearTimeout(this.timeout);clearTimeout(this.limit);clearInterval(this.beat);this.rejectReady?.(Error('Controle encerrado.'));if(this.ws?.readyState===WebSocket.OPEN)this.ws.send(JSON.stringify({type:'stop'}));if(this.ws)this.ws.close();this.onstop?.();}
}
let voice=null;
export function stopVoice(){voice?.stop();}
export async function toggleVoice(card,csrf,toast){
 if(voice?.id===card.id){stopVoice();return;}
 stopVoice();const c=voice=new CameraControl(card.id,'talk',csrf,toast);let stream,context,node,source,muted=[];
 const state=(label,active=false)=>{card.microphone.title=label;card.microphone.setAttribute('aria-label',label);card.microphone.setAttribute('aria-pressed',String(active));card.element.classList.toggle('transmitting',active);card.voiceLabel.hidden=!active;};
 c.onstop=()=>{stream?.getTracks().forEach(t=>t.stop());node?.disconnect();source?.disconnect();context?.close().catch(()=>{});for(const [v,was]of muted)v.muted=was;if(voice===c)voice=null;state('Falar com '+card.name);};
 state('Preparando microfone de '+card.name,true);
 try{
  if(!isSecureContext||!navigator.mediaDevices?.getUserMedia)throw Error('O microfone precisa de HTTPS confiável e permissão neste navegador.');
  const Audio=window.AudioContext||window.webkitAudioContext;if(!Audio)throw Error('Áudio do navegador indisponível.');
  // Resume inside the user's click before any network/permission await (iOS).
  context=new Audio();const resumed=context.resume();
  stream=await navigator.mediaDevices.getUserMedia({audio:{channelCount:1,echoCancellation:true,noiseSuppression:true},video:false});await resumed;
  if(c.closed){stream.getTracks().forEach(t=>t.stop());return;}
  if(!context.audioWorklet)throw Error('Este navegador não oferece captura de voz compatível.');
  await context.audioWorklet.addModule('/microphone-worklet.js');if(c.closed)return;
  await c.connect();if(c.closed)return;
  for(const p of document.querySelectorAll('camera-player')){muted.push([p.video,p.video.muted]);p.video.muted=true;}
  source=context.createMediaStreamSource(stream);node=new AudioWorkletNode(context,'viewer-microphone',{numberOfInputs:1,numberOfOutputs:1,outputChannelCount:[1]});node.port.onmessage=e=>c.audio(e.data);source.connect(node);node.connect(context.destination);
  for(const t of stream.getTracks())t.addEventListener('ended',()=>c.stop());state('Parar microfone de '+card.name,true);
 }catch(e){if(!c.closed)toast(e.name==='NotAllowedError'?'Microfone não autorizado. Verifique a permissão e o certificado HTTPS.':e.message);c.stop();}
}
export function watchFPS(card){
 let handle=0,timer=0,previous=null,stopped=false;const v=card.player.video;
 const show=(frames,time)=>{if(!previous){previous={frames,time};return;}const elapsed=(time-previous.time)/1000;if(elapsed>=1){const fps=Math.max(0,(frames-previous.frames)/elapsed);card.fpsLabel.textContent=fps.toFixed(1)+' FPS';previous={frames,time};}};
 if(v.requestVideoFrameCallback){const tick=(now,m)=>{if(stopped)return;show(m.presentedFrames,now);handle=v.requestVideoFrameCallback(tick);};handle=v.requestVideoFrameCallback(tick);}
 else if(v.getVideoPlaybackQuality){timer=setInterval(()=>{const q=v.getVideoPlaybackQuality();show(q.totalVideoFrames-q.droppedVideoFrames,performance.now());},500);}
 else card.fpsLabel.textContent='FPS indisponível';
 // A stalled/paused player should display zero even when callbacks stop.
 const stall=setInterval(()=>{if(previous&&performance.now()-previous.time>2000){card.fpsLabel.textContent='0.0 FPS';previous=null;}},1000);
 card.fpsLabel.hidden=false;return()=>{stopped=true;if(handle)v.cancelVideoFrameCallback?.(handle);clearInterval(timer);clearInterval(stall);card.fpsLabel.hidden=true;};
}
export async function snapshot(card,toast){
 const v=card.player.video;if(v.readyState<2||!v.videoWidth){toast('Aguarde a imagem antes de fotografar.');return;}
 try{const canvas=document.createElement('canvas');canvas.width=v.videoWidth;canvas.height=v.videoHeight;canvas.getContext('2d').drawImage(v,0,0);const blob=await new Promise(r=>canvas.toBlob(r,'image/png'));if(!blob)throw Error();const a=document.createElement('a');const url=URL.createObjectURL(blob);a.href=url;const stamp=new Date().toLocaleString('sv-SE').replaceAll(':','-').replace(' ','_');a.download=card.name.replace(/[^\p{L}\p{N}_-]/gu,'_')+'_'+stamp+'.png';document.body.append(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(url),30000);toast('Foto salva: '+card.name+' ('+canvas.width+' × '+canvas.height+').');}catch{toast('Não foi possível salvar a foto neste navegador.');}
}
