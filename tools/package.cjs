const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),cp=require('node:child_process');
const {zip,unzip}=require('./archive.cjs');const root=path.resolve(__dirname,'..');
const sha=b=>crypto.createHash('sha256').update(b).digest('hex').toUpperCase();
const audited=cp.spawnSync(process.execPath,[path.join(__dirname,'audit.cjs'),root],{encoding:'utf8',windowsHide:true});if(audited.status!==0)throw Error('Source audit failed');
const output=path.join(root,'out'),release=path.join(output,'releases');fs.mkdirSync(release,{recursive:true});
const build=JSON.parse(fs.readFileSync(path.join(output,'BUILD-REPORT.json'),'utf8'));
const validation=JSON.parse(fs.readFileSync(path.join(root,'docs/VALIDATION.json'),'utf8'));
if(build.tests.some(e=>e.failed>0))throw Error('Build tests failed');
function walk(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{if(['out','.git','.cache','.work','__pycache__'].includes(e.name))return[];const f=path.join(dir,e.name);if(e.isSymbolicLink())throw Error('Symlink');return e.isDirectory()?walk(f):[f];});}
function entry(file,name){return{name,data:fs.readFileSync(file),mode:0o100644};}
const common=[entry(path.join(root,'LICENSE'),'LICENSE'),entry(path.join(root,'README.md'),'README.md'),entry(path.join(output,'THIRD-PARTY-NOTICES.txt'),'THIRD-PARTY-NOTICES.txt'),entry(path.join(output,'DEPENDENCIES.json'),'DEPENDENCIES.json'),entry(path.join(root,'docs/VALIDATION.json'),'VALIDATION.json'),entry(path.join(__dirname,'verify.cjs'),'tools/verify.cjs'),entry(path.join(__dirname,'archive.cjs'),'tools/archive.cjs')];
function finish(platform,entries){
 const manifest={product:'SENTINELLA RTC',distribution:'0.6.3-audit.1',platform,credentialsIncluded:false,sourceCompanion:'SENTINELLA-RTC-0.6.3-audit.1-source.zip',files:entries.map(e=>({file:e.name,bytes:e.data.length,sha256:sha(e.data)})).sort((a,b)=>(a.file<b.file?-1:a.file>b.file?1:0))};
 const m=Buffer.from(JSON.stringify(manifest,null,2)+'\n');entries.push({name:'MANIFEST.json',data:m});
 entries.push({name:'SHA256SUMS',data:Buffer.from([...manifest.files.map(e=>e.sha256+'  '+e.file),sha(m)+'  MANIFEST.json'].join('\n')+'\n')});
 const file=path.join(release,'SENTINELLA-RTC-0.6.3-audit.1-'+platform+'.zip');if(fs.existsSync(file))throw Error('Release archive exists; choose a new version/output before overwriting');zip(entries,file);
 const actual=unzip(file),byName=new Map(actual.map(e=>[e.name,e.data]));if(actual.length!==entries.length)throw Error('ZIP inventory mismatch');for(const e of entries)if(sha(byName.get(e.name))!==sha(e.data))throw Error('ZIP roundtrip mismatch');
 return{file:path.basename(file),bytes:fs.statSync(file).size,sha256:sha(fs.readFileSync(file)),payloads:actual.length};
}
const generatedMetadata=new Set(['DEPENDENCIES.json','THIRD-PARTY-NOTICES.txt']);
const source=walk(root).filter(f=>!generatedMetadata.has(path.relative(root,f).split(path.sep).join('/'))).map(f=>entry(f,path.relative(root,f).split(path.sep).join('/')));
for(const name of ['DEPENDENCIES.json','THIRD-PARTY-NOTICES.txt'])source.push(entry(path.join(output,name),name));
const windows=[...common];for(const name of ['viewer.exe','go2rtc.exe'])windows.push(entry(path.join(output,'windows/bin',name),'bin/'+name));
for(const f of walk(path.join(root,'platform/windows')))windows.push(entry(f,path.relative(path.join(root,'platform/windows'),f).split(path.sep).join('/')));
windows.push(entry(path.join(root,'docs/WINDOWS.md'),'WINDOWS.md'));
const arm=[...common];for(const name of ['sentinella-rtc','go2rtc-viewer-armv7'])arm.push({...entry(path.join(output,'linux-armv7',name),'bin/'+name),mode:0o100755});
for(const f of walk(path.join(root,'platform/armbian')))arm.push(entry(f,'installation/'+path.relative(path.join(root,'platform/armbian'),f).split(path.sep).join('/')));
arm.push(entry(path.join(root,'platform/NTP-LOCAL-E-OPERACAO-SEM-WAN.md'),'NTP-LOCAL-E-OPERACAO-SEM-WAN.md'));
const releases=[finish('source',source),finish('windows-x64',windows),finish('linux-armv7',arm)];
fs.writeFileSync(path.join(release,'RELEASES.json'),JSON.stringify({distribution:'0.6.3-audit.1',githubPublished:false,validation,releases},null,2)+'\n');fs.writeFileSync(path.join(release,'SHA256SUMS'),releases.map(e=>e.sha256+'  '+e.file).join('\n')+'\n');
console.log(JSON.stringify({result:'PACKAGES_READY',releases},null,2));
