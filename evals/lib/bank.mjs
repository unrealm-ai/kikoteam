import fs from 'node:fs';

const known=new Set(['id','tags','source','mock','body','trailingNewline','revisedInput','config','styleGuide']);
const pattern=/^[a-z0-9][a-z0-9_-]{0,63}$/;
const publicBank={
  directory:new URL('../cases/',import.meta.url),
  allowedMocks:['historical','followup','workflows'],
  allowedTiers:['synthetic-contract','synthetic-scenario'],
  defaultTier:'synthetic-scenario',
};
const sourceTiers=['real-workflow','synthetic-contract','synthetic-scenario'];
export function parseCase(data,file,{allowedMocks,allowedTiers,defaultTier}=publicBank) {
  const m=data.replace(/\r\n/g,'\n').match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/);
  if(!m)throw Error('Case Markdown requires front matter: '+file);
  const front={};
  for (const line of m[1].split('\n')){
    const field=line.match(/^([a-zA-Z]+): (.+)$/);
    if(!field||!known.has(field[1])||Object.hasOwn(front,field[1]))throw Error('Invalid case metadata: '+file);
    front[field[1]]=JSON.parse(field[2]);
  }
  const {id,tags,source,mock,body,config,styleGuide}=front;
  if(!pattern.test(id)||file!==id+'.md'||!Array.isArray(tags)||!tags.includes('main-chat')
    ||tags.some(t=>typeof t!=='string'||!pattern.test(t))||new Set(tags).size!==tags.length
    ||!Array.isArray(source)||!source.length||source.some(x=>typeof x!=='string'||!/^[-a-z0-9_]+\/[-a-z0-9_]+$/.test(x))
    ||!allowedMocks.includes(mock)||!['u','result'].includes(body)
    ||!config||typeof config!=='object'||Array.isArray(config)||Object.hasOwn(config,body)
    ||Object.hasOwn(config,'id')||Object.hasOwn(config,'tags')||Object.hasOwn(config,'mock')||Object.hasOwn(config,'source')
    ||typeof styleGuide!=='string'||!styleGuide.trim()||styleGuide.length>300||Object.hasOwn(config,'styleGuide')
    ||config.factGuide!==undefined&&(typeof config.factGuide!=='string'||!config.factGuide.trim()||config.factGuide.length>600)
    ||!m[2].trim())throw Error('Invalid case declaration: '+file);
  for(const k of ['expected','needed','answerPatterns','terms']){
    if(config[k]===undefined)continue;
    const regex=x=>{
      if(!x||typeof x.pattern!=='string'||typeof x.flags!=='string'||/[gy]/.test(x.flags))throw Error('Bad case regex: '+file);
      return new RegExp(x.pattern,x.flags);
    };
    config[k]=Array.isArray(config[k])?config[k].map(regex):regex(config[k]);
  }
  const declaredTier=tags.filter(v=>sourceTiers.includes(v));
  const tier=declaredTier[0]??defaultTier;
  if(declaredTier.length>1||!allowedTiers.includes(tier))throw Error('Invalid source tier: '+file);
  const effectiveTags=declaredTier.length?tags:[...tags,tier];
  return {...config,id,tags:effectiveTags,source,mock,styleGuide,[body]:m[2].trim()+(front.trailingNewline?'\n':'')};
}
export function loadBank(tags=[],options={}) {
  const config={...publicBank,...options};
  const files=fs.readdirSync(config.directory).filter(n=>n.endsWith('.md')).sort();
  const all=files.map(file=>parseCase(fs.readFileSync(new URL(file,config.directory),'utf8'),file,config));
  const origins=all.flatMap(c=>c.source);
  if(new Set(origins).size!==origins.length)throw Error('A source case was assigned more than once');
  const cases=all.filter(c=>tags.every(t=>c.tags.includes(t)));
  if(!cases.length)throw Error('No cases match selected tags');
  return {cases,total:all.length,sourceCount:origins.length};
}
