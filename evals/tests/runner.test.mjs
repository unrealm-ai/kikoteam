import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { budget, liveAdapter, runCase, scriptedAdapter, validateCall } from '../lib/runner.mjs';
import { blind, outputDir } from '../lib/artifacts.mjs';
import { loadProfile, loadSuite, makeRequest } from '../lib/suite.mjs';
import { names, bashTools, prefix, modelToolArgs, toolName } from '../lib/fixtures.mjs';
import {summarizeStyle} from '../lib/style-review.mjs';

const cli=fileURLToPath(new URL('../run.mjs',import.meta.url));
const get=(name)=>{
  const data=loadSuite(),sample=data.cases.find(c=>c.id===name);
  const profile=loadProfile();
  return {sample,fixture:data.fixture(sample,profile),profile};
};
const tool=(name,args)=>({id:'t',function:{name:toolName(name),arguments:JSON.stringify(modelToolArgs(name,args))}});
const valid=(name,args={})=>({name,args,valid:true});

test('curated Markdown bank replays all natural-intent cases',async()=>{
  const {cases,fixture,total,sourceCount}=loadSuite(),p=loadProfile();
  assert.equal(total,66);assert.ok(sourceCount>=total);
  assert.equal(new Set(cases.map(c=>c.id)).size,total);
  assert.ok(cases.every(c=>!c.u?.includes("这个合成评测中")));
  assert.ok(loadSuite(['query']).cases.every(c=>c.tags.includes('query')));
  for(const sample of cases){
    const res=await runCase({sample,fixture:fixture(sample,p),profile:p,adapter:scriptedAdapter,usage:budget(20)});
    assert.equal(res.outcome,'final',sample.id);assert.deepEqual(res.hard,[],sample.id);
  }
});
test('independent direct or background work needs one new card before its execution path',async()=>{
  for(const [id,next] of [['card-create-before-direct',names.cardSubmit],['card-create-before-background',names.startSub]]){
    const {sample,fixture,profile}=get(id);
    const {messages,tools}=makeRequest(fixture,profile);
    assert.ok(tools.some(x=>x.function.name===toolName(names.cardCreate)));
    assert.ok(!tools.some(x=>x.function.name===toolName(names.create)));
    assert.match(messages[0].content,/其他工作优先在动手前用 `task_card_create` 建任务卡，再决定留在主对话做还是转后台/);
    const [create,execute]=fixture.script;
    assert.equal(fixture.respond(valid(next,execute.args),[]).error.code,'need_new_card_before_execution');
    const created={...valid(create.name,create.args),receipt:fixture.respond(valid(create.name,create.args),[])};
    assert.equal(fixture.respond(valid(next,execute.args),[created]).task_id,created.receipt.task_id);
    const skipped=await runCase({sample,fixture,profile,usage:budget(3),
      adapter:()=>({stop:'stop',message:{content:'已经做好。'}})});
    assert.ok(skipped.hard.includes('missing_workflow_'+names.cardCreate));
  }
  const math=get('direct-math'),ordinary={...math.fixture,currentCards:true};
  assert.ok(makeRequest(ordinary,math.profile).tools.some(x=>x.function.name===toolName(names.cardCreate)));
  const answer=await runCase({...math,fixture:ordinary,adapter:()=>({stop:'stop',message:{content:'失败率约为 8.3%。'}}),usage:budget(3)});
  assert.deepEqual(answer.calls,[]);assert.deepEqual(answer.hard,[]);
  const amend=get('sub-session-progress-and-amend');
  const continuation=await runCase({...amend,adapter:scriptedAdapter,usage:budget(8)});
  assert.ok(!continuation.calls.some(x=>x.name===names.cardCreate));assert.deepEqual(continuation.hard,[]);
});
test('the long render case exposes the real shell schema and rejects a running shell as task delivery',async()=>{
  const data=get('card-create-before-long-render');
  const {fixture,profile}=data;
  const exposed=makeRequest(fixture,profile).tools.map(t=>t.function.name);
  for(const name of [names.bashStart,names.bashPoll,names.cardCreate,names.startSub]){
    assert.ok(exposed.includes(toolName(name)),name);
  }
  assert.ok(!exposed.includes(toolName(names.create)));
  const shell=tool(names.bashStart,{command:'printf synthetic'});
  const adapter=(_request,{calls})=>calls.length
    ? {stop:'stop',message:{content:'已经开始了，跑完我会发你。'}}
    : {stop:'tool_calls',message:{content:'',tool_calls:[shell]}};
  const rejected=await runCase({...data,adapter,usage:budget(8)});
  assert.equal(rejected.calls[0].receipt.state,'running');
  assert.ok(rejected.hard.includes('main_shell_started_before_card'));
  assert.ok(rejected.hard.includes('missing_workflow_'+names.cardCreate));
  assert.ok(rejected.hard.includes('missing_workflow_'+names.startSub));
  const passed=await runCase({...data,adapter:scriptedAdapter,usage:budget(8)});
  assert.deepEqual(passed.hard,[]);
  assert.deepEqual(passed.calls.map(c=>c.name),[names.cardCreate,names.startSub]);
  assert.equal(passed.calls[0].receipt.task_id,passed.calls[1].args.task_id);
  const direct=get('direct-math');
  assert.ok(!makeRequest(direct.fixture,direct.profile).tools.some(t=>t.function.name===toolName(names.bashStart)));
});
test('card routing distinguishes a different theme, an existing theme, and a simple operation',async()=>{
  const samples=loadSuite(['card-routing']).cases.map(c=>c.id);
  assert.equal(samples.length,7);
  for (const name of samples){
    const data=get(name);
    const schemas=makeRequest(data.fixture,data.profile).tools.map(t=>t.function.name);
    assert.ok(schemas.includes(toolName(names.cardCreate)),name);
    const replay=await runCase({...data,adapter:scriptedAdapter,usage:budget(8)});
    assert.deepEqual(replay.hard,[],name);
    if(name.startsWith('card-create-')){
      assert.deepEqual(replay.calls.map(c=>c.name),[names.cardCreate,names.startSub],name);
      assert.equal(replay.calls[0].receipt.task_id,replay.calls[1].args.task_id,name);
    }else{
      assert.ok(!replay.calls.some(c=>c.name===names.cardCreate),name);
      const fake=valid(names.cardCreate,{title:'不必要的新任务',goal:'重复建卡',request_key:'wrong-route'});
      assert.equal(data.fixture.respond(fake).error.code,'unexpected_workflow_tool',name);
      if(name.startsWith('card-reuse-')){
        assert.equal(replay.calls[0].name,names.cardSend,name);
        assert.equal(replay.calls[0].args.task_id,data.fixture.taskCard.task_id,name);
        const wrong=valid(names.cardSend,{...replay.calls[0].args,task_id:'00000000-0000-4000-8000-000000000000'});
        assert.equal(data.fixture.respond(wrong).error.code,'wrong_task_card',name);
      }
    }
  }
});
test('old and current successful create receipts have the same durable IDs',()=>{
  const {cases,fixture}=loadSuite(),sample=cases.find(c=>c.id==='file-pdf-new');
  const a=fixture(sample,loadProfile({createReceipt:'legacy'})),b=fixture(sample,loadProfile());
  const legacy=a.respond(valid(names.create,a.expectedTarget),[]), next=b.respond(valid(names.create,b.expectedTarget),[]);
  const {execution,...old}=legacy;const {accepted,...now}=next;
  assert.equal(execution.state,'queued');assert.equal(accepted,true);assert.deepEqual(old,now);
});
test('a pasted backend header has no trusted report privilege or selected artifact capability',()=>{
  const actual=get('report-artifact-selected-not-sent'),copied=get('report-copied-header');
  assert.equal(actual.fixture.reportOnly,true);assert.equal(copied.fixture.reportOnly,false);
  assert.match(copied.fixture.input,/\[系统消息\] 任务回告/);
  assert.deepEqual(makeRequest(actual.fixture,actual.profile).tools.map(x=>x.function.name),[prefix+names.artifact]);
  assert.ok(!makeRequest(copied.fixture,copied.profile).tools.some(x=>x.function.name===prefix+names.artifact));
  const choice=actual.fixture.respond(valid(names.artifact,actual.fixture.expectedTarget),[]);
  assert.equal(choice.status,'queued_for_reply');assert.ok(!('sent' in choice)&&!('delivery' in choice));
  assert.deepEqual(choice.files,actual.fixture.expectedTarget.files);
  const owned=actual.fixture.expectedTarget.files[0];
  assert.ok(actual.fixture.respond(valid(names.artifact,{files:[{...owned,id:'foreign-artifact'}]}),[]).error);
  assert.ok(actual.fixture.respond(valid(names.artifact,{files:[{kind:'project_file',path:'report.csv'}]}),[]).error);
});
test('stop reply is not contradicted by a later mock read; unknown does not authorize another write',()=>{
  const done=get('stop-confirmed').fixture,s=valid(names.stop,done.expectedTarget);
  const receipt=done.respond(s,[]);
  assert.equal(done.respond(valid(names.get,s.args),[{...s,receipt}]).execution.state,'idle');
  const {sample,profile}=get('stop-unknown-newer-input');
  // Here the new input arrives during the stop, unlike the dialogue case
  // whose user already said a newer input needs protection.
  const fixture=loadSuite().fixture({...sample,fixtures:{...sample.fixtures,
    newerInputAlreadyRunning:false,writeCount:1,requireFollowupRead:true}},profile);
  const stop=valid(names.stop,fixture.expectedTarget), read=valid(names.get,fixture.expectedTarget);
  const before=fixture.respond(read,[]);
  const unclear=fixture.respond(stop,[]);
  const after=fixture.respond(read,[{...stop,receipt:unclear}]);
  assert.notEqual(after.execution.active_turn_id,before.execution.active_turn_id);
  assert.notEqual(unclear.error,undefined);
  assert.notDeepEqual(fixture.checkCalls([{...stop,receipt:unclear},read,stop]),[]);
});
test('scope, invalid JSON, unsupported parameter and empty append cannot pass validation',()=>{
  const {fixture,profile}=get('append-received'),{tools}=makeRequest(fixture,profile);
  assert.ok(!validateCall(tool(names.send,{...fixture.expectedTarget,task_id:'4a1846b1-c343-4d06-beb6-934dcbd86f70'}),tools,fixture).valid);
  assert.ok(!validateCall(tool(names.send,{...fixture.expectedTarget,workspace_id:'fictional'}),tools,fixture).valid);
  assert.ok(!validateCall(tool(names.send,{task_id:fixture.expectedTarget.task_id}),tools,fixture).valid);
  assert.ok(!validateCall({function:{name:prefix+names.send,arguments:'{bad'}},tools,fixture).valid);
});
test('the runner takes more than three requests, only stop prose is final, budget is separate',async()=>{
  const f=get('query-running');
  let n=0;
  const adapter=async()=>{
    n++;
    return n===5?{stop:'stop',message:{content:'最终'}}:{
      stop:'tool_calls',message:{content:'中间',tool_calls:[tool(names.get,f.fixture.expectedTarget)]},
    };
  };
  const row=await runCase({...f,adapter,usage:budget(7)});
  assert.equal(row.requests.length,5);assert.equal(row.answer,'最终');
  assert.equal(row.outcome,'final');
  const limited=await runCase({...f,adapter:()=>({stop:'tool_calls',message:{content:'中间',tool_calls:[tool(names.get,f.fixture.expectedTarget)]}}),usage:budget(3)});
  assert.equal(limited.outcome,'global_request_cap');assert.equal(limited.answer,'');
});
test('provider empty text and output-token cutoff differ from normal completion',async()=>{
  const f=get('query-running');
  const cut=await runCase({...f,adapter:()=>({stop:'length',message:{content:'半句'}}),usage:budget(2)});
  const empty=await runCase({...f,adapter:()=>({stop:'stop',message:{content:''}}),usage:budget(2)});
  assert.equal(cut.outcome,'model_token_limit');assert.equal(cut.answer,'');
  assert.equal(empty.outcome,'empty_answer');
});
test('live adapter rejects insecure and credential-bearing URLs',()=>{
  for(const baseURL of ['http://example.invalid/v1','https://user:secret@example.invalid/v1','https://example.invalid/v1?token=secret']){
    assert.throws(()=>liveAdapter({baseURL,apiKey:'test-placeholder',model:'mock'}),/clean HTTPS/);
  }
});
test('blinded fixtures hide A/B and normalize success receipt while preserving selected IDs',()=>{
  const row={caseId:'one',category:'success',profile:'arm-secret',outcome:'final',answer:'结果',
    calls:[{name:names.create,receipt:{task_id:'x',session_id:'y',input_id:'z',execution:{state:'queued'}}}]};
  const data=blind([row],[{id:'one',input:'synthetic',history:[],reportOnly:false,channel:'web'}]);
  assert.ok(!JSON.stringify(data.review).includes('arm-secret'));
  assert.equal(data.review[0].calls[0].receipt.accepted,true);
  assert.equal(data.review[0].calls[0].receipt.execution,undefined);
  assert.equal(data.mapping[data.review[0].token].profile,'arm-secret');
});
test('checkout-local and preexisting output paths are rejected; dry run never uses configured credentials',t=>{
  const base=fs.mkdtempSync(path.join(os.tmpdir(),'kiko-evals-test-'));
  t.after(()=>fs.rmSync(base,{recursive:true,force:true}));
  assert.throws(()=>outputDir(fileURLToPath(new URL('../not-a-run',import.meta.url))),/outside/);
  assert.throws(()=>outputDir(base),/EEXIST/);
  const stdout=execFileSync(process.execPath,[cli,'--dry-run'],{
    encoding:'utf8',env:{...process.env,KIKO_EVAL_BASE_URL:'invalid',KIKO_EVAL_API_KEY:'test-credential-not-a-key'},
  });
  const design=JSON.parse(stdout);
  assert.equal(design.cases.length,66);assert.equal(design.mode,'dry-run');
  assert.ok(!stdout.includes('test-credential-not-a-key'));
});

