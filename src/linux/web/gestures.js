// Native one-finger scrolling; a stationary hold activates drag. Touch events
// can cancel the first move after the delay, before the browser claims its pan.
export const HOLD_MS=450, SLOP=8;
export function installGestures(card,{select,tile,scroll,apply,save,fullscreen}){
 const el=card.element;let pointer=null,touch=null,timer=0;
 const blocked=target=>target.closest('.feed-controls,.ptz-panel,.favorites-panel');
 const releaseTouch=()=>{clearTimeout(timer);timer=0;if(touch?.moved)save();touch=null;if(!pointer)el.classList.remove('moving');};
 const releasePointer=()=>{if(pointer?.moved)save();pointer=null;if(!touch?.held)el.classList.remove('moving');};
 card.cancelDrag=()=>{releasePointer();releaseTouch();};
 function origin(x,y,edge=''){return{...tile(),px:x,py:y,scroll:scroll().top,edge,moved:false};}
 function move(start,x,y){
  const pane=scroll();if(y>pane.bottom-30)pane.by(12);else if(y<pane.topEdge+30)pane.by(-12);
  const dx=x-start.px,dy=y-start.py+scroll().top-start.scroll;
  if(!start.moved&&Math.hypot(dx,dy)<3)return;
  start.moved=true;el.classList.add('moving');apply(start,dx,dy,start.edge);
 }
 el.addEventListener('pointerdown',e=>{
  select();if(e.button!==0||blocked(e.target)||fullscreen())return;
  const edge=e.target.closest('.resize-handle')?.dataset.edge||'';
  if(e.pointerType==='touch'&&!edge)return;
  e.preventDefault();el.focus({preventScroll:true});el.setPointerCapture(e.pointerId);pointer=origin(e.clientX,e.clientY,edge);
 });
 el.addEventListener('pointermove',e=>{if(pointer)move(pointer,e.clientX,e.clientY);});
 for(const event of ['pointerup','pointercancel','lostpointercapture'])el.addEventListener(event,releasePointer);
 el.addEventListener('touchstart',e=>{
  if(e.touches.length!==1){releaseTouch();return;}
  if(blocked(e.target)||e.target.closest('.resize-handle')||fullscreen())return;
  releaseTouch();const t=e.touches[0];touch={...origin(t.clientX,t.clientY),id:t.identifier,held:false};
  timer=setTimeout(()=>{if(!touch)return;touch.held=true;el.classList.add('moving');el.focus({preventScroll:true});},HOLD_MS);
 },{passive:true});
 el.addEventListener('touchmove',e=>{
  if(!touch)return;
  if(e.touches.length!==1){releaseTouch();return;}
  const t=Array.from(e.touches).find(t=>t.identifier===touch.id);if(!t)return;
  if(!touch.held){if(Math.hypot(t.clientX-touch.px,t.clientY-touch.py)>SLOP)releaseTouch();return;}
  if(!e.cancelable){releaseTouch();return;}
  e.preventDefault();move(touch,t.clientX,t.clientY);
 },{passive:false});
 el.addEventListener('touchend',e=>{if(touch?.held&&e.cancelable)e.preventDefault();releaseTouch();},{passive:false});
 el.addEventListener('touchcancel',releaseTouch);
}
