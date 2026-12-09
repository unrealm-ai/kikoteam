import { t } from '../i18n';
import { platformRequest } from './platform';
import type { Page } from './manager';
export interface WorkItem {
  linked_task_ids?: string[];
  id: string;
  title: string;
  goal: string;
  criteria: string;
  status: string;
  reason: string;
  origin_employee: string;
  current_employee: string;
  created_at: string;
  updated_at: string;
}
export interface WorkEvent {
  id: string;
  kind: string;
  employee: string;
  target_employee: string;
  summary: string;
  created_at: string;
  deliveries: { conversation_id: string; destination: string; status: string }[];
}
export interface WorkDetail extends WorkItem {
  events: WorkEvent[];
  has_more: boolean;
}
export interface WorkScope {
  mode: 'inherit' | 'all' | 'allowlist' | 'denylist';
  employee_ids: string[];
}
export interface ReceiverPolicy {
  version: string;
  scope: WorkScope;
}
export function workStatusLabel(status: string) {
  return status === 'pending' ? t('api.workItems.pending') : workStatuses[status] || status;
}
export const workStatuses: Record<string, string> = {
  get working() { return t('api.workItems.working'); },
  get awaiting_acceptance() { return t('api.workItems.awaitingAcceptance'); },
  get completed() { return t('api.workItems.completed'); },
  get failed() { return t('api.workItems.failed'); },
  get blocked() { return t('api.workItems.blocked'); },
  get cancelled() { return t('api.workItems.cancelled'); },
};
const base = (w: string) => '/workspaces/' + encodeURIComponent(w);
const receiver = (w: string, a: string) =>
  base(w) + '/agents/' + encodeURIComponent(a) + '/handoff-scope';
export const workApi = {
  list: (w: string, query: URLSearchParams, signal: AbortSignal) =>
    platformRequest<Page<WorkItem> & {status_counts?:Record<string,number>}>(base(w) + '/work-items?' + query, { signal }),
  detail: (w: string, id: string, before: string, signal: AbortSignal) =>
    platformRequest<WorkDetail>(
      base(w) +
        '/work-items/' +
        encodeURIComponent(id) +
        (before ? '?before=' + encodeURIComponent(before) : ''),
      { signal },
    ),
  receiver: (w: string, a: string, signal: AbortSignal) =>
    platformRequest<ReceiverPolicy>(receiver(w, a), { signal }),
  saveReceiver: (w: string, a: string, policy: ReceiverPolicy, signal: AbortSignal) =>
    platformRequest<ReceiverPolicy>(receiver(w, a), {
      method: 'PUT',
      body: JSON.stringify(policy),
      signal,
    }),
};
