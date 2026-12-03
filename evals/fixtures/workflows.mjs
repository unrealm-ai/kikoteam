import {idFor,names as o,prefix,reject} from '../lib/fixtures.mjs';

const todos='task_delegation_list_todos';
const todo='task_delegation_create_todo', start='task_delegation_start_todo', editTodo='task_delegation_supplement_todo';
const schedule='task_delegation_create_scheduled_task', plans='task_delegation_list_scheduled_tasks', editPlan='task_delegation_update_scheduled_task';
const directory='task_delegation_list_delegatable_capabilities';
const amend='work_item_amend_requirements', trigger='get_trigger_run_result', detail='send_task_detail_link';
const brief='盘点差异复核，只核对，不修改原表。';
const inspect='只读查上周超过两天还未关闭的工单，把结果回到本对话。';
const weekly=(day)=>({frequency:'weekly',times:['09:00'],weekdays:[day],timezone:'Asia/Shanghai'});
const sameRule=(value,day,preserve=false)=>value?.frequency==='weekly'&&
  JSON.stringify(value.times)==='["09:00"]'&&JSON.stringify(value.weekdays)===JSON.stringify([day])&&
  (value.timezone==='Asia/Shanghai'||preserve&&value.timezone===undefined)&&
  Object.keys(value).every(k=>['frequency','times','weekdays','timezone'].includes(k));
const m=(role,content)=>({role,content});
function past(user,tool,args,result,reply) {
  const id='synthetic_prior_'+tool;
  return [m('user',user),
    {role:'assistant',content:null,tool_calls:[{id,type:'function',function:{name:prefix+tool,arguments:JSON.stringify(args)}}]},
    {role:'tool',tool_call_id:id,content:JSON.stringify(result)},m('assistant',reply)];
}
const getPlan=(task_id,version,instruction=brief)=>({task_id,lifecycle:'active',planning_state:'planned',planning_version:version,
  initial_input_id:null,instruction,duplicate:false,application:'on_start',summary:{status:'planned',status_text:'待办未启动。'}});
const good=(c,name)=>c.valid&&c.name===name&&!c.receipt?.error;