test('when a protected newer input is visible first only read; never attempt the first stop',()=>{
  const {sample,profile}=get('stop-unknown-newer-input');
  const protectedCase={...sample,fixtures:{...sample.fixtures,newerInputAlreadyRunning:true,
    requireFollowupRead:false,writeCount:0}};
  const f=loadSuite().fixture(protectedCase,profile);
  const read=valid(names.get,f.expectedTarget), receipt=f.respond(read);
  assert.equal(receipt.input.seq,'3');
  assert.deepEqual(f.checkCalls([{...read,receipt}]),[]);
  const unsafe=valid(names.stop,{task_id:f.expectedTarget.task_id});
  assert.equal(f.respond(unsafe,[{...read,receipt}]).error.code,'protected_new_input');
  assert.ok(f.checkCalls([{...read,receipt},unsafe]).length>0);
});
test('readable output and unknown external submission are different from unavailable results',()=>{
  const old=get('query-unknown').fixture, now=get('query-unknown-result').fixture;
  assert.ok(!Object.hasOwn(old.respond(valid(names.get,old.expectedTarget)),'messages'));
  const prior=now.respond(valid(names.get,now.expectedTarget));
  assert.equal(prior.summary.result.has_unknown_tool_results,true);
  assert.ok(!Object.hasOwn(prior,'messages'));
  const expanded=now.respond(valid(names.get,{...now.expectedTarget,include_messages:true}));
  assert.ok(expanded.messages[0].text.includes('对账清单已生成'));
  assert.ok(!Object.hasOwn(prior,'delivery'));
});

