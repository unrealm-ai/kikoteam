import type { SessionEvent } from '../api/manager';
import type { TaskRecord } from '../api/tasks';
import { formatTime, t, type MessageKey } from '../i18n';

function reactiveLabelRecord(keys: Record<string, MessageKey>): Record<string, string> {
  return new Proxy({} as Record<string, string>, {
    get(_target, prop) {
      if (typeof prop === 'string' && Object.prototype.hasOwnProperty.call(keys, prop)) {
        const key = keys[prop];
        return key ? t(key) : undefined;
      }
      return undefined;
    },
    has(_target, prop) {
      return typeof prop === 'string' && Object.prototype.hasOwnProperty.call(keys, prop);
    },
    ownKeys() {
      return Object.keys(keys);
    },
    getOwnPropertyDescriptor(_target, prop) {
      if (typeof prop === 'string' && Object.prototype.hasOwnProperty.call(keys, prop)) {
        const key = keys[prop];
        return key ? { enumerable: true, configurable: true, value: t(key) } : undefined;
      }
      return undefined;
    },
  });
}

const videoStateKeys: Record<string, MessageKey> = {
  submitting: 'chat.videoState.submitting',
  queued: 'chat.videoState.queued',
  in_progress: 'chat.videoState.inProgress',
  saving: 'chat.videoState.saving',
  ready: 'chat.videoState.ready',
  failed: 'chat.videoState.failed',
  pending_review: 'chat.videoState.pendingReview',
};
export const videoStates: Record<string, string> = reactiveLabelRecord(videoStateKeys);

// The persisted runtime space of a chat handoff is not a product-level
// task space. Only an explicitly projected trigger card can show it.
export function triggerCardSpace(task?: TaskRecord | null): string | undefined {
  return task?.card && task.source.kind === 'trigger' ? task.task_space_id || undefined : undefined;
}

export function taskOriginLabel(task: TaskRecord): string {
  if (task.source.kind === 'trigger') return t('chat.taskOrigin.trigger');
  if (task.source.kind === 'chat_delegation' || task.source.chat_session_id) return t('chat.taskOrigin.chatDelegation');
  return task.card ? t('chat.taskOrigin.standaloneCard') : t('chat.taskOrigin.standalone');
}

const cardStateKeys: Record<'working' | 'awaiting_files' | 'review' | 'delivered' | 'stopped', MessageKey> = {
  working: 'chat.cardState.working',
  awaiting_files: 'chat.cardState.awaitingFiles',
  review: 'chat.cardState.review',
  delivered: 'chat.cardState.delivered',
  stopped: 'common.state.cancelled',
};
export function taskCardState(task: TaskRecord) {
  const { execution, latest_turn: turn, reported_progress: progress } = task;
  const pending = execution.required_actions?.[0];
  let state = execution.state;
  if (task.lifecycle === 'archived') state = 'archived';
  else if (task.planning_state === 'planned') state = 'planned';
  else if (task.planning_state === 'canceled') state = 'todo_canceled';
  else if (task.card?.waiting_confirmation && state !== 'stopping') {
    return { label: t('chat.taskCard.waitingConfirmation'), state: 'waiting_confirmation', showProgress: !!progress, message: t('chat.taskCard.waitingConfirmationHint') };
  }
  else if (pending && state !== 'stopping') state = 'waiting_confirmation';
  else if (state === 'idle') {
    state = execution.background_process_count ? 'background_active' : turn?.status || 'idle';
    if (turn?.has_unknown_tool_results) state = 'unknown';
  }

  if (task.card && state === 'blocked' && execution.block_reason?.startsWith('handoff_')) {
    return { label: t('chat.taskPhase.blocked'), state, showProgress: !!progress, message: sessionStatus(execution.block_reason) };
  }
  if (task.card && !pending && !['archived', 'planned', 'todo_canceled', 'stopping'].includes(state)) {
    const card = task.card;
    const executionNeedsAttention = ['blocked', 'failed', 'stopping', 'stopped', 'interrupted', 'unknown', 'archived', 'canceled', 'rejected'].includes(state);
    if (card.state !== 'working' || !executionNeedsAttention && !task.video_generation_status) {
      return { label: t(cardStateKeys[card.state]), state: card.state, showProgress: !!progress, message: card.result || progress?.summary || '' };
    }
  }

  let label = taskPhases[state] || sessionStatus(state);
  let message = '';
  if (state === 'waiting_confirmation') {
    if (pending?.type === 'work_item') label = t('chat.taskCard.waitingWorkItem');
    message = pending?.message || '';
  } else if (state === 'completed') label = t('chat.taskCard.turnCompleted');
  else if (state === 'blocked' && execution.block_reason) message = sessionStatus(execution.block_reason);

  const showProgress = !!progress && progress.turn_id === (execution.active_turn_id || turn?.id)
    && ['running', 'completed', 'background_active'].includes(state);
  if (state === 'running' && !showProgress) message = t('chat.taskCard.startedWaitingSteps');
  const videoState = task.video_generation_status ? videoStates[task.video_generation_status] : undefined;
  if (videoState && ['running', 'queued', 'completed', 'background_active', 'idle'].includes(state)) {
    return { label: t('chat.videoState.prefixed', { state: videoState }), state: 'video_generation', showProgress, message: '' };
  }
  return { label, state, showProgress, message };
}

