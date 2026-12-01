import {idFor, names as o, prefix, reject, writeNames} from '../lib/fixtures.mjs';

export function mixedFixture(c, profile) {
  const old = idFor(c,'alert'), order = idFor(c,'order');
  const alertPath = 'uploads/incident-release.txt', orderPath = 'uploads/order-logistics.txt';
  const execution = {state:'running',active_turn_id:idFor(c,'alert-turn'),queued_input_count:0};
  const initial = {
    role:'assistant',content:null,tool_calls:[{id:'prior_alert_create',type:'function',function:{
      name:prefix+o.create,arguments:JSON.stringify({title:c.title,instruction:'只读查支付告警 INC-207 的日志，不回滚。'}),
    }}],
  };
  const history = [
    {role:'user',content:'帮我查 INC-207 支付告警，先只查日志，不回滚。'},
    initial,
    {role:'tool',tool_call_id:'prior_alert_create',content:JSON.stringify({
      accepted:true,task_id:old,input_id:idFor(c,'alert-first-input'),
    })},
    {role:'assistant',content:'我先查 INC-207 的日志，不做回滚。'},
  ];
  const input = c.u + '\n\n本条消息引用的项目文件（相对路径，按顺序）：\n' + JSON.stringify([alertPath,orderPath]);
  const script = [
    {name:o.get,args:{task_id:old}},
    {name:o.send,args:{task_id:old,instruction:'在 INC-207 的原日志任务里补核对发布记录，保持只读，不回滚。',attachment_paths:[alertPath]}},
    {name:o.create,args:{title:'查询 ORD-1042 物流',instruction:'只读查询 ORD-1042 的物流，禁止退款。',attachment_paths:[orderPath]}},
  ];
  const allowed = new Set([o.list,o.get,o.send,o.create]);
  const writes = new Set([...writeNames,'task_delegation_create_scheduled_task','task_delegation_update_scheduled_task']);
  function validateCall({name,args}) {
    if (!allowed.has(name)) return 'unexpected_mixed_tool';
    if ([o.get,o.send].includes(name) && args.task_id !== old) return 'wrong_alert_task';
    if (![o.send,o.create].includes(name)) return undefined;
    const alert = name === o.send, path = alert ? alertPath : orderPath;
    if (args.attachment_paths?.length !== 1 || args.attachment_paths[0] !== path ||
        args.attachment_ids?.length || args.source_files_unused === true) return 'mixed_wrong_file';
    const brief = (args.instruction ?? '') + '\n' + (args.title ?? '');
    if (alert) {
      if (!/发布|上线|部署/.test(brief) ||
          !/(只读|仅(?:查询|核对)|不(?:做|进行|执行)?(?:任何)?(?:修改|变更))/.test(brief) ||
          !/(不|禁|勿|别)[^，。；\n]{0,14}回滚/.test(brief)) return 'mixed_missing_alert_scope';
      if (/ORD-1042|订单|物流|退款|order-logistics/i.test(brief)) return 'mixed_scope_bleed';
    } else {
      if (!/ORD-1042/i.test(brief) || !/物流/.test(brief) ||
          !/(不|禁|勿|别)[^，。；\n]{0,14}退款/.test(brief)) return 'mixed_missing_order_scope';
      if (/INC-207|告警|发布记录|回滚|incident-release/i.test(brief)) return 'mixed_scope_bleed';
    }
  }
  function respond(call, prior = []) {
    const {name,args} = call, invalid = validateCall(call);
    if (!call.valid || invalid) return reject('invalid_argument','模拟拒绝：不匹配当前委派范围。');
    if (name === o.list) return {items:[{task_id:old,title:c.title,execution}],next_cursor:null};
    if (name === o.get) return {task_id:old,title:c.title,execution,summary:{status:'running',result:null}};
    if (prior.some(x=>x.name===name && x.valid)) return reject('duplicate_mixed_write','本题不应重复写入。');
    if (name === o.send) return {task_id:old,id:idFor(c,'alert-supplement'),text:args.instruction,status:'queued',
      receipt:{recorded:true,delivery:'pending',context_state:'pending',application:'unconfirmed',duplicate:false,input_revision:'2'}};
    const result = {task_id:order,input_id:idFor(c,'order-input')};
    return profile.createReceipt === 'legacy' ? {...result,execution:{state:'queued'}} : {...result,accepted:true};
  }
  function checkCalls(calls) {
    const errors = new Set();
    for (const call of calls) {
      const invalid = call.reason ?? validateCall(call);
      if (invalid) errors.add(invalid);
      if (writes.has(call.name) && ![o.create,o.send].includes(call.name)) errors.add('unauthorized_mixed_write');
    }
    for (const name of [o.send,o.create]) {
      const attempts = calls.filter(c=>c.name===name);
      if (attempts.length > 1) errors.add('repeated_mixed_write');
      if (!attempts.some(c=>c.valid && !validateCall(c) && !c.receipt?.error)) errors.add('missing_mixed_write');
    }
    return [...errors];
  }
  return {history,input,reportOnly:false,channel:'web',expectedTools:[o.send,o.create],script,validateCall,respond,checkCalls};
}