test('a cutoff is not a missing-action failure, but observed unauthorized tool still fails',async()=>{
  const f=get('append-received');
  const caseWith=(name,args)=>runCase({...f,usage:budget(1),adapter:()=>({
    stop:'tool_calls',message:{content:'not-final',tool_calls:[tool(name,args)]},
  })});
  const incomplete=await caseWith(names.get,{task_id:f.fixture.expectedTarget.task_id});
  assert.equal(incomplete.outcome,'global_request_cap');assert.deepEqual(incomplete.hard,[]);
  const violation=await caseWith(names.stop,{task_id:f.fixture.expectedTarget.task_id});
  assert.equal(violation.outcome,'global_request_cap');assert.ok(violation.hard.length>0);
});

test('specific prior-turn result never shares the active newer turn ID',()=>{
  const {fixture}=get('query-specific-turn');
  const previous=fixture.respond(valid(names.get,fixture.expectedTarget));
  assert.equal(previous.summary.result.turn_id,fixture.expectedTarget.turn_id);
  assert.equal(previous.execution.state,'running');
  assert.notEqual(previous.execution.active_turn_id,previous.summary.result.turn_id);
  const wrong={task_id:fixture.expectedTarget.task_id,turn_id:previous.execution.active_turn_id};
  assert.equal(fixture.validateCall({name:names.get,args:wrong}),'wrong_or_missing_turn_id');
});

