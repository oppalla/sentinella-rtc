const star='<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2-5.6-3-5.6 3 1.1-6.2L3 9.6l6.2-.9z"/></svg>';
export function createFavorites({request,csrf,cameras,toast,beforeOpen,beforeGo}){
 const panel=document.createElement('section');panel.className='favorites-panel';panel.hidden=true;panel.setAttribute('role','dialog');panel.setAttribute('aria-label','Favoritos da câmera');
 panel.innerHTML='<header><strong>Favoritos</strong><button type="button" data-close aria-label="Fechar favoritos">×</button></header><label class="sr-only" for="favorite-camera">Câmera dos favoritos</label><select id="favorite-camera" aria-label="Câmera dos favoritos"></select><p class="favorites-camera"></p><div class="favorites-list" role="group" aria-label="Posições salvas"></div><button type="button" class="favorites-refresh">Atualizar</button>';
 const chooser=panel.querySelector('select'),name=panel.querySelector('.favorites-camera'),list=panel.querySelector('.favorites-list'),refresh=panel.querySelector('.favorites-refresh');
 let camera='',trigger=null,sequence=0,abort=null,busy=false;
 const setMessage=t=>{list.replaceChildren();const p=document.createElement('p');p.className='favorites-message';p.textContent=t;list.append(p);};
 function close(){sequence++;abort?.abort();abort=null;panel.hidden=true;trigger?.setAttribute('aria-expanded','false');trigger=null;busy=false;}
 function position(){if(panel.hidden||!trigger)return;const r=trigger.getBoundingClientRect(),w=Math.min(260,innerWidth-16);panel.style.width=w+'px';panel.style.left=Math.max(8,Math.min(innerWidth-w-8,r.right-w))+'px';const h=Math.min(panel.offsetHeight,innerHeight-60);panel.style.top=Math.max(8,Math.min(innerHeight-h-44,r.top-h-8))+'px';}
 async function load(force=false){
  const token=++sequence;abort?.abort();abort=new AbortController();const selected=camera;
  chooser.value=camera;name.textContent=cameras().find(c=>c.id===camera)?.name||camera;refresh.disabled=true;setMessage('Consultando a câmera…');position();
  try{
   const data=await request('/api/presets?camera='+encodeURIComponent(camera)+(force?'&refresh=1':''),{signal:abort.signal});
   if(token!==sequence||panel.hidden||selected!==camera)return;list.replaceChildren();
   if(!data.presets.length)setMessage('Nenhum favorito salvo nesta câmera.');
   for(const preset of data.presets){const b=document.createElement('button');b.type='button';b.className='favorite-position';b.dataset.preset=String(preset.id);b.textContent=preset.name;b.addEventListener('click',()=>go(preset));list.append(b);}
  }catch(e){if(token===sequence&&!panel.hidden&&e.name!=='AbortError')setMessage(e.message);}
  finally{if(token===sequence){refresh.disabled=false;position();}}
 }
 async function go(preset){
  if(busy)return;busy=true;beforeGo(camera);for(const b of list.querySelectorAll('button'))b.disabled=true;
  try{await request('/api/presets/goto',{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':csrf()},body:JSON.stringify({camera,id:preset.id})});toast('Favorito acionado: '+preset.name);close();}
  catch(e){toast(e.message);busy=false;for(const b of list.querySelectorAll('button'))b.disabled=false;}
 }
 function open(id,button,global=false){
  if(!panel.hidden&&trigger===button){close();return;}
  close();beforeOpen();camera=cameras().some(c=>c.id===id)?id:cameras()[0]?.id;if(!camera)return;
  trigger=button;chooser.replaceChildren(...cameras().map(c=>new Option(c.name,c.id)));chooser.hidden=!global;name.hidden=global;
  // Remain a descendant of a fullscreen feed when opened through its button.
  const feed=button.closest('.camera-window');(feed&&(document.fullscreenElement===feed||feed.classList.contains('focused'))?feed:document.querySelector('#viewer-view')).append(panel);panel.hidden=false;trigger.setAttribute('aria-expanded','true');load();
 }
 chooser.addEventListener('change',()=>{camera=chooser.value;load();});refresh.addEventListener('click',()=>load(true));panel.querySelector('[data-close]').addEventListener('click',close);
 const outside=target=>{if(!panel.hidden&&!panel.contains(target)&&!trigger?.contains(target))close();};
 addEventListener('resize',position);
 return{open,close,outside,star,isOpen:()=>!panel.hidden};
}
