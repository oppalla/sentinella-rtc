// Scan a selected clean tree without printing any matched value or secret.
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const root=path.resolve(process.argv[2]||path.join(__dirname,'..'));
const skip=new Set(['out','.cache','.work','.git','__pycache__']);
const rules=[
 ['PRIVATE_KEY',/-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----/],
 ['TOKEN',/\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{30,}|sk-(?:proj-)?[A-Za-z0-9_-]{30,}|AKIA[A-Z0-9]{16})\b/],
 ['PERSONAL_PATH',/\b[A-Z]:[\\/]Users[\\/][^\s<>\\/]+/i],
 ['AUTHENTICATED_URL',/\b(?:rtsp|dvrip|https?|ssh|smb):\/\/[^\s/"']+:[^\s/@"']+@/i],
 ['LITERAL_SECRET',/\b(?:password|passwd|secret|api_key|access_token)\s*(?::=|:|=)\s*["'][^"'\s]{4,}["']/i]
];
const forbidden=/(?:^|\/)(?:vault\.(?:enc|dpapi)|tls\.(?:enc|dpapi)|known_hosts|id_ed25519|id_rsa|config\.local\.json|runtime\.json|installation\.json|\.env(?:\..*)?)$|\.(?:pcapng?|mkv|mp4|key|pem|dpapi|enc|sqlite3|img|exe|zip)$/i;
function files(dir){return fs.readdirSync(dir,{withFileTypes:true}).flatMap(e=>{if(skip.has(e.name))return[];const file=path.join(dir,e.name);if(e.isSymbolicLink())throw Error('SYMLINK');return e.isDirectory()?files(file):[file];});}
function scan(text,file){const a=[];text.split(/\r?\n/).forEach((line,i)=>{for(const [rule,re]of rules)if(re.test(line))a.push({file,line:i+1,rule});});return a;}
if(process.argv.includes('--self-test')){
 for(const [name,text]of [['PRIVATE_KEY','-----BEGIN '+'PRIVATE KEY-----'],['TOKEN','ghp_'+'a'.repeat(36)],['PERSONAL_PATH',['C:','Users','Example','file'].join('\\')],['AUTHENTICATED_URL','rtsp'+':/'+ '/example:synthetic@example.invalid/x'],['LITERAL_SECRET','password'+" = 'SYNTHETIC_ONLY'"]])if(!scan(text,'fixture').some(a=>a.rule===name))throw Error('SELF_TEST_FAILED');
 console.log(JSON.stringify({result:'SELF_TEST_OK',rules:rules.length}));process.exit(0);
}
const entries=[],alerts=[],used=new Set();
const exceptionFile=path.join(root,'docs/AUDIT-EXCEPTIONS.json');
const reviewed=fs.existsSync(exceptionFile)?JSON.parse(fs.readFileSync(exceptionFile,'utf8')).exceptions:[];
for(const file of files(root)){const rel=path.relative(root,file).split(path.sep).join('/');if(forbidden.test(rel))alerts.push({file:rel,rule:'FORBIDDEN_FILE'});const b=fs.readFileSync(file);if(b.includes(0))alerts.push({file:rel,rule:'UNEXPECTED_BINARY'});else{
 const lines=b.toString('utf8').split(/\r?\n/);for(const alert of scan(b.toString('utf8'),rel)){
  const sha=crypto.createHash('sha256').update(lines[alert.line-1]).digest('hex');
  const i=reviewed.findIndex(e=>e.file===rel&&e.line===alert.line&&e.rule===alert.rule&&e.lineSHA256===sha&&e.reason);
  if(i<0)alerts.push(alert);else used.add(i);
 }
}entries.push({file:rel,bytes:b.length,sha256:crypto.createHash('sha256').update(b).digest('hex').toUpperCase()});}
for(let i=0;i<reviewed.length;i++)if(!used.has(i))alerts.push({file:reviewed[i].file,rule:'STALE_AUDIT_EXCEPTION'});
console.log(JSON.stringify({result:alerts.length?'FAILED':'CLEAN_TREE_OK',files:entries.length,reviewedExamples:used.size,alerts,scope:'Selected source tree; excludes generated output. Heuristic plus manual review, not proof for arbitrary unknown secrets.'},null,2));
if(alerts.length)process.exitCode=1;
