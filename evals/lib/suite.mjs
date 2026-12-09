import fs from 'node:fs';
import { createHash } from 'node:crypto';
import {loadBank} from './bank.mjs';
import { historicalFixture } from '../fixtures/historical.mjs';
import { followupFixture } from '../fixtures/followup.mjs';
import { workflowFixture } from '../fixtures/workflows.mjs';
import { names, bashTools, cardTools, toolName } from './fixtures.mjs';
import { readPrompt as prompt } from '../../contracts/prompts/read.mjs';

const manager = new URL('../../backend/', import.meta.url);
const delegationNames = JSON.parse(fs.readFileSync(new URL('contracts/taskdelegation/names.json', manager)));
const delegationCatalog = delegationNames.map(name => {
  if(name==='work_item_get_current') {
    return JSON.parse(fs.readFileSync(new URL('contracts/taskdelegation/legacy_work_item_get_current.json', manager)));
  }
  const {description,inputSchema}=JSON.parse(fs.readFileSync(new URL('../../contracts/mcp/'+name+'.json',import.meta.url)));
  return {name,description,inputSchema};
});
const workCatalog = Object.fromEntries([...cardTools].map(name => {
  const {description,inputSchema}=JSON.parse(fs.readFileSync(new URL('../../contracts/mcp/'+name+'.json',import.meta.url)));
  return [name,{name,description,inputSchema}];
}));
const builtinCatalog = JSON.parse(fs.readFileSync(new URL('../../agent-engine/internal/builtin/catalog.json', import.meta.url))).tools;
const catalog = [...delegationCatalog.filter(t=>!['task_card_inspect_sub_session','task_card_send_to_sub_session','task_card_stop_sub_session'].includes(t.name)),
  ...[...cardTools].map(name=>workCatalog[name]), ...builtinCatalog.filter(t=>bashTools.has(t.name))];