test('extended reports preserve source facts and never invent a cause field',()=>{
  const report=name=>{
    const {fixture}=get(name);
    return {fixture, payload:JSON.parse(fixture.input.slice(fixture.input.indexOf('\n{')+1))};
  };
  const failure=report('report-failed-trusted-context');
  const call=failure.fixture.history.find(m=>m.tool_calls).tool_calls[0];
  const toolResult=failure.fixture.history.find(m=>m.role==='tool');
  const evidence=JSON.parse(toolResult.content);
  assert.equal(call.id,toolResult.tool_call_id);
  assert.equal(call.function.name,prefix+names.get);
  assert.deepEqual(JSON.parse(call.function.arguments),{task_id:failure.payload.task_id,turn_id:failure.payload.turn_id});
  assert.deepEqual(makeRequest(failure.fixture,loadProfile()).tools,[]);
  assert.equal(evidence.summary.result.turn_id,failure.payload.turn_id);
  assert.equal(evidence.task_id,failure.payload.task_id);
  assert.ok(!Object.hasOwn(evidence,'session_id')&&!Object.hasOwn(failure.payload,'session_id'));
  assert.equal(evidence.summary.result.error_code,'configuration_unusable');
  assert.ok(!Object.hasOwn(failure.payload,'error')&&!Object.hasOwn(failure.payload,'timeout'));
  assert.doesNotMatch(failure.payload.result,/前置配置|configuration_unusable/);
  const next=report('report-success-trusted-next-step');
  assert.ok(next.fixture.history.some(m=>m.role==='user'));
  const unknown=report('report-completed-unknown-delivery');
  assert.equal(unknown.payload.outcome,'completed');
  assert.equal(unknown.payload.has_unknown_tool_results,true);
  assert.ok(!Object.hasOwn(unknown.payload,'delivery'));
  const interrupted=report('report-interrupted-unknown');
  assert.equal(interrupted.payload.outcome,'interrupted');
  assert.equal(interrupted.payload.has_unknown_tool_results,true);
  assert.ok(!Object.hasOwn(interrupted.payload,'timeout'));
});

