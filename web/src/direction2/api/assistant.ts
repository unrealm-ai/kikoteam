import { platformRequest } from './platform';
export interface AssistantCard { key: string; title: string; description: string; input: string }
export interface AssistantEntry {
  agent_id?: string;
  local_codex_offer?: string;
  cards: AssistantCard[];
  pending?: boolean;
  onboarding_collapsed?: boolean;
  onboarding_reset_version?: number;
}
export interface MarketOnboardingCollapseResult {
  collapsed: boolean;
  reset_version: number;
}
export const assistantApi = {
  entry: (workspace: string, signal?: AbortSignal) =>
    platformRequest<AssistantEntry>(`/workspaces/${encodeURIComponent(workspace)}/assistant`, signal ? { signal } : {}),
  chooseLocalCodex: (workspace: string, accept: boolean, modelID: string, signal: AbortSignal) =>
    platformRequest<void>(`/workspaces/${encodeURIComponent(workspace)}/local-first-run/codex`, {
      method: 'POST', body: JSON.stringify(accept ? { accept, model_id: modelID } : { accept }), signal,
    }),
  collapseOnboarding: (signal?: AbortSignal) =>
    platformRequest<MarketOnboardingCollapseResult>('/me/market-onboarding/collapse', {
      method: 'POST',
      ...(signal ? { signal } : {}),
    }),
};
