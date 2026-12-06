import { platformRequest } from './platform';
export interface AssistantCard { key: string; title: string; description: string; input: string }
export interface AssistantEntry {
  agent_id?: string;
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
  collapseOnboarding: (signal?: AbortSignal) =>
    platformRequest<MarketOnboardingCollapseResult>('/me/market-onboarding/collapse', {
      method: 'POST',
      ...(signal ? { signal } : {}),
    }),
};
