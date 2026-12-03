const fs=require('node:fs'),zlib=require('node:zlib'),path=require('node:path');
const table=Array.from({length:256},(_,n)=>{for(let k=0;k<8;k++)n=n&1?0xedb88320^(n>>>1):n>>>1;return n>>>0;});
const crc32=b=>{let c=0xffffffff;for(const n of b)c=table[(c^n)&255]^(c>>>8);return(c^0xffffffff)>>>0;};
function safe(name){if(!name||name.includes('\\')||name.includes(':')||name.startsWith('/')||name.split('/').some(p=>!p||p==='.'||p==='..'))throw Error('Unsafe archive path');return name;}
function zip(entries,file){let offset=0;const chunks=[],central=[];const date=((2026-1980)<<9)|(12<<5)|3;
 for(const e of [...entries].sort((a,b)=>(a.name<b.name?-1:a.name>b.name?1:0))){const name=Buffer.from(safe(e.name)),body=e.data,compressed=zlib.deflateRawSync(body,{level:9}),crc=crc32(body),local=Buffer.alloc(30);local.writeUInt32LE(0x04034b50);local.writeUInt16LE(20,4);local.writeUInt16LE(0x800,6);local.writeUInt16LE(8,8);local.writeUInt16LE(date,12);local.writeUInt32LE(crc,14);local.writeUInt32LE(compressed.length,18);local.writeUInt32LE(body.length,22);local.writeUInt16LE(name.length,26);
  const c=Buffer.alloc(46);c.writeUInt32LE(0x02014b50);c.writeUInt16LE(0x314,4);c.writeUInt16LE(20,6);c.writeUInt16LE(0x800,8);c.writeUInt16LE(8,10);c.writeUInt16LE(date,14);c.writeUInt32LE(crc,16);c.writeUInt32LE(compressed.length,20);c.writeUInt32LE(body.length,24);c.writeUInt16LE(name.length,28);c.writeUInt32LE(((e.mode||0o100644)<<16)>>>0,38);c.writeUInt32LE(offset,42);chunks.push(local,name,compressed);central.push(c,name);offset+=local.length+name.length+compressed.length;
 }
 if(entries.length>65535||offset>0xffffffff)throw Error('ZIP32 size exceeded');
 const c=Buffer.concat(central),end=Buffer.alloc(22);end.writeUInt32LE(0x06054b50);end.writeUInt16LE(entries.length,8);end.writeUInt16LE(entries.length,10);end.writeUInt32LE(c.length,12);end.writeUInt32LE(offset,16);fs.writeFileSync(file,Buffer.concat([...chunks,c,end]));
}
function unzip(file){const b=fs.readFileSync(file),entries=[];let off=0;const seen=new Set();
 while(off+4<=b.length&&b.readUInt32LE(off)===0x04034b50){if(off+30>b.length)throw Error('Truncated ZIP');const flags=b.readUInt16LE(off+6),method=b.readUInt16LE(off+8),crc=b.readUInt32LE(off+14),size=b.readUInt32LE(off+18),length=b.readUInt32LE(off+22),n=b.readUInt16LE(off+26),extra=b.readUInt16LE(off+28);if(flags&8||method!==8||length>128*1024*1024)throw Error('Unsupported ZIP');const name=safe(b.subarray(off+30,off+30+n).toString());if(seen.has(name))throw Error('Duplicate ZIP path');seen.add(name);const begin=off+30+n+extra;if(begin+size>b.length)throw Error('Truncated payload');const data=zlib.inflateRawSync(b.subarray(begin,begin+size),{maxOutputLength:128*1024*1024});if(data.length!==length||crc32(data)!==crc)throw Error('ZIP checksum failure');entries.push({name,data});off=begin+size;}
 if(!entries.length||off+4>b.length||b.readUInt32LE(off)!==0x02014b50)throw Error('ZIP central directory missing');return entries;
}
module.exports={zip,unzip,safe};
