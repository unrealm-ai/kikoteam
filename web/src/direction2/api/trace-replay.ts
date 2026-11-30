import { platformRequest } from './platform';

export type TraceKind = 'conversation' | 'trigger' | 'task';
export interface TraceSession {
  id: string;
  mode: 'chat' | 'task';
  title: string;
  task_id?: string;
  source_input_id?: string;
  created_at: string;
}
export interface TraceEntry {
  id: string;
  parent_id?: string;
  at: string;
  role: string;
  parts: { kind: string; text?: string; tool?: string; call_id?: string; arguments?: string; error?: boolean }[];
}
export interface TraceReplay {
  sessions: TraceSession[];
  session?: TraceSession;
  more_sessions?: boolean;
  history: { state: 'ready' | 'missing' | 'ambiguous'; entries?: TraceEntry[]; next_offset?: number };
}

export function loadTrace(workspace: string, kind: TraceKind, id: string, session: string, offset: number, signal: AbortSignal) {
  const q = new URLSearchParams({ kind, id });
  if (session) q.set('session', session);
  if (offset) q.set('offset', String(offset));
  return platformRequest<TraceReplay>(`/workspaces/${encodeURIComponent(workspace)}/trace-replay?${q}`, { signal });
}

export function traceLocation(workspace: string, kind: TraceKind, id: string) {
  return '#/?' + new URLSearchParams({ ws: workspace, view: 'tasks', sub: 'trace', trace: kind + ':' + id });
}
