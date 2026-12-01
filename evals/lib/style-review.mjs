const mean = scores => scores.length ? Math.round(scores.reduce((a,b)=>a+b,0)/scores.length*100)/100 : null;

export function summarizeStyle({profiles, review, mapping, scores}) {
  if (!Array.isArray(scores) || !Array.isArray(review) || !Array.isArray(profiles) || !profiles.length) {
    throw Error('Expected live review artifacts and a score array');
  }
  const byToken=new Map(), byProfile=new Map(profiles.map(id=>[id,new Map()]));
  for (const row of review) {
    const target=Object.hasOwn(mapping,row.token) ? mapping[row.token] : null;
    if (byToken.has(row.token) || !target || target.caseId!==row.caseId || !byProfile.has(target.profile)) {
      throw Error('Review and version key do not match');
    }
    const cases=byProfile.get(target.profile);
    if (cases.has(row.caseId)) throw Error('Duplicate case for a version');
    const entry={hasAnswer:typeof row.answer==='string'&&row.answer.trim().length>0,score:null};
    cases.set(row.caseId,entry);
    byToken.set(row.token,entry);
  }
  const supplied=new Set();
  for (const score of scores) {
    const {token,style,reason}=score??{};
    const entry=byToken.get(token);
    if (!entry || supplied.has(token)) throw Error('Unknown or duplicate score token');
    if (style!==null && (!Number.isInteger(style)||style<1||style>5||!entry.hasAnswer)) {
      throw Error('Naturalness score must be 1–5 and have a final reply');
    }
    if (style===null && entry.hasAnswer) throw Error('Omit unreviewed replies; null means no final reply');
    if (reason!==undefined && (typeof reason!=='string'||reason.length>500)) throw Error('Invalid review reason');
    entry.score=style;
    supplied.add(token);
  }
  const groups=Object.fromEntries([...byProfile].map(([id,cases])=>{
    const entries=[...cases.values()], scored=entries.filter(e=>e.score!==null);
    return [id,{total:entries.length,scored:scored.length,missingReply:entries.filter(e=>!e.hasAnswer).length,
      unreviewed:entries.filter(e=>e.hasAnswer&&e.score===null).length,
      mean:mean(scored.map(e=>e.score)),atLeast4:scored.filter(e=>e.score>=4).length}];
  }));
  const [baseline,...others]=profiles;
  const primary=byProfile.get(baseline);
  const comparisons=others.map(profile=>{
    const deltas=[];
    for(const [caseId,entry] of byProfile.get(profile)) {
      const base=primary.get(caseId)?.score;
      if (entry.score!==null && base!=null) deltas.push(entry.score-base);
    }
    return {baseline,profile,paired:deltas.length,meanDelta:mean(deltas),
      higher:deltas.filter(d=>d>0).length,same:deltas.filter(d=>d===0).length,lower:deltas.filter(d=>d<0).length};
  });
  return {status:Object.values(groups).some(g=>g.unreviewed)?'partial_review':'reviewed',
    scale:'1–5',groups,comparisons};
}
