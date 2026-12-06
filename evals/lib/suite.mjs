import fs from 'node:fs';
import { createHash } from 'node:crypto';
import {loadBank} from './bank.mjs';
import { historicalFixture } from '../fixtures/historical.mjs';
import { followupFixture } from '../fixtures/followup.mjs';
import { workflowFixture } from '../fixtures/workflows.mjs';
import { names, prefix } from './fixtures.mjs';
import { readPrompt as prompt } from '../../contracts/prompts/read.mjs';

const manager = new URL('../../backend/', import.meta.url);
const catalog = JSON.parse(fs.readFileSync(new URL('contracts/taskdelegation/tools.json', manager)));
const platformChat = prompt('session/chat-base');
const blocks = Object.fromEntries(Object.entries({
  Delegation: 'delegation', Attachment: 'attachments', PrivateDelegation: 'private', Group: 'channel-group',
  Report: 'report', ReportArtifacts: 'report-artifacts', ReportLink: 'report-link',
}).map(([name, file]) => [name, prompt('turn/chat-' + file)]));
const reportSource = prompt('input/report-marker');
const cardPolicy = [prompt('turn/chat-task-card'), prompt('turn/task-card-progress') +
  prompt('turn/task-card-delivery', {submit_tool: 'submit_task_result'})];
const subSessionTools = new Set([names.startSub, names.inspectSub, names.sendSub, names.stopSub]);
const employee = [
  prompt('session/employee'),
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
  const system = spec.systemPrompt ?? platformChat, reportCopy = spec.reportPrompt ?? blocks.Report;
  const tools = catalog.map(t => ({...t, description: Object.hasOwn(overrides,t.name) ? overrides[t.name] : t.description}));
  const checkout = spec.systemPrompt === undefined;
  const checkoutReport = spec.reportPrompt === undefined;
  return { id, system, reportCopy, checkout, checkoutReport, tools, createReceipt,
    systemHash:digest(checkout ? [system, ...cardPolicy, blocks.Attachment, blocks.Delegation, blocks.PrivateDelegation, blocks.Group] : system),
    reportHash:digest(checkoutReport ? [reportCopy, reportSource, blocks.ReportArtifacts, blocks.ReportLink] : reportCopy), toolsHash:digest(tools) };
}
export function makeRequest(fixture, profile) {
  const channel = fixture.channel !== 'web';
  const detail = channel && fixture.taskDetail === true;
  const cardTurn = fixture.taskCard !== undefined && !channel && !fixture.group && !fixture.reportOnly;
  const allowed = profile.tools.filter(t => {
    if (t.name === 'send_task_detail_link') return detail;
    if (t.name === names.artifact) return channel;
    if (fixture.reportOnly) return false;
    if (subSessionTools.has(t.name)) return cardTurn;
    if (t.name === names.create && cardTurn) return false;
    if (t.name === 'get_trigger_run_result') return fixture.group === true;
    return true;
  });
  const system = [fixture.employeePrompt ?? employee, profile.system];
  if (fixture.reportOnly) {
    system.push(profile.reportCopy);
    if (profile.checkoutReport && channel) {
      system.push(blocks.ReportArtifacts);
      if (detail) system.push(blocks.ReportLink);
    }
  } else if (profile.checkout) {
    if (cardTurn) system.push(...cardPolicy);
    system.push(blocks.Attachment, blocks.Delegation, fixture.group ? blocks.Group : blocks.PrivateDelegation);
  }
  let input = fixture.reportOnly ? reportSource + '\n\n' + fixture.input : fixture.input;
  if (cardTurn) input = prompt('input/task-card-context', {card_json: JSON.stringify(fixture.taskCard), user_input: input});
  return {
    messages:[{ role:'system', content:system.join('\n\n') },
      ...fixture.history, { role:'user', content:input }],
    tools:allowed.map(t => ({ type:'function', function: { name:prefix + t.name, description:t.description, parameters:t.inputSchema } })),
  };
}
