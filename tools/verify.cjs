const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),{unzip,safe}=require('./archive.cjs');
const target=path.resolve(process.argv[2]||path.join(__dirname,'..')),sha=b=>crypto.createHash('sha256').update(b).digest('hex').toUpperCase();
function walk(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{const f=path.join(dir,e.name);if(e.isSymbolicLink())throw Error('Symlink');return e.isDirectory()?walk(f):[{name:path.relative(target,f).split(path.sep).join('/'),data:fs.readFileSync(f)}];});}
try{
 const entries=fs.statSync(target).isDirectory()?walk(target):unzip(target),byName=new Map(entries.map(e=>[e.name,e.data]));
 const m=JSON.parse(byName.get('MANIFEST.json').toString('utf8'));if(m.credentialsIncluded!==false||!Array.isArray(m.files))throw Error('Manifest invalid');
 const approved=new Set(['MANIFEST.json','SHA256SUMS']);for(const e of m.files){safe(e.file);if(approved.has(e.file))throw Error('Duplicate manifest entry');approved.add(e.file);const b=byName.get(e.file);if(!b||b.length!==e.bytes||sha(b)!==e.sha256)throw Error('File integrity mismatch');}
 if(entries.length!==approved.size||entries.some(e=>!approved.has(e.name)))throw Error('Unexpected archive files');
 const sums=byName.get('SHA256SUMS').toString('utf8').trim().split('\n');if(sums.length!==m.files.length+1)throw Error('Checksum list incomplete');for(const line of sums){const match=/^([A-F0-9]{64})  (.+)$/.exec(line);if(!match||!byName.has(match[2])||sha(byName.get(match[2]))!==match[1])throw Error('Checksum mismatch');}
 console.log(JSON.stringify({result:'PACKAGE_VERIFIED',platform:m.platform,files:entries.length,credentialsIncluded:false,scope:'Integrity and manifest; secret review is a separate check.'}));
}catch{console.error(JSON.stringify({result:'PACKAGE_REJECTED',detail:'Integrity, path or format mismatch; no file contents printed.'}));process.exitCode=1;}
