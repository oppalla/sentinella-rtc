import {createFavorites} from '/favorites.js';
import {installGestures} from '/gestures.js';
import {VideoRTC} from '/video-rtc.js';
import {CameraControl,toggleVoice,stopVoice,watchFPS,snapshot} from '/controls.js';
import {STORAGE_KEY,LIBRARY_KEY,normalizeLayout,normalizeLibrary,arrange,moveRect,resizeRect,bounds} from '/layout.js';
class CameraPlayer extends VideoRTC{
 constructor(){super();this.mode='webrtc,mse';this.visibilityCheck=false;this.pcConfig.iceServers=[];this.enabled=false;this.notify=()=>{};}
 oninit(){super.oninit();this.video.controls=false;this.video.muted=true;this.video.addEventListener('playing',()=>{if(this.enabled){if(this.firstFrameMs===null)this.firstFrameMs=performance.now()-this.startedAt;this.notify('live','Reproduzindo');}});this.video.addEventListener('error',()=>this.notify('error','Tente outro perfil ou reconecte'));}
 onconnect(){
  if(!this.enabled||(document.hidden&&document.pictureInPictureElement!==this.video&&this.video?.webkitPresentationMode!=='picture-in-picture')||!this.isConnected||!this.wsURL||this.ws||this.pc)return false;
  this.connectionAttempts++;this.wsState=WebSocket.CONNECTING;this.connectTS=Date.now();
  const socket=this.ws=new WebSocket(this.wsURL);socket.binaryType='arraybuffer';
  socket.addEventListener('message',e=>{if(this.ws!==socket||!this.enabled)e.stopImmediatePropagation();});
  socket.addEventListener('open',()=>{if(this.ws===socket)this.onopen();});
  socket.addEventListener('close',()=>{if(this.ws===socket)this.onclose();});
  this.notify('loading','Conectando…');return true;
 }
 onopen(){const result=super.onopen();this.onmessage.viewer=msg=>{if(msg.type==='error'&&this.enabled)this.notify('error','Tente outro perfil ou reconecte');};return result;}
 onmse(){super.onmse();this.mseURL=this.video.src;}
 onpcvideo(video2){
  if(!this.pc){video2.srcObject=null;return;}
  const stream=video2.srcObject;let rtc=0,mse=0;
  if(stream.getVideoTracks().length)rtc+=this.pc.remoteDescription.sdp.includes('H265/90000')?0x240:0x220;
  if(stream.getAudioTracks().length)rtc+=0x102;
  if(this.mseCodecs.includes('hvc1.'))mse+=0x230;
  if(this.mseCodecs.includes('avc1.'))mse+=0x210;
  if(this.mseCodecs.includes('mp4a.'))mse+=0x101;
  if(rtc>=mse){
   this.ondata=()=>{};delete this.onmessage.mse;
   // Assign the ready RTC stream directly, avoiding an empty intermediate frame.
   const oldMSE=this.mseURL;this.mseURL=null;if(oldMSE)setTimeout(()=>URL.revokeObjectURL(oldMSE),1000);
   this.video.srcObject=stream;this.play();this.pcState=WebSocket.OPEN;
   this.send({type:'viewer/mse-stop'});
  }else{this.pcState=WebSocket.CLOSED;this.pc.close();this.pc=null;}
  video2.srcObject=null;
 }
 onclose(){if(!this.enabled)return false;const result=super.onclose();if(result)this.notify('loading','Reconectando…');return result;}
 useSource(alias){this.stop();this.startedAt=performance.now();this.firstFrameMs=null;this.connectionAttempts=0;this.enabled=true;this.src='/api/ws?src='+encodeURIComponent(alias);}
 ondisconnect(){
  // The upstream teardown assigns src=''. That triggers a media error which
  // can close the newly opened socket and impose the 15-second reconnect delay.
  this.wsState=WebSocket.CLOSED;const socket=this.ws;this.ws=null;if(socket)socket.close();
  this.pcState=WebSocket.CLOSED;const peer=this.pc;this.pc=null;if(peer)peer.close();
  this.ondata=null;this.onmessage={};this.mseCodecs='';
  this.video.pause();this.video.srcObject=null;this.video.removeAttribute('src');this.video.load();
 }
 stop(){this.enabled=false;clearTimeout(this.reconnectTID);clearTimeout(this.disconnectTID);this.reconnectTID=0;this.disconnectTID=0;if(this.video)this.ondisconnect();if(this.mseURL){URL.revokeObjectURL(this.mseURL);this.mseURL=null;}}
 disconnectedCallback(){this.stop();}
}
customElements.define('camera-player',CameraPlayer);