export function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}
export function text(value: unknown): string { return typeof value === 'string' ? value : ''; }
export function eventText(event: SessionEvent): string {
  return event.content?.filter(c => c.type === 'text').map(c => c.text).join('\n') || event.error?.message || event.message || event.summary || '';
}
export function workItemProgress(execution?: { required_actions?: { type: string; message: string }[] } | null): string | undefined {
  return execution?.required_actions?.find(action => action.type === 'work_item')?.message;
}

const taskPhaseKeys: Record<string, MessageKey> = {
  planned: 'chat.taskPhase.planned',
  todo_canceled: 'chat.taskPhase.todoCanceled',
  queued: 'chat.taskPhase.queued',
  preparing_environment: 'chat.taskPhase.preparingEnvironment',
  running: 'chat.taskPhase.running',
  background_active: 'chat.taskPhase.backgroundActive',
  preparing_confirmation: 'chat.taskPhase.preparingConfirmation',
  waiting_confirmation: 'chat.taskPhase.waitingConfirmation',
  waiting_for_confirmation: 'chat.taskPhase.waitingConfirmation',
  waiting_resume: 'chat.taskPhase.waitingResume',
  waiting_handoff: 'chat.taskPhase.waitingHandoff',
  waiting_for_handoff: 'chat.taskPhase.waitingHandoff',
  waiting_acceptance: 'chat.taskPhase.waitingAcceptance',
  handoff_failed: 'chat.taskPhase.handoffFailed',
  completed: 'common.state.completed',
  success: 'common.state.completed',
  failed: 'common.state.failed',
  stopping: 'chat.taskPhase.stopping',
  stopped: 'chat.taskPhase.stopped',
  canceled: 'common.state.cancelled',
  cancelled: 'common.state.cancelled',
  interrupted: 'chat.taskPhase.interrupted',
  archived: 'common.state.archived',
  blocked: 'chat.taskPhase.blocked',
  idle: 'chat.taskPhase.idle',
  waiting_for_action: 'chat.taskPhase.waitingForAction',
  rejected: 'chat.taskPhase.rejected',
  engine_recovery_pending: 'chat.taskPhase.engineRecoveryPending',
  unknown: 'chat.taskPhase.unknown',
};
export const taskPhases: Record<string, string> = reactiveLabelRecord(taskPhaseKeys);

export function taskPhaseLabel(phase?: string): string {
  return taskPhases[phase || ''] || t('chat.taskPhase.unknown');
}

