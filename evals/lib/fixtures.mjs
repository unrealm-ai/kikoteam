import { createHash } from 'node:crypto';

export const prefix = 'mcp__task_delegation__';
export const cardPrefix = 'mcp__task_cards__';
const builtinPrefix = 'mcp__builtin__';
export const bashTools = new Set(['bash_start','bash_poll']);
export const cardTools = new Set(['task_card_create','task_card_get','task_card_list','task_card_supplement','task_card_stop','task_card_submit_result']);
export const toolName = name => (cardTools.has(name) ? cardPrefix : bashTools.has(name) ? builtinPrefix : prefix) + name;
export const toolOperation = name => name.startsWith(cardPrefix) ? name.slice(cardPrefix.length) :
  name.startsWith(builtinPrefix) ? name.slice(builtinPrefix.length) :
  name.startsWith(prefix) ? name.slice(prefix.length) : name;
export const names = Object.freeze({
  get: 'task_delegation_get_session',
  list: 'task_delegation_list_sessions',
  send: 'task_delegation_supplement_task',
  stop: 'task_delegation_stop_session',
  cancel: 'task_card_todo_cancel',
  create: 'task_delegation_create_session',
  work: 'work_item_get_current',
  artifact: 'reply_with_files',
  startSub: 'task_card_start_sub_session',
  cardGet: 'task_card_get', cardList: 'task_card_list',
  cardSend: 'task_card_supplement', cardStop: 'task_card_stop',
  cardCreate: 'task_card_create', cardSubmit: 'task_card_submit_result',
  bashStart: 'bash_start', bashPoll: 'bash_poll',
});
// Fixtures use Manager's canonical instruction name; only these two tools
// publish the renamed wire field. Keep fixture assertions independent of it.
export function modelToolArgs(name,args){
  if (![names.create,names.send].includes(name)||!Object.hasOwn(args,'instruction')||Object.hasOwn(args,'user_requirements'))return args;
  const {instruction,...rest}=args;
  return {...rest,user_requirements:instruction};
}
export const writeNames = new Set([
  names.send, names.stop, names.cancel, names.create, names.artifact, names.startSub, names.cardSend, names.cardStop, names.cardCreate, names.cardSubmit, names.bashStart, 'send_task_detail_link',
  'task_card_todo_create', 'task_card_todo_start', 'task_card_todo_update',
  'work_item_amend_requirements',
]);
export function idFor(c, tag) {
  const s = createHash('sha256').update(c.id + ':' + tag).digest('hex');
  return [s.slice(0, 8), s.slice(8, 12), '4' + s.slice(13, 16), '8' + s.slice(17, 20), s.slice(20, 32)].join('-');
}
export function ids(c) {
  return Object.fromEntries(
    ['task', 'session', 'turn', 'input', 'new_input', 'new_turn', 'artifact'].map(x => [x + '_id', idFor(c, x.replace('_', '-'))]),
  );
}
export const reject = (code, message, recovery) => ({
  error: { code, message }, ...(recovery ? { recovery } : {}),
});