const $=s=>document.querySelector(s);
const icons={sound:'<path d="M11 5 6 9H3v6h3l5 4zM15 8a6 6 0 0 1 0 8M18 5a10 10 0 0 1 0 14"/>',mute:'<path d="M11 5 6 9H3v6h3l5 4zM16 9l5 6m0-6-5 6"/>',pause:'<path d="M8 5v14M16 5v14"/>',play:'<path d="m7 4 13 8-13 8z"/>',expand:'<path d="M8 3H3v5m13-5h5v5M3 16v5h5m13-5v5h-5"/>',pip:'<rect x="2" y="4" width="20" height="16" rx="2"/><rect x="12" y="11" width="8" height="6"/>'};
const svg=n=>'<svg viewBox="0 0 24 24" aria-hidden="true">'+(icons[n]||'')+'</svg>';
Object.assign(icons,{camera:'<path d="M3 7h4l2-3h6l2 3h4v13H3z"/><circle cx="12" cy="13" r="4"/>',mic:'<rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M8 22h8"/>',ptz:'<path d="M12 2v20M2 12h20m-13-7 3-3 3 3m4 4 3 3-3 3M9 19l3 3 3-3M5 9l-3 3 3 3"/>',fps:'<path d="M3 20V4h18M7 15l4-5 4 3 5-6"/>',move:'<path d="M12 2v20M2 12h20M9 5l3-3 3 3M9 19l3 3 3-3M5 9l-3 3 3 3M19 9l3 3-3 3"/>'});
let csrf='',cameras=[],layout=null,library=[],active=false,z=1,aspectFrame=0,toastTimer=0;
const cards=new Map();
const favorites=createFavorites({request:api,csrf:()=>csrf,cameras:()=>cameras,toast,beforeOpen:()=>closePTZ(),beforeGo:()=>{closePTZ();stopVoice();}});