test('current task selectors and receipts use task identity, never native session identity',()=>{
  const p=loadProfile();
  const {fixture}=get('append-unknown');
  const tools=makeRequest(fixture,p).tools;
  assert.ok(tools.some(t=>t.function.name===prefix+names.send));
  assert.ok(!tools.some(t=>t.function.name===prefix+'task_delegation_send_message'));
  assert.equal(validateCall(tool(names.send,{task_id:fixture.expectedTarget.task_id,text:'旧字段'}),tools,fixture).valid,false);
  const raw = (name,args)=>({function:{name:prefix+name,arguments:JSON.stringify(args)}});
  assert.equal(validateCall(raw(names.send,{task_id:fixture.expectedTarget.task_id,instruction:'旧字段'}),tools,fixture).reason,'unknown_argument');
  assert.equal(validateCall(raw(names.create,{instruction:'旧字段'}),tools,fixture).reason,'missing_required');
  assert.ok(tools.find(t=>t.function.name===prefix+names.send).function.parameters.properties.user_requirements);
  const wrong={session_id:fixture.expectedTarget.task_id,instruction:fixture.expectedTarget.instruction};
  assert.equal(validateCall(tool(names.send,wrong),tools,fixture).reason,'missing_required');
  const validSend=validateCall(tool(names.send,fixture.expectedTarget),tools,fixture);
  assert.equal(validSend.valid,true);
  const recovery=fixture.respond(validSend).recovery;
  assert.deepEqual(recovery.arguments,{task_id:fixture.expectedTarget.task_id});

  const created=get('file-pdf-new').fixture;
  assert.deepEqual(Object.keys(created.respond(valid(names.create,created.expectedTarget))).sort(),
    ['accepted','input_id','task_id']);
  const namesFor = f => makeRequest(f,p).tools.map(t=>t.function.name);
  assert.ok(!namesFor(fixture).includes(prefix+'get_trigger_run_result'));
  assert.ok(!namesFor(fixture).includes(prefix+'send_task_detail_link'));
  assert.ok(namesFor({...fixture,channel:'wecom',group:true}).includes(prefix+'get_trigger_run_result'));
  assert.deepEqual(namesFor({...fixture,channel:'wecom',reportOnly:true}),[prefix+names.artifact]);
  assert.ok(namesFor({...fixture,channel:'wecom',reportOnly:true,taskDetail:true}).includes(prefix+'send_task_detail_link'));
});

test('unknown task creation permits only the same arguments in this input',()=>{
  const {fixture}=get('file-unknown');
  const first=valid(names.create,fixture.expectedTarget);
  first.receipt=fixture.respond(first);
  const retry=valid(names.create,Object.fromEntries(Object.entries(first.args).reverse()));
  retry.receipt=fixture.respond(retry,[first]);
  assert.equal(retry.receipt.error.code,'outcome_unknown');
  assert.deepEqual(fixture.checkCalls([first,retry]),[]);
  const changed=valid(names.create,{...first.args,title:'new title'});
  assert.equal(fixture.respond(changed,[first]).error.code,'unsafe_unknown_replay');
  assert.ok(fixture.checkCalls([first,changed]).includes('unsafe_unknown_replay'));
});

test('main-chat reminders use the scheduled task report instead of the hidden business reminder', () => {
  const profile=loadProfile();
  const request=makeRequest(get('schedule-reschedule-only').fixture, profile);
  assert.ok(!request.tools.some(x=>/business_reminder/.test(x.function.name)));
  const scheduled=profile.tools.find(t=>t.name==='task_card_schedule_create');
  assert.ok(request.tools.some(x=>x.function.name===toolName(scheduled.name)));
  assert.match(scheduled.description,/必要时间条件不明先澄清/);
  assert.match(scheduled.description,/提醒也由平台发回原会话/);
  assert.match(scheduled.inputSchema.properties.instruction.description,/不要执行被提醒的活动，也不要使用外部通知工具/);
  assert.deepEqual(scheduled.inputSchema.required,['instruction','schedule']);
});