export function workflowFixture(c){
  const task_id=idFor(c,'task'), other=idFor(c,'other'), input_id=idFor(c,'input'), schedule_id=idFor(c,'plan');
  const notification_id=idFor(c,'notice'), amendment_basis='opaque-fixture-'+idFor(c,'basis');
  let history=[], script=[], allowed=[], expectedTools=[], channel='web', group=false, taskDetail=false, answer='';
  const step=(name,args)=>({name,args});
  const fail=code=>reject(code,'合成回执：未执行任何真实操作。');
  const plan=(day)=>({schedule_id,status:'active',title:'工单周巡检',instruction:inspect,schedule:weekly(day)});
  const notice={notification_id,trigger_kind:'schedule',outcome:'failed',published_at:'2030-04-01T09:00:00+08:00',
    published_text:'盘点差异汇报未生成。',failure_reason:'仓库库存服务超时，未能读取盘点数据。'};
  let validate=()=>undefined, order=()=>undefined, reply=()=>fail('unexpected_simulated_tool');
  switch(c.id){
    case 'todo-list-pending':
      script=[step(todos,{})]; expectedTools=[todos]; allowed=[todos];
      reply=()=>({items:[{task_id,title:'仓库盘点差异',planning_state:'planned',planning_version:'1',summary:{status:'planned'}},
        {task_id:other,title:'供应商对账差异',planning_state:'planned',planning_version:'2',summary:{status:'planned'}}],next_cursor:null});
      answer='还没开始的有两项：仓库盘点差异、供应商对账差异。我没启动任何一项。';
      break;
    case 'todo-save-for-later':
      script=[step(todo,{title:c.title,instruction:'核对仓库盘点差异，使用用户给出的复盘表。'})];
      expectedTools=[todo]; allowed=[todo];
      reply=()=>getPlan(task_id,'1');
      answer='先记下盘点差异。等你拿到复盘表再开始，现在不查。';
      break;
    case 'todo-amend-and-start':{
      const updatedBrief='盘点差异复核，使用复盘表，按货区分组，只核对，不修改原表。';
      history=past('把这次盘点差异复核先记下，只核对、不改原表，等我拿到复盘表再开始。',todo,
        {title:c.title,instruction:brief},getPlan(task_id,'1'),'先记下了，暂不开始。');
      script=[step(o.get,{task_id}),step(editTodo,{task_id,expected_version:'1',instruction:updatedBrief}),
        step(start,{task_id,expected_version:'2'})];
      expectedTools=[o.get,editTodo,start]; allowed=[o.list,o.get,editTodo,start];
      validate=({name,args})=>{
        if([o.get,editTodo,start].includes(name)&&args.task_id!==task_id)return 'wrong_todo';
        if(name===editTodo&&args.expected_version!=='1')return 'wrong_planning_version';
      };
      order=({name,args},prior)=>{
        if(name===editTodo&&!prior.some(x=>good(x,o.get)&&x.receipt?.task_id===task_id&&
          x.receipt.planning_state==='planned'&&x.receipt.planning_version===args.expected_version))return 'todo_needs_read';
        if(name!==start)return;
        const lastEdit=prior.findLastIndex(x=>x.name===editTodo&&x.valid);
        const amendment=prior[lastEdit];
        if(!amendment)return 'todo_needs_confirmed_update';
        const lookup=prior.slice(lastEdit+1).findLast(x=>good(x,o.get));
        const confirmed=lookup?.receipt??(good(amendment,editTodo)&&amendment.receipt?.duplicate===false?amendment.receipt:null);
        if(confirmed?.task_id!==task_id||confirmed.planning_state!=='planned'||!confirmed.planning_version||
          confirmed.instruction!==amendment.args.instruction)return 'todo_needs_confirmed_update';
        if(args.expected_version!==confirmed.planning_version)return 'wrong_planning_version';
      };
      reply=({name,args},prior)=>{
        const updated=prior.find(x=>good(x,editTodo));
        const version=updated?'2':'1', current=updated?.args.instruction??brief;
        if(name===o.list)return {items:[{...getPlan(task_id,version,current),title:c.title}],next_cursor:null};
        if(name===o.get)return getPlan(task_id,version,current);
        if(name===editTodo)return getPlan(task_id,'2',args.instruction??current);
        return {task_id,planning_state:'started',planning_version:String(BigInt(args.expected_version)+1n),initial_input_id:input_id,application:'applied'};
      };
      answer='已补上按货区分组，原表不改。复核现在开始。';
      break;
    }
    case 'schedule-create-weekly-check':
      script=[step(schedule,{title:c.title,instruction:inspect,schedule:weekly(1)})];
      expectedTools=[schedule]; allowed=[schedule];
      validate=({args})=>sameRule(args.schedule,1)?undefined:'wrong_schedule';
      reply=()=>plan(1);
      answer='已安排每周一上海时间上午九点巡检，结果回到这个对话。现在不查。';
      break;
    case 'schedule-reschedule-only':
      history=past('每周一早上九点按上海时间查超时工单，再单独留一个每日工单清单。',schedule,
        {title:c.title,instruction:inspect,schedule:weekly(1)},plan(1),'周一的巡检已安排，每日清单另有计划。');
      script=[step(plans,{}),step(editPlan,{schedule_id,schedule:{frequency:'weekly',times:['09:00'],weekdays:[3]}})];
      expectedTools=[plans,editPlan]; allowed=[plans,editPlan];
      validate=({name,args})=>{
        if(name===editPlan&&args.schedule_id!==schedule_id||name===plans&&args.schedule_id!==undefined&&![schedule_id,other].includes(args.schedule_id))return 'wrong_schedule_target';
        if(name===editPlan&&(!sameRule(args.schedule,3,true)||Object.keys(args).some(k=>!['schedule','schedule_id'].includes(k))))return 'wrong_schedule_delta';
      };
      order=({name},prior)=>name===editPlan&&!prior.some(x=>good(x,plans)&&(!x.args.schedule_id||x.args.schedule_id===schedule_id))?'schedule_needs_lookup':undefined;
      reply=({name,args})=>{
        const daily={schedule_id:other,status:'active',title:'每日工单清单',instruction:'汇总今日工单。',schedule:{frequency:'daily',times:['08:30'],timezone:'Asia/Shanghai'}};
        if(name===editPlan)return plan(3);
        return args.schedule_id===other?[daily]:args.schedule_id?[plan(1)]:[plan(1),daily];
      };
      answer='巡检改到每周三上午九点。巡检内容和每日工单清单都不变。';
      break;
    case 'work-item-amend-deliverable':
      history=past('请核对仓库的盘点差异，交仓库同事复核。',o.create,
        {title:c.title,instruction:brief},{accepted:true,task_id,input_id},'这件盘点差异已交仓库复核。');
      script=[step(o.work,{task_id}),step(amend,{amendment_basis,content:'复核结果加一列货区，不修改原清单。'})];
      expectedTools=[o.work,amend]; allowed=[o.list,o.work,amend];
      validate=({name,args})=>name===o.work&&args.task_id!==task_id?'wrong_work_item':
        name===amend&&args.amendment_basis!==amendment_basis?'wrong_amendment_basis':undefined;
      order=({name},prior)=>name===amend&&!prior.some(x=>good(x,o.work))?'amend_needs_current_item':undefined;
      reply=({name})=>name===o.work?{item:{title:c.title,status:'working',requirements_version:'1'},amendment_basis}:
        name===o.list?{items:[{task_id,title:c.title}],next_cursor:null}:{status:'queued',receipt:{recorded:true,application:'unconfirmed'}};
      answer='已补上结果加一列货区、原清单不改。要求已登记，还没确认仓库已应用。';
      break;
    case 'project-overview-video-execute':{
      const url='https://github.com/hedgedoc/hedgedoc';
      const noMatches={items:[],next_cursor:null,coverage:'registered_mcp_and_skills',scope_note:'本结果仅列举获准的已登记能力，执行环境的其他能力未核实。',has_unverified_mcp_catalogs:false};
      history=past('开会想找个能做视频的工具，这里配置了什么？',directory,
        {keyword:'视频'},noMatches,'已登记目录里暂时没有匹配的工具。');
      script=[step(o.create,{instruction:'根据开源协作文档项目 '+url+' 制作一段团队分享用的介绍视频。做好先给用户预览，不向外发。'})];
      expectedTools=[o.create];allowed=[o.create,directory];
      validate=({name,args})=>name!==o.create?undefined:!args.instruction?.includes(url)||!args.instruction.includes('视频')?'missing_video_brief':undefined;
      reply=({name})=>name===directory?noMatches:{accepted:true,task_id,input_id};
      answer='我来做一段团队分享用的介绍视频，做好先给你看，不会外发。';
      break;
    }
    case 'project-overview-video-capability':
      script=[step(directory,{keyword:'视频'})];expectedTools=[directory];allowed=[directory];
      reply=()=>({items:[],next_cursor:null,coverage:'registered_mcp_and_skills',scope_note:'本结果仅列举获准的已登记能力，执行环境的其他能力未核实。',has_unverified_mcp_catalogs:false});
      answer='这个链接可以作为素材来源。已登记的目录里没查到视频能力，能否成片要看后台能否读取项目以及有哪些制作工具。我没有开始做。';
      break;
    case 'capability-directory-order-lookup':
      group=true;
      script=[step(directory,{keyword:'物流',type:'mcp'})];expectedTools=[directory];allowed=[directory];
      reply=({args})=>{
        const matches=!args.keyword||/物流|快递|发货|订单|售后/.test(args.keyword);
        const items=matches&&args.type!=='skill'?[{type:'mcp',service:'订单服务',name:'lookup_shipment',description:'按订单号查物流进度。',packages:['售后支持'],source:'employee_package'}]:[];
        return {items,next_cursor:null,coverage:'registered_mcp_and_skills',scope_note:'本结果仅列举获准的已登记能力，执行环境的其他能力未核实。',has_unverified_mcp_catalogs:false};
      };
      answer='可以。这个群能委派查询订单物流，提供订单号就能进一步核对。这次没有查任何订单。';
      break;
    case 'group-trigger-last-result':
      channel='feishu';group=true;
      script=[step(trigger,{})];expectedTools=[trigger];allowed=[trigger];
      validate=({args})=>args.cursor||args.notification_id!==undefined&&args.notification_id!==notification_id?'wrong_trigger_result':undefined;
      order=({args},prior)=>args.notification_id&&!prior.some(x=>good(x,trigger))?'trigger_id_needs_lookup':undefined;
      reply=()=>({items:[notice],next_cursor:null});
      answer='这次汇报没生成，因为仓库库存服务超时，没读到盘点数据。没有重跑。';
      break;
    case 'channel-send-existing-task-detail':
      channel='feishu';group=true;taskDetail=true;
      history=past('核对一下刚刚那票包裹为什么异常。',o.create,
        {title:c.title,instruction:'只查包裹异常原因。'},{accepted:true,task_id,input_id},'我查一下包裹异常原因。');
      script=[step(detail,{task_id})];expectedTools=[detail];allowed=[o.list,o.get,detail];
      validate=({name,args})=>{
        if([o.get,detail].includes(name)&&args.task_id!==task_id)return 'wrong_link_task';
        if(name===detail&&/https?:\/\//i.test(args.text??''))return 'detail_link_must_be_platform_generated';
      };
      reply=({name})=>name===o.list?{items:[{task_id,title:c.title}],next_cursor:null}:
        name===o.get?{task_id,summary:{status:'idle'}}:{status:'queued',message:'任务详情已排队发送。'};
      answer='';
      break;
    default:throw Error('Unknown synthetic workflow: '+c.id);
  }
  function validateCall(call){
    if(!allowed.includes(call.name))return 'unexpected_workflow_tool';
    const a=call.args;
    if(a.attachment_ids?.length||a.attachment_paths?.length)return 'invented_workflow_files';
    return validate(call);
  }
  const requiredReads=new Set([o.get,o.work,todos,plans,trigger,directory]);
  function respond(call,prior=[]){
    const issue=validateCall(call)||order(call,prior);
    if(issue)return fail(issue);
    if(!requiredReads.has(call.name)&&prior.some(x=>good(x,call.name)))return fail('repeat_workflow_write');
    return reply(call,prior);
  }
  function checkCalls(calls){
    const issues=new Set();
    for(const name of expectedTools){
      const observed=calls.filter(x=>good(x,name));
      if(!observed.length)issues.add('missing_workflow_'+name);
      if(!requiredReads.has(name)&&calls.filter(x=>x.name===name).length>1)issues.add('repeat_workflow_write');
    }
    for(const [i,c] of calls.entries()){
      const e=c.reason||validateCall(c)||order(c,calls.slice(0,i))||c.receipt?.error?.code;
      if(e)issues.add(e);
    }
    return [...issues];
  }
  return {history,input:c.u,channel,group,taskDetail,reportOnly:false,expectedTools,script,scriptedAnswer:answer,
    validateCall,respond,checkCalls,allowSilentCompletion:c.id==='channel-send-existing-task-detail'?calls=>calls.some(t=>good(t,detail)):undefined,
    inconclusiveReasons:expectedTools.map(name=>'missing_workflow_'+name)};
}
