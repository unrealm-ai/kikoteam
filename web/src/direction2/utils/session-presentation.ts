import type { SessionEvent } from '../api/manager';
import type { TaskRecord } from '../api/tasks';

export const videoStates: Record<string, string> = {
  submitting: '正在提交', queued: '已排队', in_progress: '生成中', saving: '正在保存',
  ready: '已保存', failed: '生成失败', pending_review: '待核对',
};

// The persisted runtime space of a chat handoff is not a product-level
// task space. Only an explicitly projected trigger card can show it.
export function triggerCardSpace(task?: TaskRecord | null): string | undefined {
  return task?.card && task.source.kind === 'trigger' ? task.task_space_id || undefined : undefined;
}

export function taskOriginLabel(task: TaskRecord): string {
  if (task.source.kind === 'trigger') return '由触发器发起';
  if (task.source.kind === 'chat_delegation' || task.source.chat_session_id) return '由主对话触发';
  return task.card ? '独立任务卡' : '独立任务';
}

const cardStates = { working: '办理中', awaiting_files: '等待文件', review: '待你验收', delivered: '已交付', stopped: '已取消' };
export function taskCardState(task: TaskRecord) {
  const { execution, latest_turn: turn, reported_progress: progress } = task;
  const pending = execution.required_actions?.[0];
  let state = execution.state;
  if (task.lifecycle === 'archived') state = 'archived';
  else if (task.planning_state === 'planned') state = 'planned';
  else if (task.planning_state === 'canceled') state = 'todo_canceled';
  else if (task.card?.waiting_confirmation && state !== 'stopping') {
    return { label: '等待确认', state: 'waiting_confirmation', showProgress: !!progress, message: '这张任务卡将在收到答复后继续。' };
  }
  else if (pending && state !== 'stopping') state = 'waiting_confirmation';
  else if (state === 'idle') {
    state = execution.background_process_count ? 'background_active' : turn?.status || 'idle';
    if (turn?.has_unknown_tool_results) state = 'unknown';
  }

  if (task.card && state === 'blocked' && execution.block_reason?.startsWith('handoff_')) {
    return { label: '执行受阻', state, showProgress: !!progress, message: sessionStatus(execution.block_reason) };
  }
  if (task.card && !pending && !['archived', 'planned', 'todo_canceled', 'stopping'].includes(state)) {
    const card = task.card;
    const executionNeedsAttention = ['blocked', 'failed', 'stopping', 'stopped', 'interrupted', 'unknown', 'archived', 'canceled', 'rejected'].includes(state);
    if (card.state !== 'working' || !executionNeedsAttention && !task.video_generation_status) {
      return { label: cardStates[card.state], state: card.state, showProgress: !!progress, message: card.result || progress?.summary || '' };
    }
  }

  let label = taskPhases[state] || sessionStatus(state);
  let message = '';
  if (state === 'waiting_confirmation') {
    if (pending?.type === 'work_item') label = '等待事项处理';
    message = pending?.message || '';
  } else if (state === 'completed') label = '本轮已完成';
  else if (state === 'blocked' && execution.block_reason) message = sessionStatus(execution.block_reason);

  const showProgress = !!progress && progress.turn_id === (execution.active_turn_id || turn?.id)
    && ['running', 'completed', 'background_active'].includes(state);
  if (state === 'running' && !showProgress) message = '任务已开始，等待步骤更新。';
  if (task.video_generation_status && videoStates[task.video_generation_status] && ['running', 'queued', 'completed', 'background_active', 'idle'].includes(state)) {
    return { label: '视频' + videoStates[task.video_generation_status], state: 'video_generation', showProgress, message: '' };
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

export const taskPhases: Record<string, string> = {
  planned: '待办：尚未启动',
  todo_canceled: '待办已取消（未执行）',
  queued: '排队中',
  preparing_environment: '环境准备中',
  running: '执行中',
  background_active: '后台步骤仍在执行',
  preparing_confirmation: '正在准备人工确认',
  waiting_confirmation: '等待人工确认',
  waiting_for_confirmation: '等待人工确认',
  waiting_resume: '已收到答复，等待继续执行',
  waiting_handoff: '已交接，等待处理结果',
  waiting_for_handoff: '已交接，等待处理结果',
  waiting_acceptance: '已提交成果，等待原任务验收',
  handoff_failed: '交接处理失败',
  completed: '已完成',
  success: '已完成',
  failed: '失败',
  stopping: '正在停止',
  stopped: '已停止',
  canceled: '已取消',
  cancelled: '已取消',
  interrupted: '执行中断',
  archived: '已归档',
  blocked: '执行受阻',
  idle: '当前无执行轮次',
  waiting_for_action: '等待处理',
  rejected: '未能开始执行',
  engine_recovery_pending: '正在恢复执行环境，等待旧引擎交还执行权',
  unknown: '状态暂未确认',
};

export function taskPhaseLabel(phase?: string): string {
  return taskPhases[phase || ''] || '状态暂未确认';
}

export function sessionStatus(value?: string): string {
  return ({ handoff_task_cards_unavailable: '接手员工暂时无法使用任务卡工具',
    handoff_runtime_unavailable: '接手员工的模型或执行环境暂不可用',
    handoff_execution_failed: '接手员工本轮未能完成',
    engine_recovery_pending: '正在恢复执行环境，等待旧引擎交还执行权', awaiting_confirmation: '等待用户确认', card_working: '尚未提交', card_awaiting_files: '等待文件', card_review: '待验收', card_stopped: '任务已停止', card_superseded: '版本已更新', queued: '已排队', started: '处理中', processed: '已处理', canceled: '已取消', rejected: '已拒绝', running: '运行中', stopping: '正在停止', stopped: '已停止', waiting_for_action: '等待确认或交接', waiting_for_confirmation: '等待确认', waiting_for_handoff: '等待交接结果', input_applied: '执行轮已接收', completed: '本轮完成', failed: '失败', interrupted: '已中断', idle: '等待输入', blocked: '受阻', unknown: '结果未知', active: '可继续', planned: '待办', todo_canceled: '待办已取消', background_active: '后台仍在运行', archived: '已归档' } as Record<string, string>)[value || ''] || value || '等待状态';
}
export function availability(value?: string): string {
  return ({ pending: '尚未提供', unavailable: '暂不可用', forbidden: '无权查看', redacted: '内容已隐藏', omitted: '内容未提供', truncated: '内容过大，未完整提供' } as Record<string, string>)[value || ''] || '暂不可用';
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
const taskActions: Record<string, string> = {
  task_delegation_create_session: '触发任务', task_delegation_list_targets: '查看可用员工',
  task_delegation_list_sessions: '查看任务列表', task_delegation_get_session: '查看任务进展',
  task_delegation_supplement_task: '补充任务要求', task_delegation_stop_session: '停止任务',
  // Persisted events from before the MCP rename still render as task actions.
  task_delegation_send_message: '补充任务要求',
  send_task_detail_link: '发送任务详情链接', send_task_detail_card: '发送任务详情链接',
};
export function isTaskDetailLinkTool(name: string | undefined): boolean { return name === 'send_task_detail_link' || name === 'send_task_detail_card'; }
export function taskAction(event: SessionEvent): string { return taskActions[event.name || ''] || ''; }
export function toolName(event: SessionEvent): string {
  const name = event.name?.split('__').at(-1) || '';
  return taskAction(event) || ({ read: '读取文件', write: '写入文件', edit: '编辑文件', ls: '浏览目录', find: '查找文件', grep: '搜索内容', bash_start: '执行命令', bash_poll: '查看命令输出', bash_write: '输入命令内容', bash_stop: '停止命令', bash_list: '查看后台进程', save_artifact_to_task_card:'保存产物', save_artifact:'保存产物', artifact_publish:'保存产物', reply_with_files:'附送文件', reply_attach_files:'附送文件', read_task_artifact:'读取交付版本', submit_task_result:'提交交付', update_task_progress:'更新步骤', start_sub_session:'交接给子会话', inspect_sub_session:'查看执行实况' } as Record<string, string>)[name] || name || '工具调用';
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
export function toolStatus(event: SessionEvent): string {
  if (toolFailed(event)) return '执行失败';
  if (event.status !== 'completed') return sessionStatus(event.status);
  if (event.output_state !== 'available') return '调用结束';
  const output = record(toolOutput(event));
  if (event.name === 'task_delegation_create_session') return output.accepted === true || text(output.session_id) ? '已触发' : '调用结束';
  if (['task_delegation_supplement_task', 'task_delegation_send_message', 'task_delegation_stop_session'].includes(event.name || '')) return '已受理';
  if (isTaskDetailLinkTool(event.name)) {
    return ({ queued: '已提交投递', sent: '已发送', already_sent: '此前已发送', not_sent: '未发送', delivery_unconfirmed: '送达待核对' } as Record<string, string>)[text(output.status)] || '调用结束';
  }
  if (output.state === 'running') return '后台运行中';
  return '执行成功';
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
            id: text(a.artifact_id), name: text(a.name) || (type === 'image/png' ? '生成图片' : '生成视频'),
            size: typeof a.size_bytes === 'number' && Number.isSafeInteger(a.size_bytes) && a.size_bytes >= 0 ? a.size_bytes : undefined,
          }))
      : [];
    const files = task.kind==='task' && uuid.test(task.id) && Array.isArray(value.artifact_candidates)
      ? value.artifact_candidates.map(record).filter(a=>uuid.test(text(a.artifact_id)) && typeof a.media_type==='string' && !['image/png','video/mp4'].includes(a.media_type))
          .map(a=>({artifact_id:text(a.artifact_id),name:text(a.name)||'文件',size_bytes:typeof a.size_bytes==='number'?a.size_bytes:0,media_type:text(a.media_type),version:text(a.version),session_id:''}))
      : [];
    return { task,files, images: media('image/png'), videos: media('video/mp4'), turnID: text(value.turn_id), outcome: value.outcome, result: value.result, unknown: value.has_unknown_tool_results === true, background: typeof value.background_process_count === 'number' ? value.background_process_count : null, queued: typeof value.queued_input_count === 'number' ? value.queued_input_count : 0 };
  } catch { return null; }
}
export type SessionTaskReport = NonNullable<ReturnType<typeof taskReport>>;

export function clockTime(value: string, seconds = false): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', ...(seconds ? {second:'2-digit'} : {}), hour12: false });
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
