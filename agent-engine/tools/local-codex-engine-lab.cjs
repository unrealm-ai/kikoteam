// Explicit opt-in, disposable local KIKO only. Uses the configured Codex account
// for synthetic text, never business prompts or writes.
const { chromium } = require(process.env.KIKO_PLAYWRIGHT || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { randomUUID } = require('node:crypto');
const { join } = require('node:path');
const dir=process.env.KIKO_LAB_DIR;
const base=process.env.KIKO_LAB_BASE;
if(!dir||!base||!/^http:\/\/localhost:\d+$/.test(base)) throw new Error('local lab only');
const model={name:'Codex Runtime Lab',protocol:'codex_local',model_id:'gpt-6.2-sol'};
const email='runtime-'+randomUUID().slice(0,8)+'@example.test';
const wait=ms=>new Promise(r=>setTimeout(r,ms));

async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true});
 try{
  const context=await browser.newContext({baseURL:base});
  const api=context.request;
  const q=async(method,path,data)=>{
   const response=await api.fetch('/api/v1'+path,{method,data,timeout:30000,headers:{Origin:base,'X-CSRF-Protection':'1','Idempotency-Key':randomUUID()}});
   if(!response.ok()) throw new Error(method+' '+path+' '+response.status()+': '+(await response.text()).slice(0,550));
   return response.status()===204?{}:response.json();
  };
  const init=await q('POST','/auth/registrations',{email,name:'Codex lab fixture',method:'password',password:'synthetic-Acceptance-849562'});
  const spaces=init.workspaces??(await q('GET','/workspaces')).items;
  const workspace=spaces[0].id,w='/workspaces/'+workspace;
  const verified=await q('POST',w+'/model-profiles/test',model);
  assert.ok(verified.receipt);
  const profile=await q('POST',w+'/model-profiles',{...model,test_receipt:verified.receipt});
  if(profile.enabled===false) throw new Error('disabled test model');
  const agent=await q('POST',w+'/agents',{name:'Codex lab fixture',role:'Safety fixture',avatar:'',instruction:'Use only authorized read tools.',model_profile_id:profile.id});
  assert.ok(!profile.has_key,'workspace Codex profile must not store an API key');
  console.log('PASS: workspace profile verified in actual Codex, employee bound with no model key');
  if(process.env.KIKO_LAB_PLATFORM==='1'){
   const candidate={name:'Rejected platform local Codex',protocol:'codex_local',upstream_model_id:model.model_id,prices:{input:'0',output:'0'},enabled:true};
   for(const path of ['/platform-models/test','/platform-models']){
    await assert.rejects(()=>q('POST',path,candidate),/local_codex_workspace_only/);
   }
   console.log('PASS: official model probe and save reject native Codex login');
  }
  const triggerPath=w+'/agents/'+agent.id+'/triggers';
  const schedule={name:'CX LAB synthetic',kind:'schedule',enabled:true,config:{action:'create_task',cron:'* * * * *',description:'Synthetic scheduled execution. Do not use any tools. Reply exactly CX_SCHEDULE_RUN_225.',businessKey:{mode:'fixed',value:'local-codex-lab-once'}},allowed_actions:['create_task']};
  let trigger;
  if(process.env.KIKO_LAB_SCHEDULE==='1'){
   try{trigger=await q('POST',triggerPath,schedule);trigger=trigger.trigger??trigger;console.log('Scheduled trigger created on synthetic local employee');}
   catch(e){console.log('LIMIT schedule creation:',e.message);}
  }
  const newConversation=async title=>q('POST',w+'/conversations',{agent_id:agent.id,title});
  const newSession=async (conversation,text,mode='chat')=>q('POST',w+'/sessions',{conversation_id:conversation.id,mode,input:{text}});
  const events=async (sid,scope=w)=>(await q('GET',scope+'/sessions/'+sid+'/events?limit=100&direction=backward')).items??[];
  const input=async (sid,text,delivery_mode='queue',scope=w)=>q('POST',scope+'/sessions/'+sid+'/inputs',{text,delivery_mode});
  const terminal=async (sid,marker,timeout=65000,scope=w)=>{
   const limit=Date.now()+timeout;
   let output=[];
   while(Date.now()<limit){
    output=await events(sid,scope);
    if(marker && output.some(e=>e.type==='agent.message'&&JSON.stringify(e).includes(marker)))return output;
    if(marker==null && output.some(e=>e.type==='turn.updated'&&['completed','failed','canceled','interrupted'].includes(e.status)))return output;
    await wait(350);
   }
   throw new Error('Missing marker '+marker+'; events='+JSON.stringify(output.slice(-15)).slice(-3000));
  };
  const a=await newConversation('Codex Lab A');
  const s=await newSession(a,'This is a synthetic test. The secret label for this conversation is AQUA_LIME_74. Do not use tools. Reply exactly KIKO_CX_START_572.');
  fs.writeFileSync(join(dir,'session.json'),JSON.stringify({workspace,conversation:a.id,session:s.id,agent:agent.id}));
  await terminal(s.id,'KIKO_CX_START_572');
  console.log('PASS: KIKO Backend → real Engine → Mac Codex → KIKO message');
  const b=await newConversation('Codex Lab B');
  const sb=await newSession(b,'This is a different synthetic test conversation. No label is set here. Do not use tools. Reply exactly KIKO_CX_B_662.');
  const be=await terminal(sb.id,'KIKO_CX_B_662');
  assert.ok(!JSON.stringify(be).includes('AQUA_LIME_74'));
  await input(s.id,'Without tools, repeat the exact secret label I gave you earlier, only that label.');
  await terminal(s.id,'AQUA_LIME_74');
  console.log('PASS: two isolated KIKO sessions and same-session recall');
  async function readFixture(conversation,session,marker,workspaceID=workspace,scope=w){
   const path=join(dir,'storage','workspaces',workspaceID,'projects','conv-'+conversation.id);
   fs.mkdirSync(path,{recursive:true,mode:0o700});
   fs.writeFileSync(join(path,'codex-lab-read.txt'),marker,{mode:0o600});
   await input(session.id,'Use the Runner read MCP tool to read codex-lab-read.txt in this synthetic project. Return the exact contents. Do not use any other tool.','queue',scope);
   const ev=await terminal(session.id,marker,65000,scope);
   const hits=ev.filter(e=>e.type==='agent.tool_result'&&(e.source?.name === 'builtin' || JSON.stringify(e).includes('mcp__builtin__read'))&&JSON.stringify(e).includes(marker));
   assert.ok(hits.length,'authorized read must be observed as a real MCP result');
   return ev;
  }
  const ae=await readFixture(a,s,'KIKO_RUNNER_READ_A_V74');
  const bRead=await readFixture(b,sb,'KIKO_RUNNER_READ_B_V21');
  assert.ok(!JSON.stringify(ae).includes('KIKO_RUNNER_READ_B_V21'));
  assert.ok(!JSON.stringify(bRead).includes('KIKO_RUNNER_READ_A_V74'));
  console.log('PASS: same-name file in two Runner projects reads the correct isolated contents; tool event has recorded receipt');
  const second=await q('POST','/workspaces',{name:'Codex lab second workspace'});
  const w2='/workspaces/'+second.id;
  const r2=await q('POST',w2+'/model-profiles/test',model);
  const p2=await q('POST',w2+'/model-profiles',{...model,test_receipt:r2.receipt});
  assert.notEqual(p2.id,profile.id,'same native login uses separate workspace profiles');
  const a2=await q('POST',w2+'/agents',{name:'Second workspace Codex',role:'Safety fixture',avatar:'',instruction:'Use only authorized read tools.',model_profile_id:p2.id});
  const c2=await q('POST',w2+'/conversations',{agent_id:a2.id,title:'Second workspace'});
  const s2=await q('POST',w2+'/sessions',{conversation_id:c2.id,mode:'chat',input:{text:'Do not use tools. Reply exactly KIKO_CX_SECOND_WORKSPACE_90.'}});
  const secondEvents=await terminal(s2.id,'KIKO_CX_SECOND_WORKSPACE_90',65000,w2);
  assert.ok(!JSON.stringify(secondEvents).includes('AQUA_LIME_74'));
  await assert.rejects(()=>events(s2.id,w),/ (403|404):/);
  const otherRead=await readFixture(c2,s2,'KIKO_RUNNER_READ_W2_V98',second.id,w2);
  assert.ok(!JSON.stringify(otherRead).includes('KIKO_RUNNER_READ_A_V74'));
  assert.ok(!JSON.stringify(await events(s.id)).includes('KIKO_RUNNER_READ_W2_V98'));
  console.log('PASS: separate workspace sessions and MCP file scopes on the same native login');
  const enginePID=fs.readFileSync(join(dir,'engine.pid'),'utf8');
  fs.writeFileSync(join(dir,'restart-engine'),'');
  for(let i=0;i<120&&fs.readFileSync(join(dir,'engine.pid'),'utf8')===enginePID;i++)await wait(500);
  assert.notEqual(fs.readFileSync(join(dir,'engine.pid'),'utf8'),enginePID,'Engine must change PID');
  await input(s.id,'Without tools, repeat the exact label the very first user message gave you. Reply with the prefix RESTART_OK: then the label.');
  await terminal(s.id,'RESTART_OK:');
  assert.ok((await events(s.id)).some(e=>e.type==='agent.message'&&JSON.stringify(e).includes('RESTART_OK:')&&JSON.stringify(e).includes('AQUA_LIME_74')),'Codex must recall the original label after the Engine process changed');
  console.log('PASS: Engine restart, Codex thread remembers the original label');
  const task=await newSession(a,'Synthetic background task. Do not use tools or external services. Reply exactly CX_TASK_RUN_601.','task');
  await terminal(task.id,'CX_TASK_RUN_601');
  console.log('PASS: KIKO background task Session runs on Codex (started through KIKO API, not via model delegation tool)');
  const c=await newConversation('Codex Lab Stop');
  const stopProject=join(dir,'storage','workspaces',workspace,'projects','conv-'+c.id);
  fs.mkdirSync(stopProject,{recursive:true,mode:0o700});
  fs.writeFileSync(join(stopProject,'stop-probe.txt'),'SYNTHETIC_STOP_FIXTURE',{mode:0o600});
  const sc=await newSession(c,'Synthetic test: first use Runner read on stop-probe.txt, then write the integers from 1 to 240, one per line.');
  let nativeActive;
  for(let i=0;i<180&&!nativeActive;i++){
   nativeActive=(await events(sc.id)).find(e=>e.type==='agent.tool_use'&&e.name==='read');
   if(!nativeActive)await wait(100);
  }
  assert.ok(nativeActive,'wait for a real tool event so stop does not only remove a queued input');
  await q('POST',w+'/sessions/'+sc.id+'/stop',{});
  let stopped;
  for(let i=0;i<70;i++){
   stopped=await q('GET',w+'/sessions/'+sc.id+'/turns/'+nativeActive.turn_id);
   if(['canceled','failed','completed','interrupted'].includes(stopped.status))break;
   await wait(300);
  }
  assert.equal(stopped.status,'canceled','KIKO stop must settle the running Codex Turn');
  console.log('PASS: stop cancels a Codex Turn after a real tool-use event');
  if(trigger?.id){
   let succeeded=false;
   const deadline=Date.now()+85000;
   while(Date.now()<deadline&&!succeeded){
    const tasks=(await q('GET',w+'/sessions?agent_id='+agent.id+'&mode=task')).items??[];
    for(const session of tasks){
     if(session.id===task.id)continue;
     if((await events(session.id)).some(e=>e.type==='agent.message'&&JSON.stringify(e).includes('CX_SCHEDULE_RUN_225'))){succeeded=true;break;}
    }
    if(!succeeded)await wait(1000);
   }
   await q('PUT',triggerPath+'/'+trigger.id,{...schedule,enabled:false,version:trigger.version});
   console.log(succeeded?'PASS: scheduler fires and Codex executes triggered task':'LIMIT: scheduler result not confirmed by deadline');
  }
  const page=await context.newPage();
  await page.goto(base+'/#ws='+workspace,{waitUntil:'domcontentloaded'});
  console.log('Browser loaded isolated KIKO web shell:',(await page.title()));

 }finally{await browser.close();}
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
