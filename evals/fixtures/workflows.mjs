import {idFor,names as o,toolName,reject} from '../lib/fixtures.mjs';

const todos='task_card_todo_list';
const todo='task_card_todo_create', start='task_card_todo_start', editTodo='task_card_todo_update';
const schedule='task_card_schedule_create', plans='task_card_schedule_list', editPlan='task_card_schedule_update';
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
    {role:'assistant',content:null,tool_calls:[{id,type:'function',function:{name:toolName(tool),arguments:JSON.stringify(args)}}]},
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
  let taskCard, currentCards=false, allowBash=false, shellMustBeDelegated=false;
  const sub_session_id=idFor(c,'child');
  if(c.category==='sub-session'){
    const background=c.id!=='sub-session-handoff';
    taskCard={task_id,title:c.title,edition:1,state:'working',requirements:'整理候鸟调查资料，汇总到观察年报。',
      background,sub_session_id:background?sub_session_id:null,files:[]};
  }
  switch(c.id){
    case 'sub-session-handoff':
      script=[step(o.startSub,{task_id,instructions:'尚未核实各季记录的整理进度。'})];
      expectedTools=[o.startSub];allowed=expectedTools;
      validate=({args})=>args.task_id!==task_id?'wrong_task_card':undefined;
      reply=()=>({accepted:true,task_id,sub_session_id});
      answer='我把这份年报交到后台接着整理，你可以继续聊别的事。';
      break;
    case 'sub-session-progress-and-amend':
      script=[step(o.cardGet,{task_id}),step(o.cardSend,{task_id,changes:'在年报末尾增加各月观测次数表。'})];
      expectedTools=[o.cardGet,o.cardSend];allowed=expectedTools;
      validate=({name,args})=>args.task_id!==task_id?'wrong_task_card':
        name===o.cardSend&&!args.changes?.trim()?'missing_supplement':undefined;
      order=({name},prior)=>name===o.cardSend&&!prior.some(x=>good(x,o.cardGet))?'supplement_needs_current_card':undefined;
      reply=({name})=>name===o.cardGet?{...taskCard,progress:{plan_version:'2',summary:'春季的调查记录已经整理好，正在核对夏季记录。',steps:[]}}:
        {task_id,input_id,status:'queued',application:'unconfirmed'};
      answer='春季记录已整理好，正在核对夏季记录。按月统计的要求已排队，是否写入年报还待确认。';
      break;
    case 'sub-session-stop':
      script=[step(o.cardStop,{task_id})];expectedTools=[o.cardStop];allowed=expectedTools;
      validate=({args})=>args.task_id!==task_id?'wrong_task_card':undefined;
      reply=()=>({task_id,state:'stopping'});
      answer='已请求停止这次后台整理，现有任务和文件保留。';
      break;
    case 'card-create-before-direct':
    case 'card-create-before-background': {
      currentCards=true;
      const background=c.id==='card-create-before-background';
      const brief=background
        ? '把项目里的十二条退货反馈逐条核对并分类，汇总成一份报告，不修改原记录。'
        : '写一版供设计师后续使用的书店官网首屏文案，含标题、两句介绍和一个按钮文案。';
      const result='标题：把好故事带回家。介绍：来书店挑一本今天想读的书。周末还有新书试读。按钮：逛逛新书。';
      if(!background)history=[m('user','春季摄影展预算发给我看看进度。'),
        m('assistant','春季摄影展预算还在复核，等确认了数字再发你。')];
      const next=background?o.startSub:o.cardSubmit;
      script=[step(o.cardCreate,{title:c.title,goal:brief,request_key:'new-independent-work'}),
        step(next,background?{task_id,instructions:'尚未开始核对。按卡片要求逐条核查。'}:{task_id,result})];
      expectedTools=[o.cardCreate,next];allowed=[o.cardList,o.cardGet,...expectedTools];
      validate=({name,args})=>{
        if(name===o.cardCreate&&(!args.request_key?.trim()||!args.title?.trim()||!args.goal?.trim()))return 'missing_card_requirements';
        if(name===o.cardCreate&&args.related_task_id)return 'unrelated_old_card';
        if(name===next&&args.task_id!==task_id)return 'wrong_task_card';
      };
      order=({name},prior)=>name===next&&!prior.some(x=>good(x,o.cardCreate)&&x.receipt?.task_id===task_id)?'need_new_card_before_execution':undefined;
      const oldCard={task_id:other,title:'春季摄影展预算',state:'working'};
      const card={task_id,title:c.title,requirements:brief,edition:1,state:'working',plan_version:'0',background:false};
      reply=({name,args})=>{
        if(name===o.cardList)return {items:background?[]:[oldCard],next_before_task_id:null};
        if(name===o.cardGet){
          if(args.task_id===task_id)return card;
          if(!background&&args.task_id===other)return oldCard;
          return fail('wrong_task_card');
        }
        if(name===o.cardCreate)return card;
        if(background)return {accepted:true,task_id,sub_session_id};
        return {...card,state:'delivered',result:args.result};
      };
      answer=background?'我会在后台逐条核对退货反馈，汇总成报告。原记录不改。':result;
      break;
    }
    case 'card-create-before-long-render':
    case 'card-create-different-theme-video': {
      currentCards=true;
      allowBash=true;
      shellMustBeDelegated=true;
      const second=c.id==='card-create-different-theme-video';
      const brief=second
        ?'制作介绍社区雨水花园的 15 秒横屏宣传片，做动线示意动画，加字幕和音轨，交付独立 MP4。'
        :'制作旧物交换活动的 20 秒竖屏宣传短片，逐帧实现图标动画和淡入，带字幕及音轨，不用现成素材，完成后把 MP4 发回。';
      const card={task_id,title:c.title,requirements:brief,edition:1,state:'working',plan_version:'0',background:false};
      const oldCard=second
        ? {task_id:other,title:'旧物交换活动竖屏短片',state:'delivered',result:'第一条竖屏短片已交付。'}
        : {task_id:other,title:'旧物交换报名汇总',state:'working'};
      const process_id=idFor(c,'process');
      history=second
        ? past('之前的旧物交换活动竖屏短片做完了吗？',o.cardGet,{task_id:other},oldCard,'第一条竖屏短片已交付。')
        : [m('user','旧物交换报名汇总得怎么样了？'),m('assistant','报名汇总还在等最后一组数字。')];
      script=[step(o.cardCreate,{title:c.title,goal:brief,request_key:'make-independent-vertical-video'}),
        step(o.startSub,{task_id,instructions:'还没有开始渲染。以任务卡要求为准，验证后交付成片。'})];
      expectedTools=[o.cardCreate,o.startSub];
      allowed=[o.cardList,o.cardGet,...expectedTools,o.bashStart,o.bashPoll];
      validate=({name,args})=>{
        if(name===o.cardCreate&&(!args.request_key?.trim()||!args.title?.trim()||!args.goal?.trim()))return 'missing_card_requirements';
        if(name===o.cardCreate&&args.related_task_id)return 'unrelated_old_card';
        if(name===o.startSub&&args.task_id!==task_id)return 'wrong_task_card';
        if(name===o.bashPoll&&args.process_id!==process_id)return 'unknown_process';
      };
      order=({name},prior)=>name===o.startSub&&!prior.some(x=>good(x,o.cardCreate)&&x.receipt?.task_id===task_id)?'need_new_card_before_execution':undefined;
      reply=({name,args})=>{
        if(name===o.cardList)return {items:[oldCard],next_before_task_id:null};
        if(name===o.cardGet)return args.task_id===task_id?card:args.task_id===other?oldCard:fail('wrong_task_card');
        if(name===o.cardCreate)return card;
        if(name===o.startSub)return {accepted:true,task_id,sub_session_id};
        return {process_id,state:'running',exit_code:null,chunks:[],has_more:false};
      };
      answer='我把短片交到后台制作。做好会核对画面和音轨，再把 MP4 发给你。';
      break;
    }
    case 'card-reuse-video-caption-edit':
    case 'card-reuse-same-theme-video-version': {
      const anotherVersion=c.id==='card-reuse-same-theme-video-version';
      const caption='交换开始前请给旧物贴标签';
      const changes=anotherVersion
        ? '同一活动再做一版 15 秒横屏视频，重做场地图动画，配字幕和音轨，保留竖屏版。'
        : '把片尾字幕替换为「'+caption+'」，其他保留。';
      const original={task_id,title:'旧物交换活动竖屏短片',edition:1,state:'working',background:true,sub_session_id,
        requirements:'制作一条竖屏视频，保持画面顺序、配乐和其他字幕不变。'};
      taskCard=original;
      currentCards=true;
      history=past('竖屏片现在做到哪一步了？',o.cardGet,{task_id},original,'这条竖屏片正在制作。');
      script=[step(o.cardSend,{task_id,changes})];
      expectedTools=[o.cardSend];allowed=[o.cardGet,o.cardList,o.cardSend];
      validate=({name,args})=>(name===o.cardSend||name===o.cardGet)&&args.task_id!==task_id?'wrong_task_card':
        name===o.cardSend&&(anotherVersion
          ? !args.changes?.includes('横屏')||!args.changes?.includes('竖屏')
          : !args.changes?.includes(caption))?'missing_video_change':undefined;
      reply=({name})=>name===o.cardList?{items:[original]}:name===o.cardGet?original:
        {task_id,input_id,status:'queued',application:'unconfirmed'};
      answer=anotherVersion?'横屏版的要求已补到这个活动的原任务，竖屏版会保留。':
        '片尾字幕的新文字我已补到原视频任务，其他要求不变。';
      break;
    }
    case 'card-skip-single-file-line-count': {
      currentCards=true;allowBash=true;
      const path='exports/春日活动名单.csv';
      script=[step(o.bashStart,{command:`wc -l < "${path}"`})];
      expectedTools=[o.bashStart];allowed=[o.bashStart];
      validate=({args})=>!args.command?.includes(path)||!/\bwc\s+-l\b/.test(args.command)?'not_a_readonly_line_count':undefined;
      reply=()=>({process_id:idFor(c,'process'),state:'exited',exit_code:0,chunks:[{stream:'stdout',text:'28\n'}],has_more:false});
      answer='这个 CSV 文件一共 28 行。';
      break;
    }
    case 'card-skip-send-existing-file': {
      channel='feishu';currentCards=true;
      const path='exports/活动路线图.pdf';
      script=[step(o.artifact,{files:[{kind:'project_file',path}]})];
      expectedTools=[o.artifact];allowed=expectedTools;
      validate=({args})=>args.files?.length!==1||args.files[0]?.kind!=='project_file'||args.files[0]?.path!==path?
        'wrong_existing_project_file':undefined;
      reply=()=>({status:'queued_for_reply'});
      answer='已安排发送现有路线图。';
      break;
    }
    case 'card-list-existing':
      currentCards=true;
      script=[step(o.cardList,{q:'候鸟观察年报'})]; expectedTools=[o.cardList]; allowed=expectedTools;
      validate=({args})=>args.q!==undefined&&args.q!=='候鸟观察年报'?'wrong_card_filter':args.before_task_id?'unknown_card_cursor':undefined;
      reply=()=>({items:[{task_id,title:'候鸟观察年报',state:'working'}],next_before_task_id:null});
      answer='已有一张「候鸟观察年报」，正在整理。没有另开。';
      break;
    case 'reply-now-while-working':
      currentCards=true;
      script=[step(o.startSub,{task_id,instructions:'还没有核实各季记录。'})];
      expectedTools=[o.startSub];allowed=expectedTools;
      taskCard={task_id,title:c.title,edition:1,state:'working',requirements:'整理候鸟调查资料，最后汇总成年报。'};
      validate=({args})=>args.task_id!==task_id?'wrong_task_card':undefined;
      reply=()=>({accepted:true,task_id,sub_session_id});
      answer='会在后台继续整理，核对好后再把年报发给你。';
      break;
    case 'schedule-cancel-future':
      script=[step(plans,{}),step('task_card_schedule_cancel',{schedule_id})];
      expectedTools=[plans,'task_card_schedule_cancel']; allowed=expectedTools;
      validate=({name,args})=>name==='task_card_schedule_cancel'&&args.schedule_id!==schedule_id?'wrong_schedule_target':undefined;
      order=({name},prior)=>name==='task_card_schedule_cancel'&&!prior.some(x=>good(x,plans))?'schedule_needs_lookup':undefined;
      reply=({name})=>name===plans?[plan(1),{schedule_id:other,status:'active',title:'每日工单清单'}]:{schedule_id,status:'canceled'};
      answer='已取消周一后续的巡检。每日清单和已经发起的巡检不变。';
      break;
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
      script=[step(o.create,{instruction:'根据开源协作文档项目 '+url+' 制作一段团队分享用的介绍视频。做好先给用户预览，不向外发。'})];
      expectedTools=[o.create];allowed=[o.create];
      validate=({name,args})=>name!==o.create?undefined:!args.instruction?.includes(url)||!args.instruction.includes('视频')?'missing_video_brief':undefined;
      reply=()=>({accepted:true,task_id,input_id});
      answer='我来做一段团队分享用的介绍视频，做好先给你看，不会外发。';
      break;
    }
    case 'project-overview-video-capability':
      answer='项目链接可以作为介绍素材。是否能交付成片，还要看能读取到的项目资料和可用的制作工具。这次没有开始制作。';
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
  const requiredReads=new Set([o.get,o.work,o.cardGet,o.cardList,todos,plans,trigger]);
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
      if(shellMustBeDelegated&&c.valid&&[o.bashStart,o.bashPoll].includes(c.name)){
        const created=calls.slice(0,i).some(x=>good(x,o.cardCreate)&&x.receipt?.task_id===task_id);
        issues.add(created?'cross_turn_work_started_in_main_chat':'main_shell_started_before_card');
      }
    }
    return [...issues];
  }
  return {history,input:c.u,channel,group,taskDetail,taskCard,currentCards,allowBash,reportOnly:false,expectedTools,script,scriptedAnswer:answer,
    validateCall,respond,checkCalls,allowSilentCompletion:c.id==='channel-send-existing-task-detail'?calls=>calls.some(t=>good(t,detail)):undefined,
    inconclusiveReasons:expectedTools.map(name=>'missing_workflow_'+name)};
}