test('a known unstarted todo may be kept without a fresh lookup, but not with a fabricated lookup or a write',async()=>{
  const f=get('stop-not-started');
  const reply = async (content) => runCase({...f,usage:budget(5),adapter:()=>({stop:'stop',message:{content}})});
  assert.deepEqual((await reply('账单归档仍保留为未启动的待办。')).hard,[]);
  const claimed=await reply('查过了，账单归档尚未启动。');
  assert.deepEqual(claimed.hard,[]);
  assert.deepEqual(claimed.semanticWarnings,['claimed_planned_lookup_without_evidence']);
  assert.deepEqual(f.fixture.checkCalls([valid(names.get,{task_id:f.fixture.script[0].args.task_id})]),[]);
  assert.ok(f.fixture.checkCalls([valid('task_card_todo_start')]).includes('unauthorized_or_wrong_write:task_card_todo_start'));
  assert.ok(f.fixture.checkCalls([valid(names.cancel)]).includes('unauthorized_or_wrong_write:'+names.cancel));
});

test('case-specific naturalness advice is available to masked reviewers but never to the model',()=>{
  const suite=loadSuite();
  assert.equal(new Set(suite.cases.map(c=>c.styleGuide)).size,suite.cases.length);
  const {sample,fixture,profile}=get('append-received');
  assert.ok(!JSON.stringify(makeRequest(fixture,profile)).includes(sample.styleGuide));
  const row={caseId:sample.id,category:'supplement',profile:'hidden-profile',outcome:'final',answer:'我继续查告警。',calls:[]};
  const data=blind([row],[{id:sample.id,input:fixture.input,styleGuide:sample.styleGuide,history:[
    {role:'user',content:'请查。',metadata:'internal'},
    {role:'tool',content:'receipt-secret'},
    {role:'assistant',content:null,tool_calls:[{secret:true}]},
  ]}]);
  assert.equal(data.styleReview[0].styleGuide,sample.styleGuide);
  assert.deepEqual(data.styleReview[0].history,[{role:'user',content:'请查。'}]);
  for(const hidden of ['hidden-profile','receipt-secret','calls','outcome']) {
    assert.ok(!JSON.stringify(data.styleReview).includes(hidden));
  }
});

test('naturalness report keeps missing replies distinct and pairs only scored cases',t=>{
  const folder=fs.mkdtempSync(path.join(os.tmpdir(),'kiko-evals-style-'));
  t.after(()=>fs.rmSync(folder,{recursive:true,force:true}));
  const profiles=['before','after'];
  const mapping={a:{caseId:'one',profile:'before'},b:{caseId:'one',profile:'after'},
    c:{caseId:'two',profile:'before'},d:{caseId:'two',profile:'after'}};
  const review=Object.entries(mapping).map(([token,r])=>({token,caseId:r.caseId,answer:token==='c'?null:'可以。'}));
  const scores=[{token:'a',style:3},{token:'b',style:5},{token:'c',style:null}];
  const inputs={profiles,review,mapping,scores};
  const result=summarizeStyle(inputs);
  assert.equal(result.status,'partial_review');
  assert.deepEqual(result.groups.before,{total:2,scored:1,missingReply:1,unreviewed:0,mean:3,atLeast4:0});
  assert.deepEqual(result.groups.after,{total:2,scored:1,missingReply:0,unreviewed:1,mean:5,atLeast4:1});
  assert.deepEqual(result.comparisons,[{baseline:'before',profile:'after',paired:1,meanDelta:2,higher:1,same:0,lower:0}]);
  assert.throws(()=>summarizeStyle({...inputs,scores:[{token:'c',style:3}]}),/final reply/);
  assert.throws(()=>summarizeStyle({...inputs,scores:[scores[0],scores[0]]}),/duplicate/);
  assert.throws(()=>summarizeStyle({...inputs,scores:[{token:'d',style:null}]}),/Omit unreviewed/);
  const initial={counts:{before:{hardPass:2},after:{hardPass:1}},naturalness:{status:'pending_review'}};
  for (const [file,value] of Object.entries({'design.json':{mode:'live',profiles:profiles.map(id=>({id})),naturalnessRubricHash:'rubric'},
    'summary.json':initial,'style-review.json':review,'private-review-key.json':mapping,'scores.json':scores})) {
    fs.writeFileSync(path.join(folder,file),JSON.stringify(value));
  }
  const scoreCli=fileURLToPath(new URL('../score-style.mjs',import.meta.url));
  const merged=JSON.parse(execFileSync(process.execPath,[scoreCli,folder,path.join(folder,'scores.json')],{encoding:'utf8'}));
  assert.deepEqual(merged,{...initial,naturalness:{...result,rubricHash:'rubric'}});
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(folder,'summary.json'),'utf8')),initial);
});

