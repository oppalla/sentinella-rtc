// Rebuild from a relocated copy. Explicit SDK/module cache are declared inputs.
const fs=require('node:fs'),path=require('node:path'),cp=require('node:child_process');
const root=path.resolve(__dirname,'..'),args=process.argv.slice(2);
function copy(from,to){fs.mkdirSync(to,{recursive:true});for(const e of fs.readdirSync(from,{withFileTypes:true})){if(['out','.git','.cache','.work','__pycache__'].includes(e.name))continue;const src=path.join(from,e.name),dest=path.join(to,e.name);if(e.isSymbolicLink())throw Error('Symlink');if(e.isDirectory())copy(src,dest);else fs.copyFileSync(src,dest);}}
const base=path.join(root,'out/reproduction');fs.mkdirSync(base,{recursive:true});
const dest=fs.mkdtempSync(path.join(base,'clean-'));copy(root,dest);
const p=cp.spawnSync(process.execPath,[path.join(dest,'tools/build.cjs'),...args],{windowsHide:true,encoding:'utf8',maxBuffer:32*1024*1024});
if(p.error)throw p.error;if(p.status!==0){process.stderr.write(p.stderr);throw Error('Relocated source reproduction failed');}
const build=JSON.parse(fs.readFileSync(path.join(dest,'out/BUILD-REPORT.json'),'utf8'));
const refs=build.artifacts.filter(e=>e.referenceMatches!==null);
if(refs.length!==4||refs.some(e=>!e.referenceMatches))throw Error('Expected four matching production artifacts');
const report={result:'RELOCATED_SOURCE_REPRODUCED',toolchain:build.toolchain,artifacts:refs,declaredModuleCacheUsed:true,isolatedSourceDirectory:true,coldMachineOrEmptyModuleCache:false,armExecuted:false,deviceAccessed:false};
fs.writeFileSync(path.join(root,'out/REPRODUCIBILITY.json'),JSON.stringify(report,null,2)+'\n');console.log(JSON.stringify(report,null,2));
