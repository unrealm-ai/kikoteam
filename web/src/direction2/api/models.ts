import { platformRequest, post } from './platform';
import type { ModelProtocol } from '../types';

export type EmployeeHarness = 'pi' | 'codex';
export const harnessOptions = [{label:"Pi",value:"pi"},{label:"Codex",value:"codex"}];
export const harnessLabel = (h?: EmployeeHarness) => h === "codex" ? "Codex" : "Pi";

export interface CodexReasoning {options: string[]; default: string; configured_default?: string}
export const effectiveCodexDefault = (catalog: CodexReasoning) => catalog.configured_default || catalog.default;
export const codexEffortOptions = (catalog: CodexReasoning) => [
  {label: `模型默认（${effectiveCodexDefault(catalog)}）`, value:''},
  ...catalog.options.map(value => ({label:value,value}))
];

export interface ModelPrices {
  input: string; output: string; cache_read: string | null; cache_write: string | null;
}
export interface ModelProfile {
  id: string; name: string; description: string; protocol: ModelProtocol; harness?: EmployeeHarness;
  base_url: string; model_id: string; version: number; has_key: boolean;
  vision_status: 'passed' | 'unsupported' | 'unknown'; enabled: boolean;
  is_default: boolean; tested_at: string; validated?: boolean; codex_reasoning?: CodexReasoning;
}
export type ModelChoice = (ModelProfile & {source?: 'workspace'; prices?: undefined}) | {
  id: string; name: string; protocol: ModelProtocol; source: 'platform';
  enabled: boolean; validated: boolean; is_default: boolean; prices: ModelPrices; harness?: EmployeeHarness;
};
export const modelProtocols = [
  { label: 'Chat Completions', value: 'chat_completions' },
  { label: 'OpenAI Responses', value: 'openai_responses' },
  { label: 'Anthropic Messages', value: 'anthropic_messages' },
  { label: '本地 Codex', value: 'codex_local' }
] satisfies {label:string;value:ModelProtocol}[];
export const modelProtocolLabel = (protocol: ModelProtocol) => modelProtocols.find(p => p.value === protocol)?.label ?? protocol;
export const modelHarness = (m: {harness?: EmployeeHarness; protocol: ModelProtocol}): EmployeeHarness =>
  m.harness ?? (m.protocol === 'codex_local' ? 'codex' : 'pi');
export const selectedModelHarness = (protocol: ModelProtocol, harness?: EmployeeHarness): EmployeeHarness =>
  protocol === 'codex_local' ? 'codex' : protocol === 'openai_responses' ? harness ?? 'pi' : 'pi';
export const canRunModel = (m: ModelChoice, harness?: EmployeeHarness) =>
  m.enabled && !!m.validated && (!harness || modelHarness(m) === harness);
export const isPiEmployeeModel = (m: { protocol: ModelProtocol; harness?: string | undefined }) =>
  m.protocol !== 'codex_local' && (m.harness === undefined || m.harness === 'pi');
export function preferredPiModel(models: ModelChoice[]): ModelChoice | undefined {
  const eligible = models.filter(m => isPiEmployeeModel(m) && canRunModel(m));
  return eligible.find(m => m.is_default) ?? eligible[0];
}
export const choiceValue = (m: ModelChoice) => `${m.source ?? 'workspace'}:${m.id}`;
export function modelSelection(value: string) {
  const [source, id] = value.split(':');
  return source === 'platform' ? { platform_model_id: id! } : { model_profile_id: id! };
}
export function modelOptions(models: ModelChoice[], harness?: EmployeeHarness) {
  return (['platform', 'workspace'] as const).flatMap(source => {
    const children = models.filter(m => (m.source ?? 'workspace') === source && (!harness || modelHarness(m) === harness)).map(m => ({
      label: `${m.name}${m.protocol === 'codex_local' ? '（本机登录）' : ''}${m.is_default ? '（默认）' : ''}${m.prices && m.protocol !== 'codex_local' ? ` · 输入 ${m.prices.input} / 输出 ${m.prices.output} 积分 / 百万 Token` : ''}`,
      value: choiceValue(m), disabled: !canRunModel(m)
    }));
    return children.length ? [{ type: 'group' as const, key: source, label: source === 'platform' ? '官方模型' : '自备模型', children }] : [];
  });
}
export interface ModelConfiguration {
  harness?: EmployeeHarness;
  name: string; description: string; protocol: ModelProtocol;
  base_url?: string; model_id: string; api_key?: string;
}
export interface ModelCaseResult {
  status: 'passed' | 'failed' | 'unsupported' | 'unknown';
  output: string; issue?: string; duration_ms: number; http_status?: number;
}
export interface ModelTestResult {
  receipt: string; expires_at: string; text: ModelCaseResult; image: ModelCaseResult; codex_reasoning?: CodexReasoning;
}
const base = (workspace: string) => `/workspaces/${encodeURIComponent(workspace)}/model-profiles`;
const resource = (workspace: string, id: string) => `${base(workspace)}/${encodeURIComponent(id)}`;
export const modelProfilesApi = {
  choices: (workspace: string, page = 1, signal?: AbortSignal) => platformRequest<{ items: ModelChoice[]; total: number; page: number; page_size: number }>(
    `${base(workspace)}?include_platform=true&page=${page}&page_size=20`, signal ? { signal } : {}
  ),
  list: (workspace: string, page = 1, signal?: AbortSignal) => platformRequest<{ items: ModelProfile[]; total: number; page: number; page_size: number }>(`${base(workspace)}?page=${page}&page_size=20`, { ...(signal ? { signal } : {}) }),
  test: (workspace: string, config: ModelConfiguration, existing?: { id: string; version: number }, signal?: AbortSignal) => platformRequest<ModelTestResult>(`${base(workspace)}/test`, {
    ...post({ ...config, ...(existing ? { model_profile_id: existing.id, version: existing.version } : {}) }),
    signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(50000)]) : AbortSignal.timeout(50000)
  }),
  save: (workspace: string, config: ModelConfiguration, receipt: string, existing?: { id: string; version: number }, codexDefaultEffort?: string) => platformRequest<ModelProfile>(existing ? resource(workspace, existing.id) : base(workspace), {
    method: existing ? 'PATCH' : 'POST', body: JSON.stringify({ ...config, test_receipt: receipt, ...(codexDefaultEffort ? {codex_default_effort:codexDefaultEffort} : {}), ...(existing ? { version: existing.version } : {}) })
  }),
  status: (workspace: string, profile: ModelProfile) => platformRequest<ModelProfile>(resource(workspace, profile.id), { method: 'PATCH', body: JSON.stringify({ version: profile.version, enabled: !profile.enabled }) }),
  setDefault: (workspace: string, profile: ModelProfile) => platformRequest<ModelProfile>(`${resource(workspace, profile.id)}/set-default`, post({ version: profile.version })),
  revokeKey: (workspace: string, profile: ModelProfile) => platformRequest<ModelProfile>(`${resource(workspace, profile.id)}/revoke-key`, post({ version: profile.version }))
};