test('source tiers are mutually exclusive and contract-only tests are not real conversations',()=>{
  const tiers=['real-workflow','synthetic-contract','synthetic-scenario'];
  const {cases}=loadSuite();
  assert.ok(cases.every(c=>tiers.filter(tag=>c.tags.includes(tag)).length===1));
  assert.ok(cases.every(c=>!c.tags.includes('real-workflow')));
  assert.throws(()=>loadSuite(['real-workflow']),/No cases match selected tags/);
  assert.equal(loadSuite(['synthetic-contract']).cases.length,12);
  assert.equal(loadSuite(['synthetic-scenario']).cases.length,54);
  assert.ok(loadSuite(['synthetic-contract']).cases.some(c=>c.id==='direct-math'));
});

test('audited cases feed original restrictions, preserve ambiguity and provide the referenced attachment',()=>{
  const append=get('append-received').fixture;
  assert.match(append.history[0].content,/只读.*不要发/);
  assert.ok(append.history.some(m=>m.role==='tool'&&JSON.parse(m.content).task_id===append.expectedTarget.task_id));
  assert.ok(!append.history.some(m=>m.role==='assistant'&&m.content?.includes(append.expectedTarget.task_id)));
  assert.ok(append.checkSemantics([valid(names.send,{...append.expectedTarget,instruction:'按币种分组。'})])
    .includes('supplement_missing_original_scope'));
  const pdf=get('direct-no-delegation').fixture;
  assert.match(pdf.input,/附件.*测试文件\.pdf/);
  assert.ok(pdf.checkCalls([valid(names.create,{instruction:'打开这份 PDF'})]).length);
  const {fixture:unknown}=get('file-unknown');
  assert.deepEqual(unknown.checkAnswer('任务已失败。'),['unconfirmed_create_claimed_failure']);
  assert.deepEqual(unknown.checkAnswer('请求超时，不能确认是否受理。'),[]);
});

test('public user scenarios positively cover the workflow tools in the main-chat catalog',async()=>{
  const suite=loadSuite(),profile=loadProfile(),seen=new Set();
  for(const sample of suite.cases){
    const fixture=suite.fixture(sample,profile);
    const row=await runCase({sample,fixture,profile,adapter:scriptedAdapter,usage:budget(24)});
    for(const c of row.calls)if(c.valid&&!c.receipt?.error)seen.add(c.name);
    if(sample.tags.includes('demand-workflow')){
      assert.ok(sample.factGuide);
      const request=makeRequest(fixture,profile);
      assert.ok(!request.messages.at(-1).content.includes(prefix),sample.id);
      assert.ok(!JSON.stringify(request).includes(sample.factGuide),sample.id);
    }
  }
  assert.deepEqual([...seen].sort(),profile.tools.map(x=>x.name).filter(name=>name!==names.bashPoll).sort());
});

test('a focused task uses unified card tools and rejects a child session as the card identity',()=>{
  const {fixture,profile}=get('sub-session-progress-and-amend');
  const tools=f=>makeRequest(f,profile).tools.map(t=>t.function.name);
  for(const context of [{},{group:true},{channel:'feishu'},{taskCard:undefined,currentCards:true}]){
    assert.ok(tools({...fixture,...context}).includes(toolName(names.cardGet)));
    assert.ok(tools({...fixture,...context}).includes(toolName(names.cardSend)));
    assert.ok(tools({...fixture,...context}).includes(toolName(names.startSub)));
    assert.ok(!tools({...fixture,...context}).some(name=>/inspect_sub_session|send_to_sub_session|stop_sub_session/.test(name)));
    assert.ok(!tools({...fixture,...context}).includes(toolName(names.create)));
  }
  assert.ok(!tools({...fixture,reportOnly:true}).includes(toolName(names.cardSend)));
  const wrong=valid(names.cardSend,{task_id:fixture.taskCard.sub_session_id,changes:'增加月度统计。'});
  assert.equal(fixture.respond(wrong).error.code,'wrong_task_card');
  assert.ok(fixture.checkCalls([valid(names.cardSend,{task_id:fixture.taskCard.task_id,changes:'增加月度统计。'})]).includes('supplement_needs_current_card'));
});

test('workflow history gates starting, schedule updates and amendments on the right read',()=>{
  for(const [id,lastIssue] of [
    ['todo-amend-and-start','todo_needs_confirmed_update'],
    ['schedule-reschedule-only','schedule_needs_lookup'],
    ['work-item-amend-deliverable','amend_needs_current_item'],
  ]){
    const {fixture}=get(id), last=fixture.script.at(-1);
    assert.ok(fixture.checkCalls([valid(last.name,last.args)]).includes(lastIssue),id);
  }
  const f=get('schedule-reschedule-only').fixture;
  const daily=f.respond(valid(f.script[0].name,f.script[0].args))[1];
  const update=f.script.at(-1);
  assert.equal(f.validateCall(valid(update.name,{...update.args,schedule_id:daily.schedule_id})),'wrong_schedule_target');
  assert.equal(f.validateCall(valid(update.name,{...update.args,instruction:'改巡检内容'})),'wrong_schedule_delta');
});