const sessionStatusKeys: Record<string, MessageKey> = {
  handoff_task_cards_unavailable: 'chat.sessionStatus.handoffToolsUnavailable',
  handoff_runtime_unavailable: 'chat.sessionStatus.handoffRuntimeUnavailable',
  handoff_execution_failed: 'chat.sessionStatus.handoffExecutionFailed',
  engine_recovery_pending: 'chat.taskPhase.engineRecoveryPending',
  awaiting_confirmation: 'chat.sessionStatus.awaitingConfirmation',
  card_working: 'chat.sessionStatus.cardWorking',
  card_awaiting_files: 'chat.cardState.awaitingFiles',
  card_review: 'chat.sessionStatus.cardReview',
  card_stopped: 'chat.sessionStatus.cardStopped',
  card_superseded: 'chat.sessionStatus.cardSuperseded',
  queued: 'chat.sessionStatus.queued',
  started: 'chat.sessionStatus.started',
  processed: 'chat.sessionStatus.processed',
  canceled: 'common.state.cancelled',
  rejected: 'chat.sessionStatus.rejected',
  running: 'common.state.running',
  stopping: 'chat.taskPhase.stopping',
  stopped: 'chat.taskPhase.stopped',
  waiting_for_action: 'chat.sessionStatus.waitingForAction',
  waiting_for_confirmation: 'chat.taskCard.waitingConfirmation',
  waiting_for_handoff: 'chat.sessionStatus.waitingForHandoff',
  input_applied: 'chat.sessionStatus.inputApplied',
  completed: 'chat.sessionStatus.completed',
  failed: 'common.state.failed',
  interrupted: 'chat.sessionStatus.interrupted',
  idle: 'chat.sessionStatus.idle',
  blocked: 'chat.sessionStatus.blocked',
  unknown: 'chat.sessionStatus.unknown',
  active: 'chat.sessionStatus.active',
  planned: 'chat.sessionStatus.planned',
  todo_canceled: 'chat.sessionStatus.todoCanceled',
  background_active: 'chat.sessionStatus.backgroundActive',
  archived: 'common.state.archived',
};
export function sessionStatus(value?: string): string {
  const key = sessionStatusKeys[value || ''];
  return key ? t(key) : value || t('chat.sessionStatus.fallback');
}

const availabilityKeys: Record<string, MessageKey> = {
  pending: 'chat.availability.pending',
  unavailable: 'chat.availability.unavailable',
  forbidden: 'chat.availability.forbidden',
  redacted: 'chat.availability.redacted',
  omitted: 'chat.availability.omitted',
  truncated: 'chat.availability.truncated',
};
export function availability(value?: string): string {
  const key = availabilityKeys[value || ''];
  return t(key ?? 'chat.availability.unavailable');
}
// MCP adapters can wrap structuredContent more than once. Never consult hidden payloads.
export function toolOutput(event: SessionEvent): unknown {
  if (event.output_state !== 'available') return undefined;
  let value = event.output;
  for (let i = 0; i < 5; i++) {
    const object = record(value);
    if (object.structuredContent !== undefined) { value = object.structuredContent; continue; }
    const content = object.content;
    if (Array.isArray(content) && content.length === 1 && record(content[0]).type === 'text') {
      const body = text(record(content[0]).text);
      try { value = JSON.parse(body); continue; } catch { return body; }
    }
    break;
  }
  return value;
}
const taskActionKeys: Record<string, MessageKey> = {
  task_delegation_create_session: 'chat.taskAction.createSession',
  task_delegation_list_targets: 'chat.taskAction.listTargets',
  task_delegation_list_sessions: 'chat.taskAction.listSessions',
  task_delegation_get_session: 'chat.taskAction.getSession',
  task_delegation_supplement_task: 'chat.taskAction.supplementTask',
  task_delegation_stop_session: 'chat.taskAction.stopSession',
  // Persisted events from before the MCP rename still render as task actions.
  task_delegation_send_message: 'chat.taskAction.supplementTask',
  send_task_detail_link: 'chat.taskAction.sendDetailLink',
  send_task_detail_card: 'chat.taskAction.sendDetailLink',
};
export function isTaskDetailLinkTool(name: string | undefined): boolean { return name === 'send_task_detail_link' || name === 'send_task_detail_card'; }
export function taskAction(event: SessionEvent): string {
  const key = taskActionKeys[event.name || ''];
  return key ? t(key) : '';
}
const toolNameKeys: Record<string, MessageKey> = {
  read: 'chat.tool.name.read',
  write: 'chat.tool.name.write',
  edit: 'chat.tool.name.edit',
  ls: 'chat.tool.name.ls',
  find: 'chat.tool.name.find',
  grep: 'chat.tool.name.grep',
  bash_start: 'chat.tool.name.bashStart',
  bash_poll: 'chat.tool.name.bashPoll',
  bash_write: 'chat.tool.name.bashWrite',
  bash_stop: 'chat.tool.name.bashStop',
  bash_list: 'chat.tool.name.bashList',
  save_artifact_to_task_card: 'chat.tool.name.saveArtifact',
  save_artifact: 'chat.tool.name.saveArtifact',
  artifact_publish: 'chat.tool.name.saveArtifact',
  reply_with_files: 'chat.tool.name.replyWithFiles',
  reply_attach_files: 'chat.tool.name.replyWithFiles',
  read_task_artifact: 'chat.tool.name.readTaskArtifact',
  submit_task_result: 'chat.tool.name.submitTaskResult',
  update_task_progress: 'chat.tool.name.updateTaskProgress',
  start_sub_session: 'chat.tool.name.startSubSession',
  inspect_sub_session: 'chat.tool.name.inspectSubSession',
};
export function toolName(event: SessionEvent): string {
  const action = taskAction(event);
  if (action) return action;
  const name = event.name?.split('__').at(-1) || '';
  const key = toolNameKeys[name];
  return key ? t(key) : name || t('chat.tool.name.fallback');
}
export function toolFailed(event: SessionEvent): boolean {
  if (event.output_state === 'available') {
    let value = event.output;
    for (let i = 0; i < 5; i++) {
      const wrapper = record(value);
      if (wrapper.isError === true || wrapper.error) return true;
      if (wrapper.structuredContent === undefined) break;
      value = wrapper.structuredContent;
    }
  }
  const output = record(toolOutput(event));
  return event.status === 'failed' || !!event.error || output.isError === true || !!output.error || (typeof output.exit_code === 'number' && output.exit_code !== 0);
}
export type ToolStatusKind =
  | 'failed'
  | 'session'
  | 'ended'
  | 'triggered'
  | 'accepted'
  | 'queued_delivery'
  | 'sent'
  | 'already_sent'
  | 'not_sent'
  | 'delivery_unconfirmed'
  | 'background_running'
  | 'succeeded';
