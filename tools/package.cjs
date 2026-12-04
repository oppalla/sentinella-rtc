const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),cp=require('node:child_process');
const {zip,unzip}=require('./archive.cjs');const root=path.resolve(__dirname,'..');
const sha=b=>crypto.createHash('sha256').update(b).digest('hex').toUpperCase();
const audited=cp.spawnSync(process.execPath,[path.join(__dirname,'audit.cjs'),root],{encoding:'utf8',windowsHide:true});if(audited.status!==0)throw Error('Source audit failed');
const output=path.join(root,'out'),release=path.join(output,'releases');fs.mkdirSync(release,{recursive:true});
const build=JSON.parse(fs.readFileSync(path.join(output,'BUILD-REPORT.json'),'utf8'));
const validation=JSON.parse(fs.readFileSync(path.join(root,'docs/VALIDATION.json'),'utf8'));
const version=validation.distribution;
if(!/^\d+\.\d+\.\d+(?:-[A-Za-z0-9.]+)?$/.test(version)||build.distribution!==version)throw Error('Build/package version mismatch');
if(build.tests.some(e=>e.failed>0))throw Error('Build tests failed');
for(const target of ['windows','fixture'])if(!build.tests.some(e=>e.target===target&&e.passed>0&&e.failed===0))throw Error('Required synthetic gateway tests missing');
const references=JSON.parse(fs.readFileSync(path.join(root,'references.json'),'utf8'));
for(const [file,target,kind]of [['windows/bin/viewer.exe','windows','gateway'],['windows/bin/go2rtc.exe','windows','engine'],['linux-armv7/sentinella-rtc','linux-armv7','gateway'],['linux-armv7/go2rtc-viewer-armv7','linux-armv7','engine']]){
 const artifact=build.artifacts.find(e=>e.file===file),actual=sha(fs.readFileSync(path.join(output,file)));
 if(!artifact||artifact.referenceMatches!==true||artifact.sha256!==actual||references[target][kind]!==actual)throw Error('Unverified production binary: '+file);
}
function walk(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{if(['out','.git','.cache','.work','__pycache__'].includes(e.name))return[];const f=path.join(dir,e.name);if(e.isSymbolicLink())throw Error('Symlink');return e.isDirectory()?walk(f):[f];});}
function entry(file,name){return{name,data:fs.readFileSync(file),mode:0o100644};}
const common=[entry(path.join(root,'LICENSE'),'LICENSE'),entry(path.join(root,'src/engine/LICENSE'),'LICENSE-go2rtc.txt'),entry(path.join(output,'THIRD-PARTY-NOTICES.txt'),'THIRD-PARTY-NOTICES.txt'),entry(path.join(output,'DEPENDENCIES.json'),'DEPENDENCIES.json'),entry(path.join(root,'docs/VALIDATION.json'),'VALIDATION.json'),entry(path.join(__dirname,'verify.cjs'),'tools/verify.cjs'),entry(path.join(__dirname,'archive.cjs'),'tools/archive.cjs')];
for(const name of ['PRIVACY-REVIEW.md','PRIVACY-AUDIT.md','AUDITOR-PROMPT.md'])common.push(entry(path.join(root,'docs',name),'docs/'+name));
function runtimeReadme(platform){
 const windows=platform==='windows-x64';
 return {name:'README.md',data:Buffer.from('# SENTINELLA RTC '+version+' — '+platform+'\n\n'+(windows?'Leia [WINDOWS.md](WINDOWS.md). Extraia em uma pasta nova, execute configurar.cmd para cadastrar suas cinco câmeras e abra abrir-viewer.cmd.':'Leia [installation/README.md](installation/README.md) e [installation/LEIA-ME.md](installation/LEIA-ME.md). Este pacote exige Linux ARMv7 e a integração depende de um gravador/relay existente. O instalador não cria o NVR nem instala firmware.')+'\n\nCada instalação fornece suas próprias credenciais e endereços. O pacote não inclui configurações de uma instalação. Não sobreponha uma versão ou estado existente sem uma migração validada. Os binários de uso normal não exigem Go, Node ou FFmpeg; a integração Linux tem requisitos próprios descritos no guia.\n\nConfira SHA256SUMS e MANIFEST.json. O verificador opcional tools/verify.cjs requer Node 24. Os fontes correspondentes estão no arquivo SENTINELLA-RTC-'+version+'-source.zip da mesma release.\n\nA licença do código próprio está em [LICENSE](LICENSE); avisos das dependências em [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt). Leia os [limites da revisão de privacidade](docs/PRIVACY-REVIEW.md). Cross-compilação ARM não comprova execução ou estabilidade no hardware.\n')};
}
function finish(platform,entries){
 const manifest={product:'SENTINELLA RTC',distribution:version,platform,credentialsIncluded:false,sourceCompanion:'SENTINELLA-RTC-'+version+'-source.zip',files:entries.map(e=>({file:e.name,bytes:e.data.length,sha256:sha(e.data)})).sort((a,b)=>(a.file<b.file?-1:a.file>b.file?1:0))};
 const m=Buffer.from(JSON.stringify(manifest,null,2)+'\n');entries.push({name:'MANIFEST.json',data:m});
 entries.push({name:'SHA256SUMS',data:Buffer.from([...manifest.files.map(e=>e.sha256+'  '+e.file),sha(m)+'  MANIFEST.json'].join('\n')+'\n')});
 const file=path.join(release,'SENTINELLA-RTC-'+version+'-'+platform+'.zip');if(fs.existsSync(file))throw Error('Release archive exists; choose a new version/output before overwriting');zip(entries,file);
 const actual=unzip(file),byName=new Map(actual.map(e=>[e.name,e.data]));if(actual.length!==entries.length)throw Error('ZIP inventory mismatch');for(const e of entries)if(sha(byName.get(e.name))!==sha(e.data))throw Error('ZIP roundtrip mismatch');
 return{file:path.basename(file),bytes:fs.statSync(file).size,sha256:sha(fs.readFileSync(file)),payloads:actual.length};
}
const generatedMetadata=new Set(['DEPENDENCIES.json','THIRD-PARTY-NOTICES.txt']);
const source=walk(root).filter(f=>!generatedMetadata.has(path.relative(root,f).split(path.sep).join('/'))).map(f=>entry(f,path.relative(root,f).split(path.sep).join('/')));
for(const name of ['DEPENDENCIES.json','THIRD-PARTY-NOTICES.txt'])source.push(entry(path.join(output,name),name));
const windows=[...common,runtimeReadme('windows-x64')];for(const name of ['viewer.exe','go2rtc.exe'])windows.push(entry(path.join(output,'windows/bin',name),'bin/'+name));
for(const f of walk(path.join(root,'platform/windows')))windows.push(entry(f,path.relative(path.join(root,'platform/windows'),f).split(path.sep).join('/')));
windows.push(entry(path.join(root,'docs/WINDOWS.md'),'WINDOWS.md'));
const arm=[...common,runtimeReadme('linux-armv7')];for(const name of ['sentinella-rtc','go2rtc-viewer-armv7'])arm.push({...entry(path.join(output,'linux-armv7',name),'bin/'+name),mode:0o100755});
for(const f of walk(path.join(root,'platform/armbian')))arm.push(entry(f,'installation/'+path.relative(path.join(root,'platform/armbian'),f).split(path.sep).join('/')));
arm.push(entry(path.join(root,'platform/NTP-LOCAL-E-OPERACAO-SEM-WAN.md'),'NTP-LOCAL-E-OPERACAO-SEM-WAN.md'));
const releases=[finish('source',source),finish('windows-x64',windows),finish('linux-armv7',arm)];
fs.writeFileSync(path.join(release,'RELEASES.json'),JSON.stringify({distribution:version,githubPublished:false,validation,releases},null,2)+'\n');fs.writeFileSync(path.join(release,'SHA256SUMS'),releases.map(e=>e.sha256+'  '+e.file).join('\n')+'\n');
console.log(JSON.stringify({result:'PACKAGES_READY',releases},null,2));
