// Report locations and categories only. Never echo a discovered private value.
const fs=require('node:fs'),path=require('node:path'),cp=require('node:child_process'),crypto=require('node:crypto');
const root=path.resolve(__dirname,'..'),args=process.argv.slice(2),alerts=[];
const denyArg=args.indexOf('--private-denylist');let patterns=[];
if(denyArg>=0){const p=path.resolve(args[denyArg+1]||'');const rel=path.relative(root,p);if(!rel.startsWith('..'+path.sep)&&rel!=='..')throw Error('Private denylist must be outside the repository');patterns=JSON.parse(fs.readFileSync(p,'utf8')).patterns.map(v=>new RegExp(v.pattern,v.flags||''));}
const forbidden=/(?:^|\/)(?:config\.local\.json|runtime\.json|installation\.json|(?:vault|tls)\.(?:enc|dpapi|json|dat|bin)|known_hosts|id_rsa|id_ed25519|\.env(?:\..*)?)$|\.(?:png|jpe?g|gif|webp|bmp|ico|svg|heic|tiff?|mkv|mp4|avi|mov|wav|mp3|h26[45]|pcapng?|img|gz|zip|7z|rar|pdf|exe|dll|so|a|o|sqlite3?|db|log|pem|key|enc|dpapi|crt|pfx|p12)$/i;
const personalPath=/(?:\b[A-Z]:[\\/]Users[\\/][^\s<>\\/]+|\/(?:home|Users)\/[A-Za-z0-9_.-]+\/)/i;
const exceptionFile=path.join(root,'docs/PRIVACY-EXCEPTIONS.json');
const exceptions=fs.existsSync(exceptionFile)?JSON.parse(fs.readFileSync(exceptionFile,'utf8')).exceptions:[];
const allowed=(file,line,rule,text)=>exceptions.some(e=>e.file===file&&e.line===line&&e.rule===rule&&e.reason&&e.lineSHA256===crypto.createHash('sha256').update(text).digest('hex'));
function walk(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{if(['.git','out','.cache','.work','__pycache__'].includes(e.name))return[];const f=path.join(dir,e.name);if(e.isSymbolicLink()){alerts.push({file:path.relative(root,f),rule:'SYMLINK'});return[];}return e.isDirectory()?walk(f):[path.relative(root,f).split(path.sep).join('/')];});}
const git=cp.spawnSync('git',['ls-files','-z','--cached'],{cwd:root,encoding:'utf8',windowsHide:true});
const files=git.status===0&&git.stdout?git.stdout.split('\0').filter(Boolean):walk(root);
let addresses=0,links=0;
for(const file of files){
 if(file.startsWith('out/')||file.includes('/.git/')||forbidden.test(file))alerts.push({file,rule:'FORBIDDEN_TRACKED_FILE'});
 const f=path.resolve(root,file),rel=path.relative(root,f);if(rel.startsWith('..'+path.sep)||path.isAbsolute(rel)){alerts.push({file,rule:'OUTSIDE_ROOT'});continue;}
 if(fs.lstatSync(f).isSymbolicLink()){alerts.push({file,rule:'SYMLINK'});continue;}
 const b=fs.readFileSync(f);if(b.includes(0)){alerts.push({file,rule:'BINARY_CONTENT'});continue;}
 b.toString('utf8').split(/\r?\n/).forEach((line,i)=>{
  if(personalPath.test(line)&&!allowed(file,i+1,'PERSONAL_PATH',line))alerts.push({file,line:i+1,rule:'PERSONAL_PATH'});
  for(const p of patterns){p.lastIndex=0;if(p.test(line))alerts.push({file,line:i+1,rule:'PRIVATE_IDENTIFIER'});}
  addresses+=(line.match(/\b(?:\d{1,3}\.){3}\d{1,3}\b/g)||[]).length;
  links+=(line.match(/\b(?:https?|rtsp|dvrip|stun|turn):/g)||[]).length;
 });
}
console.log(JSON.stringify({result:alerts.length?'PRIVACY_REVIEW_FAILED':'PRIVACY_PRECHECK_OK',files:files.length,privateDenylistUsed:patterns.length>0,addressOccurrencesForManualReview:addresses,linkOccurrencesForManualReview:links,alerts,valuesPrinted:false,scope:'Tracked files when available, otherwise selected source tree. Manual review and complete history review remain required.'},null,2));
if(alerts.length)process.exitCode=1;