const view=()=>({w:Math.max(1,$('#camera-grid').clientWidth),h:Math.max(1,$('#camera-grid').clientHeight)});
function toast(t){$('#toast').textContent=t;$('#toast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('#toast').hidden=true,3500);}
async function api(path,options={}){const r=await fetch(path,{credentials:'same-origin',cache:'no-store',...options});let data={};try{data=await r.json();}catch{}if(!r.ok){if(r.status===401&&path!=='/api/login')showLogin();throw Error(data.error||'O servidor não respondeu.');}return data;}
function save(){try{localStorage.setItem(STORAGE_KEY,JSON.stringify(layout));}catch{toast('Não foi possível salvar o layout neste navegador.');}}
function saveLibrary(){try{localStorage.setItem(LIBRARY_KEY,JSON.stringify(library));}catch{toast('Não foi possível salvar os layouts.');}}
function targets(){return $('#target').value==='all'?cameras.map(c=>c.id):[$('#target').value];}
function refreshControls(){if(!layout)return;const t=targets().map(id=>layout.tiles[id]);for(const [id,p]of [['all-light','leve'],['all-main','principal']])$('#'+id).setAttribute('aria-pressed',String(t.every(x=>x.profile===p)));$('#live-summary').textContent=[...cards.values()].filter(c=>c.state==='live').length+'/'+cameras.length;for(const [id,c]of cards){c.pause.innerHTML=svg(layout.tiles[id].paused?'play':'pause');c.pause.setAttribute('aria-label',(layout.tiles[id].paused?'Retomar ':'Pausar ')+c.name);const audible=!c.player.video.muted;c.sound.innerHTML=svg(audible?'sound':'mute');c.sound.setAttribute('aria-pressed',String(audible));c.volume.value=c.player.video.muted?0:c.player.video.volume;}}
function draw(){let bottom=0;for(const [id,c]of cards){const r=layout.tiles[id];Object.assign(c.element.style,{left:r.x+'px',top:r.y+'px',width:r.w+'px',height:r.h+'px'});bottom=Math.max(bottom,r.y+r.h);}$('#camera-stage').style.height=Math.max(view().h,bottom+24)+'px';}
function select(id){$('#target').value=id;for(const [key,c]of cards)c.element.classList.toggle('selected',key===id);cards.get(id).element.style.zIndex=++z;refreshControls();}
function showLogin(){active=false;csrf='';favorites.close();closePTZ();stopVoice();cancelAnimationFrame(aspectFrame);for(const c of cards.values()){c.stopPTZ?.();c.stopFPS?.();c.player.stop();}cards.clear();$('#camera-stage').replaceChildren();$('#viewer-view').hidden=true;$('#login-view').hidden=false;document.body.classList.remove('monitor');$('#password').value='';}
function fit(mode=layout.mode){layout.mode=mode;layout.manual=false;arrange(cameras.map(c=>c.id),layout.tiles,view(),mode,$('#target').value);layout.view=view();draw();$('#camera-grid').scrollTop=0;save();}
function startCard(id){const c=cards.get(id),t=layout.tiles[id];c.stopPTZ?.();stopVoice();if(t.paused){c.player.stop();c.setStatus('paused','Pausada');}else c.player.useSource(id+(t.profile==='leve'?'_SUB':''));}
function control(action,icon,label,handler){const b=document.createElement('button');b.type='button';b.dataset.action=action;b.title=label;b.setAttribute('aria-label',label);b.innerHTML=svg(icon);b.addEventListener('click',handler);return b;}
function isPiP(c){return document.pictureInPictureElement===c.player.video||c.player.video.webkitPresentationMode==='picture-in-picture';}
async function pictureInPicture(c){const v=c.player.video;try{if(isPiP(c)){if(document.pictureInPictureElement)await document.exitPictureInPicture();else v.webkitSetPresentationMode('inline');}else if(v.readyState<2){toast('Aguarde a imagem antes de destacar '+c.name+'.');}else if(document.pictureInPictureEnabled&&v.requestPictureInPicture){await v.requestPictureInPicture();}else if(v.webkitSupportsPresentationMode?.('picture-in-picture')){v.webkitSetPresentationMode('picture-in-picture');}else toast('Este navegador não oferece o botão PiP. Verifique a opção de vídeo flutuante do próprio navegador.');}catch{toast('Não foi possível abrir PiP. Toque no botão com a imagem reproduzindo e confira a confiança HTTPS.');}}
async function fullscreen(c){try{if(document.fullscreenElement){await document.exitFullscreen();return;}if(c.element.requestFullscreen)await c.element.requestFullscreen();else if(c.player.video.webkitEnterFullscreen)c.player.video.webkitEnterFullscreen();else toast('Tela cheia indisponível neste navegador.');}catch{toast('Não foi possível ativar tela cheia.');}}
function mount(c){
 const element=document.createElement('article');element.className='camera-window';element.dataset.id=c.id;element.tabIndex=0;element.setAttribute('aria-label',c.name+'; arraste a imagem ou ajuste as bordas mantendo a proporção');
 const player=document.createElement('camera-player'),placeholder=document.createElement('div');placeholder.className='placeholder';const title=document.createElement('strong'),message=document.createElement('span');title.textContent=c.name;message.textContent='Conectando…';placeholder.append(title,message);
 const bar=document.createElement('div');bar.className='feed-controls';bar.setAttribute('aria-label','Controles de '+c.name);
 const pause=control('pause','pause','Pausar '+c.name,()=>{layout.tiles[c.id].paused=!layout.tiles[c.id].paused;startCard(c.id);refreshControls();save();});
 const sound=control('sound','mute','Som de '+c.name,()=>{player.video.muted=!player.video.muted;if(!player.video.muted)player.play();refreshControls();});
 const volume=document.createElement('input');volume.type='range';volume.min=0;volume.max=1;volume.step=.05;volume.value=0;volume.setAttribute('aria-label','Volume de '+c.name);volume.addEventListener('input',()=>{player.video.volume=Number(volume.value);player.video.muted=Number(volume.value)===0;if(!player.video.muted)player.play();});
 const label=document.createElement('span');label.className='feed-name';label.textContent=c.name;
 const card={...c,element,player,pause,sound,volume,state:'loading',setStatus(state,text){this.state=state;message.textContent=text;placeholder.classList.toggle('inactive',state==='live');refreshControls();}};
 const pip=control('pip','pip','Picture-in-Picture de '+c.name,()=>pictureInPicture(card)),full=control('fullscreen','expand','Tela cheia de '+c.name,()=>fullscreen(card));
 const microphone=card.microphone=control('microphone','mic','Falar com '+c.name,()=>toggleVoice(card,csrf,toast));microphone.setAttribute('aria-pressed','false');
 const photo=control('snapshot','camera','Fotografar '+c.name,()=>snapshot(card,toast));
 const fps=card.fpsButton=control('fps','fps','Mostrar FPS de '+c.name,()=>{layout.tiles[c.id].fps=!layout.tiles[c.id].fps;setFPS(card,fps);save();});
 const ptz=card.ptzButton=control('ptz','ptz','Controles PTZ de '+c.name,()=>{const open=panel.hidden;closePTZ();favorites.close();panel.hidden=!open;ptz.setAttribute('aria-expanded',String(open));});ptz.setAttribute('aria-expanded','false');
 const panel=card.ptzPanel=document.createElement('div');panel.className='ptz-panel';panel.hidden=true;panel.setAttribute('aria-label','Movimento de '+c.name);
 const fpsLabel=card.fpsLabel=document.createElement('span');fpsLabel.className='fps-label';fpsLabel.title='Quadros apresentados pelo navegador por segundo';fpsLabel.hidden=true;
 const voiceLabel=card.voiceLabel=document.createElement('span');voiceLabel.className='voice-label';voiceLabel.textContent='MIC';voiceLabel.hidden=true;
 const favorite=control('favorites','favorites','Favoritos de '+c.name,()=>favorites.open(c.id,favorite));favorite.innerHTML=favorites.star;favorite.setAttribute('aria-expanded','false');
 configurePTZ(card,panel);bar.append(pause,sound,volume,label,microphone,photo,fps,ptz,favorite,pip,full);element.append(player,placeholder,fpsLabel,voiceLabel,panel,bar);
 for(const edge of ['n','s','e','w','nw','ne','sw','se']){const h=document.createElement('span');h.className='resize-handle';h.dataset.edge=edge;h.setAttribute('aria-hidden','true');element.append(h);}
 cards.set(c.id,card);player.notify=(state,text)=>card.setStatus(state,text);$('#camera-stage').append(element);setFPS(card,fps);
 player.video.addEventListener('volumechange',()=>{if(!player.video.muted)for(const other of cards.values())if(other!==card&&!other.player.video.muted)other.player.video.muted=true;refreshControls();});
 player.video.addEventListener('loadedmetadata',()=>{const aspect=player.video.videoWidth/player.video.videoHeight;if(!Number.isFinite(aspect)||aspect<=0)return;const t=layout.tiles[c.id];t.aspect=aspect;Object.assign(t,bounds(t,view()));if(layout.manual){draw();save();}else{cancelAnimationFrame(aspectFrame);aspectFrame=requestAnimationFrame(()=>fit());}});
 const pipChanged=()=>{pip.setAttribute('aria-pressed',String(isPiP(card)));if(document.hidden&&!isPiP(card))player.stop();};
 for(const event of ['enterpictureinpicture','leavepictureinpicture','webkitpresentationmodechanged'])player.video.addEventListener(event,pipChanged);
 configurePointer(card);element.addEventListener('dblclick',e=>{if(!e.target.closest('.feed-controls,.resize-handle,.ptz-panel,.favorites-panel'))fullscreen(card);});
 element.addEventListener('keydown',e=>{if(e.target!==element||!['ArrowLeft','ArrowRight','ArrowUp','ArrowDown'].includes(e.key))return;e.preventDefault();select(c.id);const d=e.shiftKey?10:1,dx=e.key==='ArrowLeft'?-d:e.key==='ArrowRight'?d:0,dy=e.key==='ArrowUp'?-d:e.key==='ArrowDown'?d:0,t=layout.tiles[c.id];Object.assign(t,e.altKey?resizeRect(t,dx,dy,'se',[],view()):bounds({...t,x:t.x+dx,y:t.y+dy},view()));layout.manual=true;draw();save();});
}
function setFPS(card,button){card.stopFPS?.();card.stopFPS=null;const on=layout.tiles[card.id].fps;button.setAttribute('aria-pressed',String(on));if(on){card.fpsLabel.textContent='… FPS';card.stopFPS=watchFPS(card);}}
function ptzIcon(direction){const rotate={up:0,right:90,down:180,left:270}[direction];return '<svg viewBox="0 0 24 24" aria-hidden="true">'+(direction==='stop'?'<rect x="8" y="8" width="8" height="8"/>':'<path transform="rotate('+rotate+' 12 12)" d="M12 20V4m-6 6 6-6 6 6"/>')+'</svg>';}
function closePTZ(except=null){for(const c of cards.values())if(c!==except&&c.ptzPanel){c.ptzPanel.hidden=true;c.ptzButton.setAttribute('aria-expanded','false');c.stopPTZ?.();}}
function configurePTZ(card,panel){
 let command=null,held=false;
 const stop=card.stopPTZ=()=>{held=false;command?.stop();command=null;for(const b of panel.querySelectorAll('button'))b.classList.remove('pressed');};
 for(const [direction,text,label]of [['up','↑','Cima'],['left','←','Esquerda'],['stop','■','Parar'],['right','→','Direita'],['down','↓','Baixo']]){
  const b=document.createElement('button');b.type='button';b.dataset.direction=direction;b.innerHTML=ptzIcon(direction);b.title=label;b.setAttribute('aria-label',label+' — '+card.name);panel.append(b);
  if(direction==='stop'){b.addEventListener('click',async()=>{stop();const c=command=new CameraControl(card.id,'ptz',csrf,toast);try{await c.connect();c.send({type:'halt'});}catch(e){if(!c.closed)toast(e.message);c.stop();}});continue;}
  const begin=async()=>{stop();if(direction==='stop')return;held=true;b.classList.add('pressed');const c=command=new CameraControl(card.id,'ptz',csrf,toast);c.onstop=()=>{if(command===c){held=false;b.classList.remove('pressed');command=null;}};try{await c.connect();if(held&&command===c)c.send({type:'move',direction});else c.stop();}catch(e){if(!c.closed)toast(e.message);c.stop();}};
  b.addEventListener('pointerdown',e=>{if(e.button!==0)return;e.preventDefault();b.setPointerCapture(e.pointerId);begin();});
  for(const event of ['pointerup','pointercancel','lostpointercapture'])b.addEventListener(event,stop);
  b.addEventListener('keydown',e=>{if([' ','Enter'].includes(e.key)&&!e.repeat){e.preventDefault();begin();}});b.addEventListener('keyup',e=>{if([' ','Enter'].includes(e.key)){e.preventDefault();stop();}});b.addEventListener('blur',stop);
 }
}
function configurePointer(card){
 const {element,id}=card;
 installGestures(card,{select:()=>select(id),tile:()=>layout.tiles[id],fullscreen:()=>document.fullscreenElement===element,save,
  scroll:()=>{const grid=$('#camera-grid'),r=grid.getBoundingClientRect();return{top:grid.scrollTop,topEdge:r.top,bottom:r.bottom,by:n=>grid.scrollTop+=n};},
  apply:(origin,dx,dy,edge)=>{const others=[...cards.keys()].filter(x=>x!==id).map(x=>layout.tiles[x]);Object.assign(layout.tiles[id],edge?resizeRect(origin,dx,dy,edge,others,view()):moveRect({...origin,x:origin.x+dx,y:origin.y+dy},others,view()));layout.manual=true;draw();}
 });
}
function refreshLibrary(selected=''){const menu=$('#layout-preset');menu.replaceChildren();for(const [value,label]of [['mosaic','Mosaico'],['columns','Colunas'],['row','Em linha'],['spotlight','Destaque'],['stack','Vertical']])menu.add(new Option(label,value));library.forEach((v,i)=>menu.add(new Option(v.name,'saved:'+i)));menu.value=selected||layout.mode;$('#delete-layout').disabled=!menu.value.startsWith('saved:');}
async function showViewer(data){csrf=data.csrf;cameras=(await api('/api/cameras')).cameras;$('#login-view').hidden=true;$('#viewer-view').hidden=false;document.body.classList.add('monitor');$('#login-error').textContent='';$('#password').value='';const target=$('#target');target.replaceChildren(new Option('Todas','all'));for(const c of cameras)target.add(new Option(c.name,c.id));document.documentElement.style.setProperty('--bar-height',$('#controls').getBoundingClientRect().height+'px');let saved=null,stored=[];try{const own=localStorage.getItem(STORAGE_KEY),previous=localStorage.getItem('go2rtc-viewer-layout-0.6');saved=JSON.parse(own||previous||localStorage.getItem('go2rtc-viewer-layout-0.5')||localStorage.getItem('go2rtc-viewer-layout-0.4'));if(!own&&!previous&&saved?.tiles)for(const t of Object.values(saved.tiles))t.fps=true;if(!own&&view().w<720){saved=saved||{};saved.manual=false;saved.mode='stack';}stored=JSON.parse(localStorage.getItem(LIBRARY_KEY)||localStorage.getItem('go2rtc-viewer-presets-0.6')||localStorage.getItem('go2rtc-viewer-presets-0.5')||localStorage.getItem('go2rtc-viewer-presets-0.4'));}catch{}layout=normalizeLayout(saved,cameras,view());library=normalizeLibrary(stored,cameras);active=true;for(const c of cameras)mount(c);draw();refreshControls();refreshLibrary();save();for(const c of cameras)startCard(c.id);}
$('#login-form').addEventListener('submit',async e=>{e.preventDefault();$('#login-submit').disabled=true;$('#login-error').textContent='';const password=$('#password').value;$('#password').value='';try{await showViewer(await api('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({password})}));}catch(error){$('#login-error').textContent=error.message;$('#password').focus();}finally{$('#login-submit').disabled=false;}});
$('#show-password').addEventListener('click',()=>{const v=$('#password');v.type=v.type==='password'?'text':'password';$('#show-password').textContent=v.type==='password'?'Mostrar':'Ocultar';});
$('#logout').addEventListener('click',async()=>{try{await api('/api/logout',{method:'POST',headers:{'X-CSRF-Token':csrf}});showLogin();}catch{toast('Não foi possível sair.');}});
$('#target').addEventListener('change',()=>{if($('#target').value==='all'){for(const c of cards.values())c.element.classList.remove('selected');refreshControls();}else select($('#target').value);});
for(const [selector,profile]of [['#all-light','leve'],['#all-main','principal']])$(selector).addEventListener('click',()=>{for(const id of targets())if(layout.tiles[id].profile!==profile){layout.tiles[id].profile=profile;startCard(id);}refreshControls();save();});
$('#layout-preset').addEventListener('change',()=>{const value=$('#layout-preset').value;if(value.startsWith('saved:')){const preset=library[Number(value.slice(6))];if(!preset)return;const next=normalizeLayout(preset.layout,cameras,view());for(const id of cards.keys()){next.tiles[id].profile=layout.tiles[id].profile;next.tiles[id].paused=layout.tiles[id].paused;next.tiles[id].fps=layout.tiles[id].fps;next.tiles[id].aspect=layout.tiles[id].aspect;Object.assign(next.tiles[id],bounds(next.tiles[id],view()));}layout=next;for(const c of cards.values())setFPS(c,c.fpsButton);draw();save();}else fit(value);$('#delete-layout').disabled=!value.startsWith('saved:');});
$('#reset-layout').addEventListener('click',()=>{fit();refreshLibrary();});
$('#save-layout').addEventListener('click',()=>{$('#layout-name').value='';$('#save-dialog').showModal();$('#layout-name').focus();});$('#cancel-save').addEventListener('click',()=>$('#save-dialog').close());
$('#save-form').addEventListener('submit',e=>{e.preventDefault();const name=$('#layout-name').value.trim();if(!name)return;let i=library.findIndex(x=>x.name===name);if(i<0){if(library.length>=20){toast('Limite de20layouts salvos. Exclua um antes de salvar outro.');return;}i=library.length;}const copy=JSON.parse(JSON.stringify(layout));copy.manual=true;library[i]={name,layout:copy};saveLibrary();refreshLibrary('saved:'+i);$('#save-dialog').close();toast('Layout salvo neste navegador.');});
$('#delete-layout').addEventListener('click',()=>{const value=$('#layout-preset').value;if(!value.startsWith('saved:'))return;library.splice(Number(value.slice(6)),1);saveLibrary();refreshLibrary();toast('Layout removido deste navegador.');});
function viewportChanged(){if(!active)return;document.documentElement.style.setProperty('--bar-height',$('#controls').getBoundingClientRect().height+'px');layout=normalizeLayout(layout,cameras,view());draw();save();}
addEventListener('resize',viewportChanged);new ResizeObserver(viewportChanged).observe($('#controls'));
function stopControls(){favorites.close();closePTZ();stopVoice();for(const c of cards.values()){c.stopPTZ?.();c.cancelDrag?.();}}
document.addEventListener('visibilitychange',()=>{if(!active)return;if(document.hidden)stopControls();for(const c of cards.values()){if(document.hidden){if(!isPiP(c))c.player.stop();}else if(!c.player.enabled&&!layout.tiles[c.id].paused)startCard(c.id);}});
addEventListener('blur',()=>{for(const c of cards.values())c.stopPTZ?.();});addEventListener('pagehide',stopControls);
setInterval(async()=>{if(!active||(document.hidden&&![...cards.values()].some(isPiP)))return;try{csrf=(await api('/api/session')).csrf;}catch{}},60000);
api('/api/session').then(showViewer).catch(()=>{}).finally(()=>$('#login-submit').disabled=false);


function clearViewerSelection(){const s=getSelection();const n=s?.anchorNode?.nodeType===1?s.anchorNode:s?.anchorNode?.parentElement;if(n?.closest('#viewer-view'))s.removeAllRanges();}
function outsidePanels(e){for(const c of cards.values())if(c.ptzPanel&&!c.ptzPanel.hidden&&!c.ptzPanel.contains(e.target)&&!c.ptzButton.contains(e.target)){c.ptzPanel.hidden=true;c.ptzButton.setAttribute('aria-expanded','false');c.stopPTZ?.();}favorites.outside(e.target);clearViewerSelection();}
document.addEventListener('pointerdown',outsidePanels,true);document.addEventListener('touchstart',outsidePanels,{capture:true,passive:true});
document.addEventListener('keydown',e=>{if(e.key==='Escape'){closePTZ();favorites.close();}});
for(const event of ['selectstart','contextmenu','dragstart'])document.addEventListener(event,e=>{const n=e.target.nodeType===1?e.target:e.target.parentElement;if(n?.closest('#viewer-view')&&!n.closest('input:not([type=range]),textarea,[contenteditable=true]')){e.preventDefault();clearViewerSelection();}},true);
$('#camera-grid').addEventListener('scroll',()=>favorites.close(),{passive:true});