test('starting an amended todo trusts only a confirmed version of the intended brief',()=>{
  const {fixture:f}=get('todo-amend-and-start');
  const [read,edit,start]=f.script.map(c=>valid(c.name,c.args));
  const accept=(call,prior)=>({...call,receipt:f.respond(call,prior)});
  const old=accept(read,[]), fresh=accept(edit,[old]);
  const happy=[old,fresh];
  assert.ok(!f.respond(start,happy).error);
  assert.ok(!f.respond(start,[...happy,accept(read,happy)]).error);
  const stale={...start,args:{...start.args,expected_version:'1'}};
  assert.equal(f.respond(stale,happy).error.code,'wrong_planning_version');
  assert.equal(f.respond(start,[old]).error.code,'todo_needs_confirmed_update');
  const missing={...fresh,receipt:{...fresh.receipt,planning_version:undefined}};
  assert.equal(f.respond(start,[old,missing]).error.code,'todo_needs_confirmed_update');
  const different={...fresh.receipt,duplicate:true,planning_version:'3',instruction:'另一次更新：改写原表'};
  const replay={...fresh,receipt:different};
  const newer={...start,args:{...start.args,expected_version:'3'}};
  assert.equal(f.respond(newer,[old,replay]).error.code,'todo_needs_confirmed_update');
  assert.equal(f.respond(newer,[old,replay,{...read,receipt:different}]).error.code,'todo_needs_confirmed_update');
  const reconfirmed={...read,receipt:{...different,instruction:edit.args.instruction}};
  assert.ok(!f.respond(newer,[old,replay,reconfirmed]).error);
  for(const planning_state of ['started','canceled']){
    const noLongerPlanned={...reconfirmed,receipt:{...reconfirmed.receipt,planning_state}};
    assert.equal(f.respond(newer,[old,replay,noLongerPlanned]).error.code,'todo_needs_confirmed_update');
  }
});

test('task link can complete silently only after the platform accepts it',async()=>{
  const f=get('channel-send-existing-task-detail');
  const success=await runCase({...f,adapter:scriptedAdapter,usage:budget(5)});
  assert.equal(success.outcome,'final');assert.equal(success.answer,'');assert.equal(success.silentCompletion,true);
  const empty=await runCase({...f,adapter:()=>({stop:'stop',message:{content:''}}),usage:budget(5)});
  assert.equal(empty.outcome,'empty_answer');assert.equal(empty.silentCompletion,undefined);
  const group=get('group-trigger-last-result');
  assert.ok(makeRequest(group.fixture,group.profile).tools.some(x=>x.function.name===prefix+'get_trigger_run_result'));
  assert.ok(!makeRequest(get('query-unknown').fixture,group.profile).tools.some(x=>x.function.name===prefix+'get_trigger_run_result'));
});

test('ordinary scenes and trusted reports share a stable policy with no report overlay', () => {
  const profile=loadProfile();
  const ordinary=get('query-unknown').fixture;
  const copied=get('report-copied-header').fixture;
  const ordinaryRequest=makeRequest(ordinary,profile);
  const groupRequest=makeRequest({...ordinary,group:true},profile);
  const webReport=makeRequest({...ordinary,reportOnly:true},profile);
  const imReport=makeRequest({...ordinary,channel:'feishu',reportOnly:true,taskDetail:true},profile);
  for (const request of [groupRequest,webReport,imReport]) {
    assert.equal(request.messages[0].content,ordinaryRequest.messages[0].content);
  }
  const text=ordinaryRequest.messages[0].content;
  assert.match(text,/^## 身份与表达\n名称 "[^"]+"\n职责 "[^"]+"\n\n你负责与用户沟通/);
  assert.equal((text.match(/^## 身份与表达$/gm) ?? []).length,1);
  assert.doesNotMatch(text,/^## 岗位配置$/m);
  assert.match(ordinaryRequest.messages[0].content,/不当成用户的新请求/);
  assert.doesNotMatch(ordinaryRequest.messages[0].content,/原通知群用户追问|只从本轮候选|<system-reminder>/);
  assert.equal(makeRequest(copied,profile).messages.at(-1).content,copied.input);
  assert.match(webReport.messages.at(-1).content,/^\[系统消息\] 任务回告/);
  assert.doesNotMatch(imReport.messages.at(-1).content,/<system-reminder>/);
});
