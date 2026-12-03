// Aspect-locked geometry. No DOM replacement or media reconnection during edits.
export const STORAGE_KEY='go2rtc-viewer-layout-0.6.1', LIBRARY_KEY='go2rtc-viewer-presets-0.6.1';
export const GAP=2,SNAP=12;
export const MAX_HEIGHT=20000;
const finite=(v,f)=>Number.isFinite(v)?v:f;
const clamp=(v,a,b)=>Math.max(a,Math.min(b,v));
export const aspectOf=r=>clamp(finite(r.aspect,16/9),.15,8);
export function bounds(r,view){
 const aspect=aspectOf(r),max=Math.max(1,Math.min(view.w,MAX_HEIGHT*aspect));
 const w=clamp(finite(r.w,240),Math.min(96,max),max),h=w/aspect;
 return {x:clamp(finite(r.x,0),0,Math.max(0,view.w-w)),y:clamp(finite(r.y,0),0,Math.max(0,MAX_HEIGHT-h)),w,h,aspect};
}
export function arrange(ids,tiles,view,mode='mosaic',selected=ids[0]){
 if(!ids.length)return;
 if(mode==='stack'){let y=0;for(const id of ids){const w=view.w,h=w/aspectOf(tiles[id]);Object.assign(tiles[id],{x:0,y,w,h});y+=h+GAP;}return;}
 if(mode==='spotlight'&&ids.length>1){
  const id=ids.includes(selected)?selected:ids[0],a=aspectOf(tiles[id]),w=Math.min(view.w*.7,view.h*a);
  Object.assign(tiles[id],bounds({...tiles[id],x:0,y:0,w},view));
  const others=ids.filter(x=>x!==id),side={w:Math.max(1,view.w-w-GAP),h:view.h};
  arrange(others,tiles,side,'columns');for(const key of others)tiles[key].x+=w+GAP;return;
 }
 const vertical=mode==='columns',W=vertical?view.h:view.w,H=vertical?view.w:view.h;
 let best=null;
 for(let mask=0;mask<(1<<(ids.length-1));mask++){
  if(mode==='row'&&mask!==0)continue;
  const rows=[[]];ids.forEach((id,i)=>{rows.at(-1).push(id);if(i<ids.length-1&&(mask&(1<<i)))rows.push([])});
  const ratio=id=>vertical?1/aspectOf(tiles[id]):aspectOf(tiles[id]);
  const heights=rows.map(row=>(W-GAP*(row.length-1))/row.reduce((s,id)=>s+ratio(id),0));
  const scale=Math.min(1,(H-GAP*(rows.length-1))/heights.reduce((s,h)=>s+h,0));
  const area=rows.reduce((s,row,i)=>s+heights[i]**2*scale**2*row.reduce((a,id)=>a+ratio(id),0),0);
  const score=area*Math.min(...heights)/Math.max(...heights);
  if(!best||score>best.score)best={rows,heights,scale,score};
 }
 let y=0;best.rows.forEach((row,i)=>{const h=best.heights[i]*best.scale;let x=0;for(const id of row){const w=h*(vertical?1/aspectOf(tiles[id]):aspectOf(tiles[id]));Object.assign(tiles[id],{x:vertical?y:x,y:vertical?x:y,w:vertical?h:w,h:vertical?w:h});x+=w+GAP;}y+=h+GAP;});
}
export function normalizeLayout(raw,cameras,view){
 const v=raw&&typeof raw==='object'?raw:{},tiles={};
 const scale=view.w/Math.max(1,finite(v.view?.w,view.w));
 for(const c of cameras){const t=v.tiles?.[c.id]||{};tiles[c.id]={...bounds({x:t.x*scale,y:t.y*scale,w:t.w*scale,aspect:t.aspect},view),profile:t.profile==='principal'?'principal':'leve',paused:t.paused===true,fps:t.fps!==false};}
 const mode=['mosaic','columns','row','spotlight','stack'].includes(v.mode)?v.mode:(view.w<720?'stack':'mosaic');
 const result={view:{...view},manual:v.manual===true,mode,tiles};
 if(!result.manual)arrange(cameras.map(c=>c.id),tiles,view,mode);
 return result;
}
const near=(v,targets)=>targets.reduce((a,t)=>Math.abs(t-v)<Math.abs(a-v)&&Math.abs(t-v)<=SNAP?t:a,v+SNAP+.01);
function snapped(v,targets){const x=near(v,targets);return Math.abs(x-v)<=SNAP?x:v;}
export function moveRect(rect,others,view){
 const r=bounds(rect,view),xs=[0,view.w-r.w],ys=[0];
 for(const o of others){if(r.y+r.h>=o.y-SNAP&&r.y<=o.y+o.h+SNAP)xs.push(o.x,o.x+o.w+GAP,o.x-r.w-GAP,o.x+o.w-r.w);if(r.x+r.w>=o.x-SNAP&&r.x<=o.x+o.w+SNAP)ys.push(o.y,o.y+o.h+GAP,o.y-r.h-GAP,o.y+o.h-r.h);}
 return bounds({...r,x:snapped(r.x,xs),y:snapped(r.y,ys)},view);
}
export function resizeRect(start,dx,dy,edge,others,view){
 const a=aspectOf(start),west=edge.includes('w'),north=edge.includes('n'),horizontal=/[ew]/.test(edge),vertical=/[ns]/.test(edge);
 let delta=horizontal?(west?-dx:dx):0;
 if(vertical&&(!horizontal||Math.abs(dy*a)>Math.abs(delta)))delta=(north?-dy:dy)*a;
 const ax=start.x+(west?start.w:0),ay=start.y+(north?start.h:0);
 const maxW=Math.min(west?ax:view.w-ax,(north?ay:MAX_HEIGHT-ay)*a),minW=Math.min(96,maxW);
 let w=clamp(start.w+delta,minW,maxW),candidates=[];
 const xt=[0,view.w],yt=[0];
 for(const o of others){xt.push(o.x-GAP,o.x+o.w+GAP,o.x,o.x+o.w);yt.push(o.y-GAP,o.y+o.h+GAP,o.y,o.y+o.h);}
 for(const x of xt){const candidate=west?ax-x:x-ax;if(candidate>=minW&&candidate<=maxW&&Math.abs(candidate-w)<=SNAP)candidates.push(candidate);}
 for(const y of yt){const candidate=(north?ay-y:y-ay)*a;if(candidate>=minW&&candidate<=maxW&&Math.abs(candidate-w)/a<=SNAP)candidates.push(candidate);}
 candidates.sort((x,y)=>Math.abs(x-w)-Math.abs(y-w));if(candidates.length)w=candidates[0];
 return {x:west?ax-w:ax,y:north?ay-w/a:ay,w,h:w/a,aspect:a};
}
export function normalizeLibrary(raw,cameras){
 if(!Array.isArray(raw))return [];
 const names=new Set();return raw.filter(v=>v&&typeof v.name==='string'&&v.name.trim().length>0&&v.name.trim().length<=48&&!names.has(v.name.trim())&&names.add(v.name.trim())).slice(0,20).map(v=>({name:v.name.trim(),layout:normalizeLayout(v.layout,cameras,{w:Math.max(1,finite(v.layout?.view?.w,1280)),h:Math.max(1,finite(v.layout?.view?.h,720))})}));
}