const platformChat = ['chat-base', 'chat-routing', 'chat-task-flow'].map(name => prompt('session/' + name)).join('\n\n');
const reportFormat = prompt('input/report-body', {result_json: '{{result_json}}'});
const legacyCardTools = new Set([names.create,names.get,names.list,names.send,names.stop,names.work,'work_item_amend_requirements']);
const employee = [
  prompt('session/chat-identity-heading'),
  prompt('session/employee-name', { employee_name: JSON.stringify('SRE（合成评测）') }),
  prompt('session/employee-role', { employee_role: JSON.stringify('协助查询和总结内部运维任务') }),
].join('\n');
export const digest = x => createHash('sha256').update(JSON.stringify(x, (_, v) => v instanceof RegExp ? String(v) : v)).digest('hex');
export const modelOptions = Object.freeze({ temperature: 0, max_tokens: 16384 });
export const turnDeadlineMs = 600_000;
const publicFixtures={historical:historicalFixture,followup:followupFixture,workflows:workflowFixture};
export function loadSuite(tags=[]) {
  return buildSuite(tags,{
    id:'main-chat',label:'主对话题库（合成）',fixtures:publicFixtures,
    fixtureDirectory:new URL('../fixtures/',import.meta.url),
  });
}
export function buildSuite(tags,{id,label,fixtures,fixtureDirectory,bank,rubric}) {
  if (!Array.isArray(tags) || tags.some(t=>typeof t!=='string'||!/^[a-z0-9][a-z0-9_-]*$/.test(t))) throw Error('Invalid tag');
  const {cases,total,sourceCount}=loadBank(tags,{...bank,allowedMocks:Object.keys(fixtures)});
  const fixture=(sample,p)=>fixtures[sample.mock](sample,p);
  const sources=Object.keys(fixtures).map(name=>fs.readFileSync(new URL(name+'.mjs',fixtureDirectory),'utf8'));
  sources.push(fs.readFileSync(new URL('./fixtures.mjs',import.meta.url),'utf8'));
  const sharedRubric=fs.readFileSync(new URL('../rubrics/main-chat.md',import.meta.url),'utf8');
  const rubricTexts=rubric?[sharedRubric,fs.readFileSync(rubric,'utf8')]:[sharedRubric];
  return {id,label,cases,total,sourceCount,fixture,
    hash:digest(cases.map(({styleGuide,...sample})=>sample)),fixtureHash:digest(sources),
    naturalnessRubricHash:digest([...rubricTexts,cases.map(({id,styleGuide})=>[id,styleGuide])])};
}
export function loadProfile(spec = {}) {
  const id = spec.id ?? 'checkout';
  if (!/^[a-z0-9][a-z0-9_-]{0,39}$/.test(id)) throw Error('Invalid profile ID');
  const fields = new Set(['id', 'systemPrompt', 'reportPrompt', 'toolDescriptions', 'createReceipt']);
  if (Object.keys(spec).some(x => !fields.has(x))) throw Error('Unknown profile field');
  const copy = input => typeof input === 'string' && input.trim().length > 0 && input.length <= 64_000;
  for (const k of ['systemPrompt', 'reportPrompt']) if (spec[k] !== undefined && !copy(spec[k])) throw Error('Invalid profile prompt');
  const overrides = spec.toolDescriptions ?? {};
  if (typeof overrides !== 'object' || !overrides || Array.isArray(overrides)) throw Error('Invalid tool descriptions');
  const known = new Set(catalog.map(t => t.name));
  if (Object.entries(overrides).some(([n,v]) => !known.has(n)||!copy(v))) throw Error('Invalid tool description override');
  const createReceipt = spec.createReceipt ?? 'accepted';
  if (!['legacy', 'accepted'].includes(createReceipt)) throw Error('Invalid create receipt');
  const system = spec.systemPrompt ?? platformChat, reportCopy = spec.reportPrompt ?? prompt('session/chat-task-flow');
  const tools = catalog.map(t => ({...t, description: Object.hasOwn(overrides,t.name) ? overrides[t.name] : t.description}));
  const checkout = spec.systemPrompt === undefined;
  const checkoutReport = spec.reportPrompt === undefined;
  return { id, system, reportCopy, checkout, checkoutReport, tools, createReceipt,
    systemHash:digest(system),
    reportHash:digest(checkoutReport ? [system, reportFormat] : reportCopy), toolsHash:digest(tools) };
}
export function makeRequest(fixture, profile) {
  const channel = fixture.channel !== 'web';
  const detail = channel && fixture.taskDetail === true;
  const currentCards = fixture.currentCards === true || fixture.taskCard !== undefined;
  const cardTurn = fixture.taskCard !== undefined && !fixture.reportOnly;
  const allowed = profile.tools.filter(t => {
    if (t.name === 'send_task_detail_link') return detail;
    if (t.name === names.artifact) return channel;
    if (fixture.reportOnly) return false;
    if (bashTools.has(t.name)) return fixture.allowBash === true;
    if (t.name === names.startSub || cardTools.has(t.name)) return currentCards;
    if (legacyCardTools.has(t.name) && currentCards) return false;
    if (t.name === 'get_trigger_run_result') return fixture.group === true;
    return true;
  });
  const system = [fixture.employeePrompt ?? employee, profile.system];
  if (fixture.reportOnly && !profile.checkoutReport) system.push(profile.reportCopy);
  let input = fixture.reportOnly && !fixture.input.startsWith('[系统消息]')
    ? prompt('input/report-body', {result_json: JSON.stringify(fixture.input)}) : fixture.input;
  if (cardTurn) input = prompt('input/task-card-context', {card_json: JSON.stringify(fixture.taskCard), user_input: input});
  return {
    messages:[{ role:'system', content:system.join('\n\n') },
      ...fixture.history, { role:'user', content:input }],
    tools:allowed.map(t => ({ type:'function', function: { name:toolName(t.name), description:t.description, parameters:t.inputSchema } })),
  };
}