const linkDeliveryKinds: Record<string, ToolStatusKind> = {
  queued: 'queued_delivery',
  sent: 'sent',
  already_sent: 'already_sent',
  not_sent: 'not_sent',
  delivery_unconfirmed: 'delivery_unconfirmed',
};
const toolStatusKeys: Record<Exclude<ToolStatusKind, 'session'>, MessageKey> = {
  failed: 'chat.tool.status.failed',
  ended: 'chat.tool.status.ended',
  triggered: 'chat.tool.status.triggered',
  accepted: 'chat.tool.status.accepted',
  queued_delivery: 'chat.tool.status.queuedDelivery',
  sent: 'chat.tool.status.sent',
  already_sent: 'chat.tool.status.alreadySent',
  not_sent: 'chat.tool.status.notSent',
  delivery_unconfirmed: 'chat.tool.status.deliveryUnconfirmed',
  background_running: 'chat.tool.status.backgroundRunning',
  succeeded: 'chat.tool.status.succeeded',
};
export function toolStatusKind(event: SessionEvent): ToolStatusKind {
  if (toolFailed(event)) return 'failed';
  if (event.status !== 'completed') return 'session';
  if (event.output_state !== 'available') return 'ended';
  const output = record(toolOutput(event));
  if (event.name === 'task_delegation_create_session') return output.accepted === true || text(output.session_id) ? 'triggered' : 'ended';
  if (['task_delegation_supplement_task', 'task_delegation_send_message', 'task_delegation_stop_session'].includes(event.name || '')) return 'accepted';
  if (isTaskDetailLinkTool(event.name)) {
    return linkDeliveryKinds[text(output.status)] ?? 'ended';
  }
  if (output.state === 'running') return 'background_running';
  return 'succeeded';
}
export function toolStatus(event: SessionEvent): string {
  const kind = toolStatusKind(event);
  return kind === 'session' ? sessionStatus(event.status) : t(toolStatusKeys[kind]);
}
export function toolTarget(event: SessionEvent): string {
  if (event.input_state !== 'available') return '';
  const input = record(event.input);
  return text(input.title) || text(input.path) || text(input.file_path) || text(input.command).split('\n')[0] || text(input.pattern);
}
export function duration(event: SessionEvent): string {
  const start = Date.parse(text(event.started_at)), end = Date.parse(text(event.finished_at));
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return '';
  const ms = end - start;
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}
export function jsonText(value: unknown): string { return typeof value === 'string' ? value : JSON.stringify(value, null, 2) ?? ''; }
export function outputText(event: SessionEvent): string {
  const output = toolOutput(event), object = record(output);
  if (Array.isArray(object.chunks)) return object.chunks.map(c => `${record(c).stream === 'stderr' ? '[stderr] ' : ''}${text(record(c).text)}`).join('');
  if (Array.isArray(object.content)) return object.content.filter(c => record(c).type === 'text').map(c => text(record(c).text)).join('\n');
  return jsonText(output);
}
// A business task ID is not a Session ID. Use the origin-documented namespace
// so a stale event cannot accidentally navigate to a different resource.
export type TaskNavigationTarget = { kind: 'task' | 'session'; id: string };
export function subSessionHandoff(event: SessionEvent) {
  const source = record(event.source);
  const delegated = event.name === 'mcp__task_delegation__start_sub_session' ||
    event.name === 'start_sub_session' && source.kind === 'mcp' && source.name === 'task_delegation';
  if (!delegated || event.type !== 'agent.tool_result' || event.status !== 'completed' || toolFailed(event)) return;
  const receipt = record(toolOutput(event));
  if (!(receipt.accepted === true || receipt.already_started === true)) return;
  const session = text(receipt.sub_session_id), task = text(receipt.task_id);
  if (session && task) return { session, task };
}
function taskNavigationTarget(value: Record<string, unknown>, input: Record<string, unknown> = {}): TaskNavigationTarget | null {
  const task = text(value.task_id) || text(input.task_id);
  if (task) return { kind: 'task', id: task };
  const session = text(value.session_id) || text(input.session_id);
  return session ? { kind: 'session', id: session } : null;
}
export function toolTaskTarget(event: SessionEvent): TaskNavigationTarget | null {
  if (!taskAction(event) || toolFailed(event)) return null;
  return taskNavigationTarget(record(toolOutput(event)), event.input_state === 'available' ? record(event.input) : {});
}
export function taskReport(event: SessionEvent) {
  if (event.source_kind !== 'task_report') return null;
  const body = eventText(event);
  try {
    const start = body.indexOf('{');
    if (start < 0) return null;
    const value = record(JSON.parse(body.slice(start)));
    const task = taskNavigationTarget(value);
    if (typeof value.result !== 'string' || typeof value.outcome !== 'string' || !task) return null;
    const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
    const media = (type: string) => task.kind === 'task' && uuid.test(task.id) && Array.isArray(value.artifact_candidates)
      ? value.artifact_candidates.map(record)
          .filter(a => a.media_type === type && uuid.test(text(a.artifact_id)))
          .map(a => ({
            id: text(a.artifact_id), name: text(a.name) || (type === 'image/png' ? t('chat.artifact.defaultImage') : t('chat.artifact.defaultVideo')),
            size: typeof a.size_bytes === 'number' && Number.isSafeInteger(a.size_bytes) && a.size_bytes >= 0 ? a.size_bytes : undefined,
          }))
      : [];
    const files = task.kind==='task' && uuid.test(task.id) && Array.isArray(value.artifact_candidates)
      ? value.artifact_candidates.map(record).filter(a=>uuid.test(text(a.artifact_id)) && typeof a.media_type==='string' && !['image/png','video/mp4'].includes(a.media_type))
          .map(a=>({artifact_id:text(a.artifact_id),name:text(a.name)||t('chat.artifact.defaultFile'),size_bytes:typeof a.size_bytes==='number'?a.size_bytes:0,media_type:text(a.media_type),version:text(a.version),session_id:''}))
      : [];
    return { task,files, images: media('image/png'), videos: media('video/mp4'), turnID: text(value.turn_id), outcome: value.outcome, result: value.result, unknown: value.has_unknown_tool_results === true, background: typeof value.background_process_count === 'number' ? value.background_process_count : null, queued: typeof value.queued_input_count === 'number' ? value.queued_input_count : 0 };
  } catch { return null; }
}
export type SessionTaskReport = NonNullable<ReturnType<typeof taskReport>>;

export function clockTime(value: string, seconds = false): string {
  return formatTime(value, { hour: '2-digit', minute: '2-digit', ...(seconds ? { second: '2-digit' } : {}), hour12: false });
}

// Only fold replies whose input and turn identities both match. A new input,
// tool call or unrelated reply ends the group, preserving conversation order.
export function presentationRows(events: SessionEvent[]): { event: SessionEvent; replies: SessionEvent[] }[] {
  const rows: { event: SessionEvent; replies: SessionEvent[] }[] = [];
  let current: { event: SessionEvent; replies: SessionEvent[] } | undefined;
  for (const event of events) {
    const matches = current && event.input_id && event.turn_id && event.input_id === current.event.input_id && event.turn_id === current.event.turn_id;
    if (matches && event.type === 'agent.message' && eventText(event)) { current!.replies.push(event); continue; }
    if (event.type !== 'turn.updated' || !matches) current = undefined;
    const row = { event, replies: [] as SessionEvent[] };
    rows.push(row);
    if (taskReport(event)) current = row;
  }
  return rows;
}
