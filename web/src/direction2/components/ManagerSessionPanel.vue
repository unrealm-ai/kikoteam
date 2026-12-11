<script setup lang="ts">
import ConversationControlIcon from './ConversationControlIcon.vue';
import { computed, nextTick, onUnmounted, ref, toRef, watch } from 'vue';
import { NButton, NInput, NSkeleton } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { managerApi, type SessionEvent } from '../api/manager';
import type { PublicTaskDetailFlow } from '../composables/usePublicTaskDetail';
import type { TaskArtifact } from '../api/public-task';
import { useSessionEvents } from '../composables/useSessionEvents';
import {downloadProjectFile,getChatAttachment,type ProjectAttachment,type SessionAttachment} from '../api/project-files';
import TaskCard from './TaskCard.vue';
import PublishedArtifacts from './PublishedArtifacts.vue';
import type { CardFocus } from '../api/tasks';
import SessionMarkdown from './SessionMarkdown.vue';
import SessionToolCall from './SessionToolCall.vue';
import SubSessionActivity from './SubSessionActivity.vue';
import { subSessionHandoff } from '../utils/session-presentation';
import TaskStepProgress from './TaskStepProgress.vue';
import type { TaskRecord, ReportedProgress } from '../api/tasks';
import SessionTaskReport from './SessionTaskReport.vue';
import D2EmployeeAvatar from './D2EmployeeAvatar.vue';
import { copyText } from '../utils/clipboard';
import { useI18n, type MessageKey } from '../i18n';
import { clockTime, eventText, presentationRows, sessionStatus as status, taskReport, toolFailed, toolTaskTarget, type TaskNavigationTarget } from '../utils/session-presentation';
import { classifyArtifact, formatArtifactSize } from '../utils/artifact-preview';
const { t } = useI18n();
const props = withDefaults(defineProps<{ workspace: string; sessionId: string; dockedTasks?: boolean; attachmentPaths?:string[]; attachmentIds?:string[]; attachmentPending?:boolean; attachmentLookup?:boolean; uploadedAttachments?:Record<string, ProjectAttachment>; title: string; subtitle?: string | undefined; agentAvatar?: string | undefined; assistantAvatar?: boolean | undefined; assistantAvatarBusy?: boolean | undefined; agentId?: string | undefined; task?: boolean; taskCenter?: boolean; stopDisabled?: boolean; hideStop?: boolean; readOnly?: boolean; tasks?: TaskRecord[]; initialProgress?: ReportedProgress | null | undefined; turnId?: string | undefined; embedded?: boolean; publicDetail?: PublicTaskDetailFlow | undefined; artifacts?: TaskArtifact[] | undefined; initialInputText?: string | undefined; initialInputTime?: string | undefined; selectedArtifactId?: string | undefined }>(), { assistantAvatarBusy: undefined });
const emit = defineEmits<{ openActivity: [task: string]; cardCreated: [id: string]; assistantModelRequired: []; taskTargets: [targets: TaskNavigationTarget[]]; changed: []; sent: []; stopped: []; sending:[busy:boolean]; report:[]; close: []; openTask: [target: TaskNavigationTarget, turn?: string]; selectArtifact: [file: TaskArtifact]; downloadArtifact: [file: TaskArtifact] }>();
const flow = useSessionEvents(toRef(props, 'workspace'), toRef(props, 'sessionId'), event => {
  if (props.dockedTasks && event.type === 'task.card_created' && event.task_id) emit('cardCreated', event.task_id);
  emit('changed');
}, toRef(props, 'turnId'));
const { session } = flow;
const loading = computed(() => props.publicDetail?.loading.value ?? flow.loading.value);
const loadingOlder = computed(() => props.publicDetail?.loadingOlder.value ?? flow.loadingOlder.value);
const olderCursor = computed(() => props.publicDetail ? props.publicDetail.olderCursor.value : flow.olderCursor.value);
const error = computed(() => props.publicDetail?.executionError.value ?? flow.error.value);
const connection = computed(() => props.publicDetail?.connection.value ?? flow.connection.value);
const shared = computed(() => props.publicDetail?.task.value);
const rows = computed(() => props.publicDetail?.rows.value ?? flow.rows.value);
const currentProgress = computed(() => {
  const execution = session.value?.execution;
  if (!props.task || props.publicDetail || execution?.state !== 'running' || execution.required_actions?.length) return null;
  const initial = props.initialProgress?.turn_id === execution.active_turn_id ? props.initialProgress : null;
  // The HTTP snapshot can be newer than the first history page, or older than a live event.
  for (let i = flow.events.value.length - 1; i >= 0; i--) {
    const event = flow.events.value[i]!;
    if (initial && BigInt(event.seq) <= BigInt(initial.seq)) break;
    if (event.type === 'task.progress_updated' && event.turn_id === execution.active_turn_id) return event as unknown as ReportedProgress;
  }
  return initial;
});
const scroll = ref<HTMLElement | null>(null);
const stickToBottom = ref(true);
const isScrolled = ref(false);
const initialBottomPending = ref(true);
type HistoryAnchor = { key: string; offset: number };
let prepend: { anchor: HistoryAnchor | undefined } | undefined;
const messageKey = (row: SessionEvent) => row.action ? `action:${row.action.request_id}`
  : row.message_id ? `message:${row.message_id}`
  : row.tool_use_id ? `tool:${row.tool_use_id}`
  : row.type === 'turn.updated' && row.turn_id ? `turn:${row.turn_id}`
  : `event:${row.seq}`;

function visibleHistoryAnchor(el: HTMLElement | null): HistoryAnchor | undefined {
  if (!el || !el.clientHeight) return;
  const viewport = el.getBoundingClientRect();
  for (const node of el.querySelectorAll<HTMLElement>('[data-history-key]')) {
    const bounds = node.getBoundingClientRect();
    if (bounds.bottom > viewport.top && bounds.top < viewport.bottom && node.dataset.historyKey) {
      return { key: node.dataset.historyKey, offset: bounds.top - viewport.top };
    }
  }
}
let lastScrollTop = 0;

function resetScrollState() {
  stickToBottom.value = true;
  isScrolled.value = false;
  initialBottomPending.value = true;
  prepend = undefined;
  lastScrollTop = 0;
}

function jumpToBottom() {
  const el = scroll.value;
  if (!el) return;
  stickToBottom.value = true;
  if (typeof el.scrollTo === 'function') {
    el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
  } else {
    el.scrollTop = el.scrollHeight;
  }
}

function reload() {
  resetScrollState();
  return props.publicDetail ? props.publicDetail.load() : flow.reload();
}
const writable = computed(() => !props.publicDetail || shared.value?.permission === 'write');
const canCompose = computed(() => writable.value && !props.readOnly && (props.publicDetail ? !!(shared.value?.can_append || shared.value?.can_continue) : !!session.value?.accepts_input));
const continuing = computed(() => Boolean(shared.value?.can_continue));
const held = computed(() => props.publicDetail
  ? ['waiting_for_action', 'waiting_for_confirmation', 'waiting_for_handoff'].includes(shared.value?.status || '')
  : !!(props.task && session.value?.execution.required_actions?.some(action => ['human_confirmation', 'work_item'].includes(action.type))));

type ActionErrorState = { key: MessageKey } | { raw: string } | null;
type DownloadErrorState =
  | { key: MessageKey }
  | { name: string; reason: string }
  | { name: string; reasonKey: MessageKey }
  | null;
const text = ref(''), submitting = ref(false), actionErrorState = ref<ActionErrorState>(null), noticeKey = ref<MessageKey | ''>(''), controlBusy = ref(false);
const actionError = computed(() => !actionErrorState.value ? '' : 'key' in actionErrorState.value ? t(actionErrorState.value.key) : actionErrorState.value.raw);
const notice = computed(() => noticeKey.value ? t(noticeKey.value) : '');
const copiedKey = ref('');
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;
async function copyMessageText(row: SessionEvent) {
  const content = eventText(row);
  if (!content) return;
  try {
    await copyText(content);
    const key = messageKey(row);
    copiedKey.value = key;
    if (copyResetTimer) clearTimeout(copyResetTimer);
    copyResetTimer = setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = '';
    }, 1600);
  } catch {
    // ignore clipboard refusal
  }
}
function prefillTrial(){if(typeof sessionStorage==='undefined'||typeof location==='undefined')return;const agent=new URLSearchParams(location.hash.slice(1)).get('emp');if(!agent)return;const key='kiko:template-trial:'+props.workspace+':'+agent;const draft=sessionStorage.getItem(key);if(draft){text.value=draft;sessionStorage.removeItem(key)}}
if (!props.taskCenter && !props.publicDetail) prefillTrial();
const stopLabel = computed(() => props.task ? t('chat.session.stopTask') : t('chat.session.stopChat'));
const downloadErrorState = ref<DownloadErrorState>(null);
const downloadError = computed(() => {
  const err = downloadErrorState.value;
  if (!err) return '';
  if ('key' in err) return t(err.key);
  const reason = 'reasonKey' in err ? t(err.reasonKey) : err.reason;
  return t('chat.session.error.fileUnavailableWithName', { name: err.name, reason });
});
const artifactBusy = ref('');
const effectiveArtifacts = computed(() => props.artifacts?.length ? props.artifacts : shared.value?.artifacts || []);
const hasUserMessage = computed(() => messages.value.some(({ event }) => isUser(event)));
async function triggerArtifactDownload(file: TaskArtifact) {
  if (!props.publicDetail) {
    emit('downloadArtifact', file);
    return;
  }
  if (artifactBusy.value) return;
  artifactBusy.value = file.id; downloadErrorState.value = null;
  try { await props.publicDetail.download(file); }
  catch { downloadErrorState.value = { key: 'chat.session.error.artifactUnavailable' }; }
  finally { artifactBusy.value = ''; }
}
const refreshedAttachments = ref<Record<string, SessionAttachment>>({});
const readingAttachments = ref(new Set<string>());
let downloads = new AbortController();
watch(() => [props.workspace, props.sessionId], () => {
  resetScrollState();
  downloads.abort(); downloads = new AbortController(); downloadErrorState.value = null;
  refreshedAttachments.value = {}; readingAttachments.value = new Set();
});
onUnmounted(() => {
  downloads.abort();
  if (copyResetTimer) clearTimeout(copyResetTimer);
});
function liveAttachment(file: SessionAttachment): SessionAttachment {
  if (!file.id || file.status === 'failed') return file;
  const uploaded = props.uploadedAttachments?.[file.id];
  return uploaded ? { ...uploaded, id:file.id, status:'ready' } : refreshedAttachments.value[file.id] ?? file;
}
async function downloadAttachment(file: SessionAttachment) {
  const conversation = session.value?.conversation_id, signal = downloads.signal;
  if (!conversation || file.id && readingAttachments.value.has(file.id)) return;
  downloadErrorState.value = null;
  try {
    let current = liveAttachment(file);
    if (!current.path && file.id && props.attachmentLookup && current.status !== 'failed') {
      readingAttachments.value.add(file.id);
      const state = await getChatAttachment(props.workspace, conversation, file.id, signal);
      if (signal.aborted) return;
      refreshedAttachments.value[file.id] = state;
      current = state;
    }
    if (current.path && (!current.status || current.status === 'ready')) await downloadProjectFile(props.workspace, conversation, current.path, signal);
  }
  catch (e) {
    if (!signal.aborted) {
      downloadErrorState.value = e instanceof Error
        ? { name: file.name, reason: e.message }
        : { name: file.name, reasonKey: 'chat.session.error.fileUnavailable' };
    }
  }
  finally { if (!signal.aborted && file.id) readingAttachments.value.delete(file.id); }
}
watch(()=>rows.value.filter(e=>e.source_kind==='task_report').at(-1)?.seq,seq=>{if(seq)emit('report');});
const focus = ref<{title: string | undefined; fallbackKey: MessageKey; target: CardFocus} | null>(null);
function selectFocus(title: string | undefined, fallbackKey: MessageKey, target: CardFocus) {
  focus.value = {title, fallbackKey, target};
  pending = null;
  nextTick(() => composer.value?.focus());
}
function revise(task: TaskRecord, file?: string) {
  selectFocus(task.title || undefined, 'chat.session.defaultTaskTitle', {task_id:task.task_id,...(file ? {artifact_id:file} : {})});
}
defineExpose({revise});
const composer = ref<InstanceType<typeof NInput> | null>(null);
async function showOrigin(taskID: string) {
  if (props.dockedTasks) { emit('openTask',{kind:'task',id:taskID}); return; }
  const sessionID=props.sessionId;
  const find=()=>scroll.value?.querySelector('[data-task-card="'+CSS.escape(taskID)+'"]');
  let anchor=find();
  while (!anchor && olderCursor.value && !loadingOlder.value && props.sessionId===sessionID) {
    const cursor=olderCursor.value;
    await older();
    if (cursor===olderCursor.value) break;
    anchor=find();
  }
  if (props.sessionId!==sessionID) return;
  if (anchor) anchor.scrollIntoView({block:'center',behavior:'smooth'});
  else emit('openTask',{kind:'task',id:taskID});
}
let pending: { paths:string[]; ids:string[]; text: string; key: string; focus?: CardFocus } | null = null;
const sendLabel = computed(() => continuing.value ? t('chat.session.send.continue') : actionError.value && pending ? t('chat.session.send.retry') : t('common.action.send'));
watch(() => props.sessionId, () => { text.value = ''; focus.value=null; pending = null; actionErrorState.value = null; noticeKey.value = ''; });
const cardOperations = new Set(['task_card_supplement', 'revise_task', 'submit_task_result', 'start_sub_session', 'send_to_sub_session', 'stop_sub_session']);
const cardQueries = new Set(['get_task', 'list_tasks', 'inspect_sub_session']);
const handoffs = computed(() => {
  const receipts = new Map<string, { session: string; task: string }>();
  const seen = new Set<string>();
  for (const row of rows.value) {
    const receipt = subSessionHandoff(row);
    if (receipt && !seen.has(receipt.session)) {
      seen.add(receipt.session);
      receipts.set(row.seq, receipt);
    }
  }
  return receipts;
});
const messages = computed(() => {
  const pending = new Set(session.value?.execution.required_actions?.map(action => action.request_id));
  const trackedTurns = new Set<string>();
  if (props.dockedTasks) {
    for (const event of rows.value) {
      if (!event.turn_id) continue;
      const name = event.name?.split('__').at(-1) || '';
      const input = event.input_state === 'available' ? event.input : null;
      const savesToCard = (name === 'save_artifact_to_task_card' || name === 'save_artifact' || name === 'artifact_publish') && input && typeof input === 'object' && 'task_id' in input && input.task_id;
      if (event.type === 'task.card_created' || (cardOperations.has(name) && !toolFailed(event)) || savesToCard ||
          (name === 'task_delegation_create_session' && linkedTask(event)?.card)) trackedTurns.add(event.turn_id);
    }
  }
  return presentationRows(rows.value).filter(({event}) => {
    if (event.action && pending.has(event.action.request_id)) return false;
    if (!props.dockedTasks) return true;
    if (handoffs.value.has(event.seq)) return true;
    if (event.tool_use_id && cardQueries.has(event.name?.split('__').at(-1) || '') && !toolFailed(event)) return false;
    if (!event.turn_id || !trackedTurns.has(event.turn_id)) return true;
    if (event.type === 'agent.thinking') return false;
    if (event.tool_use_id) return false;
    return event.type !== 'turn.updated' || !!event.error || !!event.published_artifacts?.length;
  }).map(row => ({ ...row, handoff: props.dockedTasks ? handoffs.value.get(row.event.seq) : undefined }));
});
watch(() => rows.value.flatMap(event=>{
  const cardID = event.type==='task.card_created' ? event.task_id : handoffs.value.get(event.seq)?.task;
  const target: TaskNavigationTarget | null = cardID ? {kind:'task',id:cardID} : toolTaskTarget(event) || taskReport(event)?.task || null;
  return target ? [target] : [];
}), targets=>{if (!props.task && !props.publicDetail) emit('taskTargets', targets)}, {immediate:true});
// A report refers to the turn that produced it. A later queued input must not
// inherit its result, even when both inputs belong to the same task.
const reportedResults = computed(() => {
  const results = new Map<string, NonNullable<ReturnType<typeof taskReport>>>();
  for (const row of rows.value) {
    const report = taskReport(row);
    if (report?.turnID && report.outcome === 'completed' && !report.unknown) {
      results.set(report.turnID, report);
    }
  }
  return results;
});
const legacyAnchors=computed(()=>new Set(rows.value.filter(e=>e.name==='task_delegation_create_session').map(e=>linkedTask(e)?.task_id).filter(Boolean)));
function linkedTask(event: SessionEvent) {
  if (event.task_id && (event.type==='task.card_created' || event.source_kind==='video_generation')) return props.tasks?.find(t=>t.task_id===event.task_id);
  const target = taskReport(event)?.task || toolTaskTarget(event);
  return target && props.tasks?.find(task => (target.kind === 'task' ? task.task_id : task.session_id) === target.id);
}
function isUser(event: SessionEvent) { return event.source_kind !== 'task_report' && event.source_kind !== 'work_item_amendment' && (event.type === 'user.message' || event.type === 'input.updated'); }
function senderLabel(row: SessionEvent) {
  if (row.source_kind === 'work_item_amendment') return t('chat.session.sender.workItemAmendment');
  if (row.source_kind === 'work_item_notice' || row.source_kind === 'work_item_assignment' || row.source_kind === 'work_item_result') return t('chat.session.sender.workItemHandoff');
  if (isUser(row)) return props.publicDetail ? t('chat.session.sender.taskInput') : t('chat.session.sender.you');
  if (row.type === 'session.error') return t('chat.session.sender.notice');
  return props.title;
}
function rowBubbleGroup(item: { event: SessionEvent; handoff?: { session: string; task: string } | undefined }): 'user' | 'assistant' | 'other' {
  const row = item.event;
  if (
    item.handoff ||
    row.action ||
    row.type === 'task.card_created' ||
    (linkedTask(row)?.card && (row.source_kind === 'task_report' || row.name === 'task_delegation_create_session' || row.source_kind === 'video_generation')) ||
    (row.source_kind === 'task_report' && legacyAnchors.value.has(linkedTask(row)?.task_id)) ||
    row.tool_use_id ||
    row.source_kind === 'task_report' ||
    row.type === 'turn.updated' ||
    row.type === 'agent.thinking' ||
    row.type === 'session.error'
  ) {
    return 'other';
  }
  if (row.source_kind === 'work_item_amendment' || row.source_kind === 'work_item_notice' || row.source_kind === 'work_item_assignment' || row.source_kind === 'work_item_result') {
    return 'other';
  }
  return isUser(row) ? 'user' : 'assistant';
}
const annotatedMessages = computed(() => {
  const list = messages.value;
  return list.map((item, idx) => {
    const group = rowBubbleGroup(item);
    const prevGroup = idx > 0 ? rowBubbleGroup(list[idx - 1]!) : null;
    const nextGroup = idx < list.length - 1 ? rowBubbleGroup(list[idx + 1]!) : null;
    const continuedPrev = group !== 'other' && prevGroup === group;
    const continuedNext = group !== 'other' && nextGroup === group;
    const isRichAssistant = group === 'assistant' && /```|\n\|.+\||^#{1,4}\s/m.test(eventText(item.event));
    return {
      ...item,
      group,
      continuedPrev,
      continuedNext,
      isRichAssistant,
      isRunStart: group !== 'other' && !continuedPrev,
      isRunEnd: group !== 'other' && !continuedNext,
    };
  });
});
const showAvatarGutter = computed(() => !props.task && !props.embedded && !!props.agentId);
function onEnter(event: KeyboardEvent) { if (event.isComposing || event.keyCode === 229 || continuing.value) return; event.preventDefault(); void send(); }
async function send() {
  if (!canCompose.value || submitting.value || controlBusy.value || props.attachmentPending || (!text.value.trim() && !props.attachmentPaths?.length && !props.attachmentIds?.length)) return;
  if (props.publicDetail) { await sendShared(); return; }
  const w = props.workspace, id = props.sessionId;
  if (!pending || pending.text !== text.value || JSON.stringify(pending.focus)!==JSON.stringify(focus.value?.target) || JSON.stringify(pending.paths)!==JSON.stringify(props.attachmentPaths||[]) || JSON.stringify(pending.ids)!==JSON.stringify(props.attachmentIds||[])) pending = { ...(focus.value ? {focus:focus.value.target} : {}),paths:[...(props.attachmentPaths||[])],ids:[...(props.attachmentIds||[])],text: text.value, key: crypto.randomUUID() };
  const request = pending; submitting.value = true; emit('sending',true); actionErrorState.value = null; noticeKey.value = '';
  try { await managerApi.input(w, id, request.text, request.key, undefined, 'steer',request.paths,request.ids,request.focus); if (id !== props.sessionId || w !== props.workspace) return; text.value = ''; focus.value=null; pending = null; emit('sent'); await flow.refresh(); }
  catch (e) {
    if (id === props.sessionId && w === props.workspace) {
      if (e instanceof D2ApiError && e.code === 'assistant_model_required') emit('assistantModelRequired');
      else actionErrorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.session.error.sendFailed' };
    }
  }
  finally { submitting.value = false;emit('sending',false); }
}
async function sendShared() {
  const adapter = props.publicDetail, snapshot = shared.value;
  if (!adapter || !snapshot) return;
  const restart = continuing.value, content = text.value.trim();
  if (!content || restart && snapshot.stop_version == null) return;
  submitting.value = true; actionErrorState.value = null; noticeKey.value = '';
  try {
    const state = await adapter.mutate(restart ? 'continue' : 'append',
      restart ? { text: content, stop_version: snapshot.stop_version } : { text: content, delivery_mode: 'steer' });
    text.value = '';
    noticeKey.value = restart
      ? 'chat.session.notice.restartAccepted'
      : state === 'admitted'
        ? 'chat.session.notice.admitted'
        : state === 'queued'
          ? 'chat.session.notice.queued'
          : 'chat.session.notice.submitted';
  } catch (e) { actionErrorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.session.error.submitFailed' }; }
  finally { submitting.value = false; }
}

const answering = ref('');
async function confirm(requestID: string, confirmed: boolean) {
  const id = props.sessionId, w = props.workspace;
  if (answering.value || props.readOnly || props.taskCenter) return;
  answering.value = requestID;
  actionErrorState.value = null;
  try {
    await managerApi.confirm(w, id, requestID, confirmed);
    if (id === props.sessionId && w === props.workspace) noticeKey.value = 'chat.session.notice.answered';
  } catch (e) {
    if (id === props.sessionId && w === props.workspace) actionErrorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.session.error.answerFailed' };
  } finally {
    answering.value = '';
    if (id === props.sessionId && w === props.workspace) await flow.refresh();
  }
}
const stopUnavailable = computed(() => !writable.value || !!props.turnId || controlBusy.value || submitting.value || held.value || (props.publicDetail ? !shared.value?.can_stop : props.stopDisabled || !session.value || session.value.lifecycle === 'archived'));
const isActiveExecution = computed(() => ['running', 'queued', 'stopping'].includes(session.value?.execution.state || ''));
const assistantWorking = computed(() => props.assistantAvatarBusy === undefined ? undefined :
  props.assistantAvatarBusy || ['running', 'stopping'].includes(session.value?.execution.state || ''));
async function stop() {
  if (stopUnavailable.value) return;
  const id = props.sessionId, w = props.workspace; controlBusy.value = true; actionErrorState.value = null; noticeKey.value = '';
  try {
    if (props.publicDetail) { await props.publicDetail.mutate('stop', {}); noticeKey.value = 'chat.session.notice.stopAccepted'; return; }
    await managerApi.stop(w, id); if (id === props.sessionId && w === props.workspace) { noticeKey.value = 'chat.session.notice.stopAccepted'; emit('stopped'); await flow.refresh(); } }
  catch (e) { if (id === props.sessionId && w === props.workspace) actionErrorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.session.error.stopFailed' }; }
  finally { controlBusy.value = false; }
}
function onMessagesScroll() {
  const el = scroll.value;
  if (!el || loading.value || prepend || loadingOlder.value) return;
  initialBottomPending.value = false;
  const currentTop = el.scrollTop;
  isScrolled.value = currentTop > 12;
  const scrolledUp = currentTop < lastScrollTop;
  lastScrollTop = currentTop;
  const distanceFromBottom = el.scrollHeight - currentTop - el.clientHeight;
  stickToBottom.value = distanceFromBottom <= 80;
  if (currentTop <= 60 && olderCursor.value && el.scrollHeight > el.clientHeight && (scrolledUp || !stickToBottom.value)) {
    void older();
  }
}

async function older() {
  if (!olderCursor.value || loadingOlder.value || prepend) return;
  const el = scroll.value;
  const pending = { anchor: visibleHistoryAnchor(el) };
  prepend = pending;
  initialBottomPending.value = false;
  stickToBottom.value = false;
  try {
    await (props.publicDetail ? props.publicDetail.older() : flow.older());
    await nextTick();
    if (prepend !== pending || !el || scroll.value !== el) return;
    const anchor = pending.anchor;
    if (anchor && el.clientHeight) {
      const node = Array.from(el.querySelectorAll<HTMLElement>('[data-history-key]'))
        .find(item => item.dataset.historyKey === anchor.key);
      if (node) {
        // Adjust only the visible row's displacement. Live events below it
        // and any anchoring already applied by the browser are not prepends.
        el.scrollTop += node.getBoundingClientRect().top - el.getBoundingClientRect().top - anchor.offset;
      }
    }
    lastScrollTop = el.scrollTop;
  } finally {
    if (prepend === pending) prepend = undefined;
  }
}

// Only rendered message changes can move the chat viewport. A card/step SSE
// refresh can replace the entire projection while leaving its content intact.
const scrollSignature = computed(() => JSON.stringify(messages.value.map(({event,replies}) => [messageKey(event),event.seq,replies.at(-1)?.seq])));
watch(scrollSignature, async () => {
  if (prepend) {
    // Vue's pre-update watcher sees the old DOM. Capture the reader's
    // current position even if they kept scrolling during the request.
    prepend.anchor = visibleHistoryAnchor(scroll.value) ?? prepend.anchor;
    return;
  }
  if (loadingOlder.value) return;
  const elBefore = scroll.value;
  const firstLoad = initialBottomPending.value && messages.value.length > 0;
  const atBottomBefore = !elBefore || elBefore.scrollHeight === 0 || (elBefore.scrollHeight - elBefore.scrollTop - elBefore.clientHeight <= 80);
  const shouldFollow = firstLoad || (stickToBottom.value && atBottomBefore);
  await nextTick();
  const el = scroll.value;
  if (!el || !el.clientHeight || prepend || loadingOlder.value) return;
  if (shouldFollow && (firstLoad || stickToBottom.value)) {
    el.scrollTop = el.scrollHeight;
    lastScrollTop = el.scrollTop;
    isScrolled.value = el.scrollTop > 12;
    stickToBottom.value = true;
    if (messages.value.length > 0) initialBottomPending.value = false;
  }
}, { immediate: true });
</script>
<template>
  <section class="session-panel" :class="{ 'is-embedded': embedded, 'is-task-panel': task, 'has-floating-chrome': !embedded }" :aria-label="title">
    <header v-if="!embedded" class="unified-session-header" :class="{ 'is-scrolled': isScrolled }">
      <div class="header-leading">
        <slot name="header-prefix" />
      </div>
      <div class="header-center-pill" :class="{ 'is-elevated': isScrolled }" :title="subtitle || (task ? t('chat.session.subtitle.task') : t('chat.session.subtitle.chat'))">
        <D2EmployeeAvatar v-if="!task && agentId" :name="title" :preset="agentAvatar" :identity-key="agentId" :assistant="assistantAvatar" :assistant-busy="assistantWorking" size="xs" />
        <div class="session-heading">
          <div class="session-heading-top">
            <strong>{{ title }}</strong>
            <span class="connection" :class="{ 'is-live': connection === t('common.state.connected'), 'is-working': isActiveExecution }">
              <i :class="{ connected: connection === t('common.state.connected'), working: isActiveExecution }" aria-hidden="true" />
              <span>{{ connection || t('chat.session.connecting') }} · {{ status(session?.execution.state) }}</span>
            </span>
          </div>
          <span v-if="subtitle" class="eyebrow">{{ subtitle }}</span>
        </div>
      </div>
      <div class="header-actions">
        <slot name="header-actions" />
        <NButton v-if="task" size="small" @click="emit('close')">{{ t('chat.session.closeTaskDetail') }}</NButton>
      </div>
    </header>

    <div v-if="session?.execution.block_reason || error || currentProgress" class="session-notices" :class="{ 'below-floating-header': !embedded }">
      <p v-if="session?.execution.block_reason" class="warning">{{ status(session.execution.block_reason) }}</p>
      <div v-if="error" class="error" role="alert">{{ error }} <NButton size="small" @click="reload">{{ t('chat.session.reload') }}</NButton></div>
      <TaskStepProgress v-if="currentProgress" :progress="currentProgress" />
    </div>

    <div class="session-content">
      <div ref="scroll" class="messages" :class="{ 'has-avatar-gutter': showAvatarGutter }" @scroll="onMessagesScroll">
        <div v-if="loading" class="gb-skeleton-wrap">
          <NSkeleton text :repeat="4" />
        </div>
        <div v-if="olderCursor" class="gb-older-wrap">
          <NButton size="small" round secondary class="gb-older-btn" :loading="loadingOlder" @click="older">{{ t('chat.session.loadOlder') }}</NButton>
        </div>

        <article v-if="task && initialInputText && !hasUserMessage && !turnId" class="event user initial-prompt">
          <div class="gb-bubble-stack is-user-stack">
            <strong class="sr-only">{{ publicDetail ? t('chat.session.sender.taskInput') : t('chat.session.sender.you') }}</strong>
            <div class="gb-bubble gb-bubble-user">
              <p class="body">{{ initialInputText }}</p>
            </div>
            <div class="message-meta is-user-meta">
              <time v-if="initialInputTime" :datetime="initialInputTime">{{ clockTime(initialInputTime) }}</time>
            </div>
          </div>
        </article>

        <p v-if="!loading && !rows.length && !initialInputText" class="empty muted">{{ taskCenter || task ? t('chat.session.empty.task') : t('chat.session.empty.chat') }}</p>

        <article
          v-for="{ event: row, replies, handoff, group, continuedPrev, continuedNext, isRichAssistant, isRunStart, isRunEnd } in annotatedMessages"
          :key="messageKey(row)"
          :data-history-key="messageKey(row)"
          :class="[
            'event',
            {
              user: isUser(row),
              'assistant-msg': group === 'assistant',
              'rich-assistant': isRichAssistant,
              'continued-prev': continuedPrev,
              'continued-next': continuedNext,
              'run-start': isRunStart,
              'run-end': isRunEnd,
              tool: !!row.tool_use_id,
              thinking: row.type === 'agent.thinking',
              report: row.source_kind === 'task_report',
              'turn-event': row.type === 'turn.updated',
              'error-event': row.type === 'session.error'
            }
          ]"
        >
          <template v-if="row.action">
            <div class="gb-action-notice">
              <strong>{{ row.action.title }}</strong>
              <p class="body">{{ row.action.message }}</p>
            </div>
          </template>

          <template v-else-if="handoff">
            <div class="handoff-receipt">
              <span aria-hidden="true">↳</span>
              <div><strong>{{ t('chat.session.handoff.started') }}</strong><small>{{ tasks?.find(item => item.task_id === handoff.task)?.title }}</small></div>
              <button type="button" class="card-link" @click="emit('openActivity', handoff.task)">{{ t('chat.session.handoff.viewLive') }}</button>
            </div>
            <SubSessionActivity :key="workspace + handoff.session" :workspace="workspace" :session="handoff.session" compact />
          </template>

          <template v-else-if="row.type === 'task.card_created' && row.task_id">
            <button v-if="dockedTasks" class="card-link" @click="showOrigin(row.task_id)">{{ t('chat.session.card.viewWithTitle', { title: String(row.title || linkedTask(row)?.title || '') }) }}</button>
            <TaskCard v-else-if="linkedTask(row)?.card" :task="linkedTask(row)!" :workspace="workspace" :can-revise="canCompose" @revise="revise(linkedTask(row)!, $event)" @changed="emit('changed')" @details="emit('openTask', { kind: 'task', id: $event || row.task_id! })" />
            <button v-else class="card-link" @click="showOrigin(row.task_id)">{{ row.title || t('chat.tool.viewTask') }}</button>
          </template>

          <button v-else-if="linkedTask(row)?.card && (row.source_kind === 'task_report' || row.name === 'task_delegation_create_session' || row.source_kind === 'video_generation')" class="card-link" @click="showOrigin(linkedTask(row)!.task_id)">{{ t('chat.session.card.linkWithAction', { label: row.source_kind === 'task_report' ? t('chat.session.card.link.report') : row.source_kind === 'video_generation' ? t('chat.session.card.link.video') : t('chat.session.card.link.delegated') }) }}</button>

          <button v-else-if="row.source_kind === 'task_report' && legacyAnchors.has(linkedTask(row)?.task_id)" class="card-link" @click="showOrigin(linkedTask(row)!.task_id)">{{ t('chat.session.card.linkWithAction', { label: t('chat.session.card.link.report') }) }}</button>

          <SessionToolCall
            v-else-if="row.tool_use_id"
            :data-task-card="row.name === 'task_delegation_create_session' ? linkedTask(row)?.task_id : undefined"
            :event="row"
            :task="linkedTask(row) || undefined"
            :reports="reportedResults"
            :workspace="publicDetail ? undefined : workspace"
            :task-title="linkedTask(row)?.title || undefined"
            :can-open-task="!publicDetail && !!toolTaskTarget(row)"
            @open-task="emit('openTask', $event)"
          />

          <SessionTaskReport
            v-else-if="row.source_kind === 'task_report'"
            :workspace="publicDetail ? undefined : workspace"
            :event="row"
            :reply="replies"
            :title="linkedTask(row)?.title || undefined"
            :can-open-task="!publicDetail && !!taskReport(row)?.task"
            @open-task="emit('openTask', $event, taskReport(row)?.turnID)"
          />

          <template v-else-if="row.type === 'turn.updated'">
            <div class="turn-divider"><span class="muted">{{ status(row.status) }}</span></div>
            <p v-if="row.error" class="error">{{ row.error.message }}</p>
          </template>

          <template v-else-if="row.type === 'agent.thinking'">
            <details class="thinking-box">
              <summary>
                <span class="thinking-glyph" aria-hidden="true">
                  <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 8v4l2.5 1.5"/></svg>
                </span>
                <span class="thinking-summary-label">{{ t('chat.session.thinking.summary') }}</span>
                <span class="thinking-badge">{{ t('chat.session.thinking.badge') }}</span>
                <time v-if="row.occurred_at" :datetime="row.occurred_at" class="thinking-time">{{ clockTime(row.occurred_at) }}</time>
                <span class="thinking-chevron" aria-hidden="true">⌄</span>
              </summary>
              <div class="thinking-body">
                <SessionMarkdown :text="eventText(row)" />
              </div>
            </details>
          </template>

          <template v-else-if="isUser(row)">
            <div class="gb-bubble-row is-user-row">
              <button
                v-if="eventText(row)"
                type="button"
                class="gb-msg-copy-btn"
                :aria-label="copiedKey === messageKey(row) ? t('chat.session.copiedMessage') : t('chat.session.copyMessage')"
                :title="copiedKey === messageKey(row) ? t('common.action.copied') : t('common.action.copy')"
                @click="copyMessageText(row)"
              >
                <svg v-if="copiedKey === messageKey(row)" width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 10.5l3.5 3.5 7.5-8" /></svg>
                <svg v-else width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="7" y="7" width="9" height="9" rx="2"/><path d="M13 7V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2"/></svg>
              </button>
              <div class="gb-bubble-stack is-user-stack">
                <strong class="sr-only">{{ senderLabel(row) }}</strong>
                <div v-if="eventText(row)" class="gb-bubble gb-bubble-user" :class="{ 'is-continued-prev': continuedPrev, 'is-continued-next': continuedNext }">
                  <p class="body">{{ eventText(row) }}</p>
                </div>
                <div v-if="row.attachments?.length" class="gb-attachments-strip is-user-attachments">
                  <template v-for="(file, index) in row.attachments" :key="file.id || file.path || index">
                    <button v-if="!publicDetail && liveAttachment(file).status !== 'failed' && (liveAttachment(file).path || file.id && attachmentLookup)" class="attachment-link" :title="liveAttachment(file).path" :disabled="!!file.id && readingAttachments.has(file.id)" @click="downloadAttachment(file)">▤ {{ liveAttachment(file).name }} · {{ liveAttachment(file).path || liveAttachment(file).status === 'ready' ? (file.size_bytes/1024).toFixed(1) + ' KB ↓' : t('chat.session.attachment.preparingClick') }}</button>
                    <span v-else class="attachment-link" role="status">▤ {{ liveAttachment(file).name }} · {{ liveAttachment(file).status === 'failed' ? t('chat.session.attachment.unavailable') : liveAttachment(file).status === 'ready' ? t('chat.session.attachment.ready') : t('chat.draft.preparing') }}</span>
                  </template>
                </div>
                <div v-if="row.occurred_at" class="message-meta is-user-meta">
                  <time :datetime="row.occurred_at">{{ clockTime(row.occurred_at) }}</time>
                </div>
              </div>
            </div>
          </template>

          <template v-else>
            <div class="gb-assistant-row" :class="{ 'with-gutter': showAvatarGutter }">
              <div v-if="showAvatarGutter" class="gb-avatar-gutter">
                <D2EmployeeAvatar v-if="isRunEnd || group !== 'assistant'" :name="title" :preset="agentAvatar" :identity-key="agentId" :assistant="assistantAvatar" size="xs" />
              </div>
              <div class="gb-bubble-stack is-agent-stack">
                <div v-if="isRunStart || group !== 'assistant'" class="message-meta is-agent-meta">
                  <strong>{{ senderLabel(row) }}</strong>
                  <time v-if="row.occurred_at" :datetime="row.occurred_at">{{ clockTime(row.occurred_at) }}</time>
                </div>
                <div class="gb-bubble-row is-agent-row">
                  <div
                    class="gb-bubble gb-bubble-agent"
                    :class="{
                      'is-continued-prev': continuedPrev,
                      'is-continued-next': continuedNext,
                      'is-rich': isRichAssistant,
                      'is-error': row.type === 'session.error'
                    }"
                  >
                    <SessionMarkdown :text="eventText(row)" />
                  </div>
                  <button
                    v-if="eventText(row)"
                    type="button"
                    class="gb-msg-copy-btn"
                    :aria-label="copiedKey === messageKey(row) ? t('chat.session.copiedMessage') : t('chat.session.copyMessage')"
                    :title="copiedKey === messageKey(row) ? t('common.action.copied') : t('common.action.copy')"
                    @click="copyMessageText(row)"
                  >
                    <svg v-if="copiedKey === messageKey(row)" width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 10.5l3.5 3.5 7.5-8" /></svg>
                    <svg v-else width="13" height="13" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="7" y="7" width="9" height="9" rx="2"/><path d="M13 7V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2"/></svg>
                  </button>
                </div>
                <div v-if="row.attachments?.length" class="gb-attachments-strip">
                  <template v-for="(file, index) in row.attachments" :key="file.id || file.path || index">
                    <button v-if="!publicDetail && liveAttachment(file).status !== 'failed' && (liveAttachment(file).path || file.id && attachmentLookup)" class="attachment-link" :title="liveAttachment(file).path" :disabled="!!file.id && readingAttachments.has(file.id)" @click="downloadAttachment(file)">▤ {{ liveAttachment(file).name }} · {{ liveAttachment(file).path || liveAttachment(file).status === 'ready' ? (file.size_bytes/1024).toFixed(1) + ' KB ↓' : t('chat.session.attachment.preparingClick') }}</button>
                    <span v-else class="attachment-link" role="status">▤ {{ liveAttachment(file).name }} · {{ liveAttachment(file).status === 'failed' ? t('chat.session.attachment.unavailable') : liveAttachment(file).status === 'ready' ? t('chat.session.attachment.ready') : t('chat.draft.preparing') }}</span>
                  </template>
                </div>
              </div>
            </div>
          </template>

          <template v-if="row.source_kind === 'task_report' && (linkedTask(row)?.card || legacyAnchors.has(linkedTask(row)?.task_id))">
            <div v-if="replies.length" class="gb-card-report-replies">
              <div class="gb-bubble gb-bubble-agent">
                <SessionMarkdown v-for="reply in replies" :key="reply.seq" :text="eventText(reply)" />
              </div>
            </div>
          </template>
          <PublishedArtifacts v-if="!publicDetail && row.published_artifacts?.length" :workspace="workspace" :files="row.published_artifacts" :can-revise="canCompose" @revise="id => selectFocus(row.published_artifacts?.find(f => f.artifact_id === id)?.name || undefined, 'chat.artifact.defaultFile', { artifact_id: id })" />
        </article>

        <section v-if="effectiveArtifacts.length" class="event inline-artifacts" :aria-label="t('chat.session.artifacts.aria')">
          <div class="inline-artifacts-head"><span>{{ t('chat.session.artifacts.heading', { count: effectiveArtifacts.length }) }}</span><small>{{ t('chat.session.artifacts.hint') }}</small></div>
          <div class="inline-artifacts-grid">
            <div v-for="file in effectiveArtifacts" :key="file.id" :class="['artifact-surface-card', { selected: selectedArtifactId === file.id }]">
              <button type="button" class="artifact-card-main" @click="emit('selectArtifact', file)">
                <span class="artifact-badge" :class="classifyArtifact(file).kind">{{ classifyArtifact(file).badge }}</span>
                <span class="artifact-info">
                  <strong>{{ file.name }}</strong>
                  <small>{{ classifyArtifact(file).label }}<template v-if="file.size != null"> · {{ formatArtifactSize(file.size) }}</template></small>
                </span>
                <span class="artifact-preview-cue">{{ classifyArtifact(file).previewable ? t('chat.session.artifacts.previewCue') : t('chat.session.artifacts.downloadOnlyCue') }}</span>
              </button>
              <NButton size="tiny" round secondary :disabled="Boolean(artifactBusy)" @click="triggerArtifactDownload(file)">{{ t('common.action.download') }}</NButton>
            </div>
          </div>
        </section>
      </div>
    </div>

    <p v-if="downloadError" class="error gb-download-error" role="alert">{{ downloadError }}</p>

    <footer v-if="!turnId && writable" class="gb-composer-dock" :class="{ 'is-floating': !embedded }">
      <button
        v-if="!stickToBottom && messages.length > 0"
        type="button"
        class="gb-scroll-bottom-btn"
        :aria-label="t('chat.session.scrollToBottom')"
        :title="t('chat.session.scrollToBottom')"
        @click="jumpToBottom"
      >
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 4.5v10.5M5.75 11l4.25 4.25L14.25 11" /></svg>
      </button>

      <div class="gb-composer-stack">
        <section v-for="action in session?.execution.required_actions" :key="action.request_id" class="confirmation">
          <strong>{{ action.title }}</strong><p>{{ action.message }}</p>
          <div v-if="!taskCenter && action.type === 'confirmation'" class="actions"><NButton size="small" round :disabled="!!answering || readOnly || !session?.accepts_input" @click="confirm(action.request_id, false)">{{ t('chat.session.confirm.no') }}</NButton><NButton size="small" round type="primary" :disabled="!!answering || readOnly || !session?.accepts_input" @click="confirm(action.request_id, true)">{{ t('chat.session.confirm.yes') }}</NButton></div>
        </section>
        <p v-if="actionError" class="error gb-inline-feedback" role="alert">{{ actionError }}</p>
        <p v-if="notice" class="muted gb-inline-feedback" role="status">{{ notice }}</p>
        <p v-if="session && !session.accepts_input" class="warning gb-inline-feedback">{{ session.lifecycle === 'archived' ? t('chat.session.archivedNotice') : t('chat.session.inputBlocked', { reason: session.input_block_reason || session.lifecycle }) }}</p>
        <p v-if="held" class="warning gb-inline-feedback">{{ t('chat.session.heldWarning') }}</p>

        <div class="composer-card" :class="{ disabled: !canCompose, 'is-active': isActiveExecution }">
          <div v-if="focus" class="card-focus">
            <span>{{ t('chat.session.focus.banner', { title: focus.title || t(focus.fallbackKey) }) }}{{ focus.target.artifact_id ? t('chat.session.focus.withArtifact') : '' }}</span>
            <button type="button" :aria-label="t('chat.session.focus.cancelAria')" @click="focus = null">×</button>
          </div>
          <NInput ref="composer" v-model:value="text" type="textarea" :autosize="{ minRows: 1, maxRows: 6 }" :disabled="!canCompose || submitting || controlBusy" :placeholder="continuing ? t('chat.session.placeholder.continue') : task ? t('chat.session.placeholder.task') : t('chat.session.placeholder.chat')" @keydown.enter.exact="onEnter" />
          <div class="actions">
            <div v-if="$slots.attachments" class="composer-attachments"><slot name="attachments" /></div>
            <div class="composer-right-controls">
              <span class="composer-hint">{{ t('chat.session.composerHint') }}</span>
              <NButton v-if="!hideStop && (!publicDetail || shared?.can_stop)" size="small" circle :secondary="!isActiveExecution" :type="isActiveExecution ? 'error' : 'default'" class="stop-exec-btn" :class="{ quiet: !isActiveExecution, 'is-running': isActiveExecution }" :loading="controlBusy" :disabled="stopUnavailable" :title="stopLabel" :aria-label="stopLabel" @click="stop">
                <template #icon><ConversationControlIcon kind="stop" /></template>
              </NButton>
              <NButton size="small" type="primary" circle class="send-exec-btn" :loading="submitting" :disabled="attachmentPending || (!text.trim() && !attachmentPaths?.length && !attachmentIds?.length) || !canCompose || submitting || controlBusy" :title="sendLabel" :aria-label="sendLabel" @click="send">
                <template #icon><ConversationControlIcon kind="send" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>
    </footer>
  </section>
</template>
<style scoped>
.session-panel {
  position: relative;
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  border: 0;
  border-radius: 0;
  background: var(--gb-bg-pane);
  color: var(--gb-text-primary);
  overflow: hidden;
  height: 100%;
  min-height: 420px;
}

/* 1. Grok Bot Floating Header with Center Dynamic-Island Pill */
.unified-session-header {
  position: absolute;
  top: 0;
  inset-inline: 0;
  z-index: 12;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, auto) minmax(max-content, 1fr);
  align-items: center;
  gap: 10px;
  min-height: 60px;
  padding: 10px 16px;
  background: linear-gradient(to bottom, #FFFFFF 58%, rgba(255, 255, 255, 0.88) 78%, rgba(255, 255, 255, 0));
  pointer-events: none;
}
.header-leading,
.header-center-pill,
.header-actions {
  pointer-events: auto;
}
.header-leading {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.header-center-pill {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
  min-height: 40px;
  max-width: min(440px, 52vw);
  padding: 4px 14px 4px 7px;
  border-radius: 9999px;
  background: rgba(255, 255, 255, 0.94);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  box-shadow: var(--gb-shadow-pill-resting);
  transition: box-shadow 180ms var(--gb-ease-out), background-color 180ms var(--gb-ease-out);
}
.header-center-pill.is-elevated {
  background: rgba(255, 255, 255, 0.97);
  box-shadow: var(--gb-shadow-pill);
}
.session-heading {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.session-heading-top {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.session-heading strong {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--gb-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.eyebrow {
  font-size: 11.5px;
  line-height: 15px;
  color: var(--gb-text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.connection {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 1px 7px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary);
  font-size: 11px;
  font-weight: 500;
  color: var(--gb-text-tertiary);
  white-space: nowrap;
  flex-shrink: 0;
}
.connection.is-live {
  background: var(--gb-success-soft);
  color: var(--gb-success-text);
}
.connection.is-working {
  background: var(--gb-accent-soft);
  color: var(--gb-accent-text);
}
.connection i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--gb-text-quaternary);
}
.connection i.connected {
  background: var(--gb-success);
}
.connection i.working {
  background: var(--gb-accent);
  animation: gb-pulse-ring 1.6s ease-in-out infinite;
}
.header-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  flex-wrap: nowrap;
  flex-shrink: 0;
}
.header-actions :deep(.n-button) {
  border-radius: 9999px;
  white-space: nowrap;
}

.session-notices {
  position: relative;
  z-index: 6;
  background: var(--gb-bg-pane);
  padding: 0 20px;
}
.session-notices.below-floating-header {
  padding-top: 62px;
}

/* 2. Pure White Transcript Canvas */
.session-content {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
}
.messages {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 78px clamp(18px, 4vw, 40px) 176px;
  background: var(--gb-bg-pane);
  display: flex;
  flex-direction: column;
  gap: 0;
  scrollbar-gutter: stable;
}
.session-panel.is-embedded .messages {
  padding: 14px 16px 20px;
}
.gb-skeleton-wrap {
  width: 100%;
  max-width: 720px;
  margin: 0 auto;
}
.gb-older-wrap {
  width: 100%;
  max-width: 720px;
  margin: 0 auto 12px;
  display: flex;
  justify-content: center;
}
.gb-older-btn {
  --n-color: var(--gb-bg-secondary) !important;
  --n-color-hover: var(--gb-bg-secondary-hover) !important;
  --n-text-color: var(--gb-text-secondary) !important;
  --n-border: none !important;
  font-size: 12px !important;
  font-weight: 500 !important;
}

/* 3. Grok Bot Message Rows & Grouping Rhythm */
.event {
  width: 100%;
  min-width: 0;
  max-width: 720px;
  align-self: center;
  margin-top: 14px;
  overflow-wrap: anywhere;
}
.event:first-child {
  margin-top: 0;
}
.event.continued-prev {
  margin-top: 3px;
}
.event.tool,
.event.thinking {
  margin-top: 8px;
}
.event.report {
  margin-top: 14px;
}
@media (prefers-reduced-motion: no-preference) {
  .event {
    animation: gb-msg-enter 200ms var(--gb-ease-spring) backwards;
  }
}

/* Docked Task Handoff & Inline Card Links */
.handoff-receipt {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
  padding: 10px 14px;
  border-radius: 14px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-card);
}
.handoff-receipt > span {
  width: 26px;
  height: 26px;
  display: inline-grid;
  place-items: center;
  background: var(--gb-accent-soft);
  color: var(--gb-accent-text);
  border-radius: 8px;
  flex-shrink: 0;
}
.handoff-receipt strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--gb-text-primary);
}
.handoff-receipt small {
  display: block;
  color: var(--gb-text-tertiary);
  font-size: 12px;
}
.handoff-receipt button {
  margin-left: auto;
  white-space: nowrap;
}
.card-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 13px;
  border: 0;
  border-radius: 9999px;
  background: var(--gb-bg-secondary);
  color: var(--gb-text-primary);
  cursor: pointer;
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  transition: background-color 140ms ease;
}
.card-link:hover {
  background: var(--gb-bg-secondary-hover);
}
.gb-card-report-replies {
  margin-top: 8px;
}
.card-focus {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 4px 10px 4px 12px;
  margin: 0 0 8px;
  border-radius: 9999px;
  background: var(--gb-accent-soft);
  color: var(--gb-accent-text);
  font-size: 12px;
  font-weight: 500;
  max-width: 100%;
}
.card-focus button {
  border: 0;
  background: transparent;
  color: inherit;
  cursor: pointer;
  font: inherit;
  font-size: 14px;
  line-height: 1;
  padding: 0 2px;
  border-radius: 9999px;
}
.card-focus button:hover {
  background: rgba(30, 134, 252, 0.14);
}

/* 4. Signature Grok Bot Message Bubbles */
.gb-bubble-row {
  display: flex;
  align-items: flex-end;
  gap: 6px;
  min-width: 0;
  max-width: 100%;
}
.gb-bubble-row.is-user-row {
  justify-content: flex-end;
}
.gb-bubble-row.is-agent-row {
  justify-content: flex-start;
  align-items: flex-start;
}
.gb-bubble-stack {
  display: flex;
  flex-direction: column;
  min-width: 0;
  max-width: 100%;
}
.gb-bubble-stack.is-user-stack {
  align-items: flex-end;
  max-width: min(80%, 560px);
}
.gb-bubble-stack.is-agent-stack {
  align-items: flex-start;
  flex: 1;
  min-width: 0;
}

.gb-bubble {
  position: relative;
  padding: var(--gb-prose-pad-y) 13px;
  border-radius: var(--gb-bubble-radius);
  font-size: var(--gb-prose-size);
  line-height: var(--gb-prose-line);
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}

/* User Obsidian Bubble */
.gb-bubble-user {
  background-color: var(--gb-bubble-user-fill);
  background-image: var(--gb-bubble-user-sheen);
  color: var(--gb-bubble-user-text);
  padding: 8px 14px;
  width: fit-content;
}
.gb-bubble-user.is-continued-prev {
  border-top-right-radius: var(--gb-bubble-radius-grouped);
}
.gb-bubble-user.is-continued-next {
  border-bottom-right-radius: var(--gb-bubble-radius-grouped);
}
.gb-bubble-user .body {
  white-space: pre-wrap;
  word-break: break-word;
  margin: 0;
  font-size: var(--gb-prose-size);
  line-height: var(--gb-prose-line);
  color: var(--gb-bubble-user-text);
}

/* Assistant Specular Translucent Bubble */
.gb-assistant-row {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  width: 100%;
  min-width: 0;
}
.gb-avatar-gutter {
  width: 26px;
  flex-shrink: 0;
  display: flex;
  align-items: flex-end;
  justify-content: center;
  padding-bottom: 2px;
}
.gb-bubble-agent {
  background-color: var(--gb-bubble-agent-fill);
  background-image: var(--gb-bubble-agent-sheen);
  box-shadow: var(--gb-bubble-agent-shadow);
  color: var(--gb-text-primary);
  padding: 9px 14px;
  width: fit-content;
  max-width: min(88%, 620px);
}
.gb-bubble-agent.is-rich {
  max-width: 100%;
  width: 100%;
  padding: 12px 16px;
}
.gb-bubble-agent.is-continued-prev {
  border-top-left-radius: var(--gb-bubble-radius-grouped);
}
.gb-bubble-agent.is-continued-next {
  border-bottom-left-radius: var(--gb-bubble-radius-grouped);
}
.gb-bubble-agent.is-error {
  background-color: var(--gb-danger-soft);
  background-image: none;
  box-shadow: inset 0 0 0 0.5px var(--gb-danger-border);
  color: var(--gb-danger-text);
}

/* Hover Copy Button (Grok Bot Action Anchor) */
.gb-msg-copy-btn {
  width: 28px;
  height: 28px;
  border-radius: 9999px;
  border: 0;
  background: transparent;
  color: var(--gb-text-quaternary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 140ms ease, background-color 140ms ease, color 140ms ease;
}
.event:hover .gb-msg-copy-btn,
.gb-msg-copy-btn:focus-visible {
  opacity: 1;
}
.gb-msg-copy-btn:hover {
  background: var(--gb-bg-secondary);
  color: var(--gb-text-primary);
}

/* Metadata & Timestamps */
.message-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  line-height: 16px;
  color: var(--gb-text-tertiary);
}
.message-meta.is-agent-meta {
  margin-bottom: 4px;
  padding-inline-start: 4px;
}
.message-meta.is-agent-meta strong {
  font-weight: 500;
  color: var(--gb-text-secondary);
}
.message-meta.is-user-meta {
  margin-top: 4px;
  padding-inline-end: 4px;
  justify-content: flex-end;
  color: var(--gb-text-quaternary);
}
.message-meta time {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--gb-text-quaternary);
}
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

/* Attachments inside transcript */
.gb-attachments-strip {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}
.gb-attachments-strip.is-user-attachments {
  justify-content: flex-end;
}
.attachment-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 11px;
  border: 0;
  border-radius: 12px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-card);
  color: var(--gb-text-primary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  margin: 0;
  transition: background-color 140ms ease, box-shadow 140ms ease;
}
.attachment-link:hover:not(:disabled) {
  background: var(--gb-bg-elevated-hover);
}

/* Thinking Disclosure (Grok Bot Minimal Collapsible Row) */
.thinking-box {
  width: 100%;
  border-radius: 14px;
  background: transparent;
}
.thinking-box > summary {
  list-style: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px 5px 8px;
  border-radius: 9999px;
  color: var(--gb-text-tertiary);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  user-select: none;
  transition: background-color 140ms ease, color 140ms ease;
}
.thinking-box > summary::-webkit-details-marker {
  display: none;
}
.thinking-box > summary:hover {
  background: var(--gb-bg-secondary);
  color: var(--gb-text-primary);
}
.thinking-glyph {
  display: inline-flex;
  align-items: center;
  color: var(--gb-accent);
}
.thinking-badge {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary);
  color: var(--gb-text-tertiary);
}
.thinking-time {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--gb-text-quaternary);
}
.thinking-chevron {
  font-size: 12px;
  color: var(--gb-text-quaternary);
  transition: transform 160ms var(--gb-ease-out);
}
.thinking-box[open] > summary .thinking-chevron {
  transform: rotate(180deg);
}
.thinking-body {
  margin-top: 6px;
  padding: 10px 14px;
  border-radius: 14px;
  background: var(--gb-bg-quaternary);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-quaternary);
  color: var(--gb-text-secondary);
}
.thinking-body :deep(.session-markdown) {
  font-size: 13.5px;
  line-height: 20px;
  color: var(--gb-text-secondary);
}

/* Action notice & Turn divider */
.gb-action-notice {
  padding: 12px 15px;
  border-radius: 16px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-card);
}
.gb-action-notice strong {
  display: block;
  font-size: 13.5px;
  font-weight: 600;
  margin-bottom: 4px;
}
.gb-action-notice .body {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.6;
  color: var(--gb-text-secondary);
  white-space: pre-wrap;
}

.turn-event {
  margin-top: 10px;
  margin-bottom: 2px;
  font-size: 11px;
}
.turn-divider {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--gb-text-quaternary);
}
.turn-divider::before,
.turn-divider::after {
  content: "";
  flex: 1;
  height: 1px;
  background: var(--gb-border-quaternary);
}
.turn-event .muted {
  font-size: 11px;
  color: var(--gb-text-quaternary);
}

/* Inline Artifacts Card (Grok Bot Elevated Card) */
.inline-artifacts {
  margin-top: 14px;
  padding: 14px 16px;
  border-radius: 18px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-card);
}
.inline-artifacts-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 13px;
  font-weight: 600;
  color: var(--gb-text-primary);
}
.inline-artifacts-head small {
  font-weight: 400;
  margin-top: 0;
  color: var(--gb-text-tertiary);
}
.inline-artifacts-grid {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.artifact-surface-card {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 11px;
  border-radius: 12px;
  background: var(--gb-bg-quaternary);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-tertiary);
  transition: background-color 140ms ease, box-shadow 140ms ease;
}
.artifact-surface-card:hover,
.artifact-surface-card.selected {
  background: var(--gb-accent-soft);
  box-shadow: inset 0 0 0 1px var(--gb-accent-border);
}
.artifact-card-main {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 10px;
  background: transparent;
  border: 0;
  padding: 0;
  text-align: left;
  cursor: pointer;
  color: inherit;
  font: inherit;
}
.artifact-badge {
  flex-shrink: 0;
  min-width: 38px;
  text-align: center;
  padding: 3px 7px;
  border-radius: 7px;
  font-family: var(--gb-font-mono);
  font-size: 10px;
  font-weight: 700;
  background: var(--gb-bg-secondary);
  color: var(--gb-text-secondary);
}
.artifact-badge.markdown { background: var(--gb-accent-soft); color: var(--gb-accent-text); }
.artifact-badge.csv { background: var(--gb-success-soft); color: var(--gb-success-text); }
.artifact-badge.code { background: var(--gb-accent-soft); color: var(--gb-accent-text); }
.artifact-badge.image { background: var(--gb-warn-soft); color: var(--gb-warn-text); }
.artifact-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.artifact-info strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--gb-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.artifact-info small {
  margin-top: 0;
  font-size: 11.5px;
  color: var(--gb-text-tertiary);
}
.artifact-preview-cue {
  flex-shrink: 0;
  font-size: 12px;
  font-weight: 500;
  color: var(--gb-accent-text);
}

/* 5. Grok Bot Floating Bottom Prompt Island */
.gb-composer-dock {
  position: relative;
  z-index: 12;
  padding: 10px 14px 12px;
  background: var(--gb-bg-pane);
  border-top: 1px solid var(--gb-border-quaternary);
}
.gb-composer-dock.is-floating {
  position: absolute;
  bottom: 0;
  inset-inline: 0;
  border-top: 0;
  padding: 20px clamp(16px, 4vw, 36px) 16px;
  background: linear-gradient(to top, #FFFFFF 64%, rgba(255, 255, 255, 0.90) 84%, rgba(255, 255, 255, 0));
  pointer-events: none;
}
.gb-composer-stack {
  width: 100%;
  max-width: 720px;
  margin: 0 auto;
  pointer-events: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.gb-scroll-bottom-btn {
  position: absolute;
  top: -22px;
  left: 50%;
  transform: translateX(-50%);
  width: 34px;
  height: 34px;
  border-radius: 9999px;
  border: 0;
  background: var(--gb-bg-elevated);
  color: var(--gb-text-primary);
  box-shadow: 0 2px 10px rgba(28, 28, 28, 0.14), inset 0 0 0 0.5px rgba(28, 28, 28, 0.10);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  pointer-events: auto;
  transition: background-color 140ms ease, transform 140ms var(--gb-ease-out), box-shadow 140ms ease;
}
.gb-scroll-bottom-btn:hover {
  background: var(--gb-bg-elevated-hover);
  transform: translateX(-50%) translateY(-1px);
}

.confirmation {
  padding: 12px 15px;
  border-radius: 16px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-card);
  overflow-wrap: anywhere;
}
.confirmation strong {
  display: block;
  font-size: 13.5px;
  font-weight: 600;
  margin-bottom: 4px;
}
.confirmation p {
  margin: 0 0 8px;
  font-size: 13px;
  line-height: 1.55;
  color: var(--gb-text-secondary);
  white-space: pre-wrap;
}

.composer-card {
  width: 100%;
  background: var(--gb-bg-elevated);
  border: 0;
  border-radius: 24px;
  padding: 11px 12px 9px 16px;
  box-shadow: var(--gb-shadow-island);
  transition: box-shadow 180ms var(--gb-ease-out), background-color 180ms ease;
}
.session-panel.is-embedded .composer-card {
  border-radius: 20px;
  padding: 8px 10px 8px 13px;
}
.composer-card:focus-within {
  box-shadow: var(--gb-shadow-island-focus);
}
.composer-card.disabled {
  opacity: 0.72;
  background: var(--gb-bg-sidebar);
}
.composer-attachments {
  flex: 1 1 auto;
  min-width: 0;
}
.composer-card :deep(.n-input) {
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-focus: none !important;
  --n-box-shadow-focus: none !important;
  --n-color: transparent !important;
  --n-color-focus: transparent !important;
  --n-color-disabled: transparent !important;
  --n-text-color: var(--gb-text-primary) !important;
  --n-placeholder-color: var(--gb-text-quaternary) !important;
  --n-caret-color: var(--gb-text-primary) !important;
  --n-font-size: 15px !important;
}
.composer-card :deep(.n-input__textarea-el) {
  padding: 2px 2px;
  line-height: 22px;
  font-size: 15px;
}
.composer-card :deep(.n-input__textarea-el::placeholder),
.composer-card :deep(.n-input__placeholder) {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 6px;
  padding-top: 2px;
  flex-wrap: wrap;
}
.composer-right-controls {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 7px;
  flex-shrink: 0;
}
.composer-hint {
  color: var(--gb-text-quaternary);
  font-size: 11.5px;
  margin-right: 2px;
}
.stop-exec-btn {
  width: 32px !important;
  height: 32px !important;
  transition: background-color 140ms ease, color 140ms ease, transform 140ms var(--gb-ease-out);
}
.stop-exec-btn.quiet {
  --n-color: var(--gb-bg-secondary) !important;
  --n-color-hover: var(--gb-bg-secondary-hover) !important;
  --n-text-color: var(--gb-text-tertiary) !important;
  --n-text-color-hover: var(--gb-text-primary) !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  opacity: 0.85;
}
.stop-exec-btn.is-running {
  --n-color: var(--gb-danger) !important;
  --n-color-hover: #C82532 !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-text-color: #FFFFFF !important;
}
.send-exec-btn {
  width: 32px !important;
  height: 32px !important;
  --n-color: var(--gb-bg-primary) !important;
  --n-color-hover: var(--gb-bg-primary-hover) !important;
  --n-color-pressed: #000000 !important;
  --n-color-disabled: var(--gb-bg-primary-disabled) !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-pressed: none !important;
  --n-border-disabled: none !important;
  --n-text-color: var(--gb-text-on-primary) !important;
  --n-text-color-disabled: rgba(28, 28, 28, 0.30) !important;
  transition: background-color 140ms ease, transform 140ms var(--gb-ease-out);
}
.send-exec-btn:not(:disabled):hover {
  transform: scale(1.04);
}

small,
.muted {
  font-size: 12px;
  color: var(--gb-text-tertiary);
}
.empty {
  margin: auto;
  text-align: center;
  font-size: 14px;
  color: var(--gb-text-tertiary);
}
.error,
.warning {
  padding: 6px 12px;
  margin: 0;
  font-size: 12.5px;
  border-radius: 10px;
}
.error {
  color: var(--gb-danger-text);
  background: var(--gb-danger-soft);
}
.warning {
  color: var(--gb-warn-text);
  background: var(--gb-warn-soft);
}
.gb-inline-feedback {
  margin: 0;
  padding: 5px 12px;
  border-radius: 10px;
  font-size: 12px;
}
.gb-download-error {
  margin: 0 18px 8px;
}

@media (max-width: 1320px) {
  .unified-session-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .header-leading:empty {
    display: none;
  }
  .header-center-pill {
    max-width: min(380px, 56%);
    flex: 0 1 auto;
  }
}
@media (max-width: 1200px) {
  .composer-hint {
    display: none;
  }
}
@media (max-width: 760px) {
  .unified-session-header {
    position: relative;
    top: auto;
    inset-inline: auto;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 0;
    padding: 8px 12px;
    background: var(--gb-bg-pane);
    border-bottom: 1px solid var(--gb-border-quaternary);
    pointer-events: auto;
  }
  .header-leading {
    order: 1;
    flex-shrink: 0;
  }
  .header-center-pill {
    order: 2;
    flex: 1 1 160px;
    max-width: none;
    min-height: 36px;
    padding: 3px 10px 3px 5px;
    box-shadow: none;
    background: var(--gb-bg-quaternary);
  }
  .header-center-pill.is-elevated {
    box-shadow: none;
    background: var(--gb-bg-quaternary);
  }
  .header-actions {
    order: 3;
    flex: 1 1 100%;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 6px;
  }
  .eyebrow {
    display: none;
  }
  .session-notices.below-floating-header {
    padding-top: 8px;
  }
  .messages {
    padding: 14px 12px 168px;
  }
  .gb-composer-dock.is-floating {
    padding: 16px 10px 12px;
  }
  .gb-bubble-stack.is-user-stack {
    max-width: 90%;
  }
  .gb-bubble-agent {
    max-width: 94%;
  }
  .gb-msg-copy-btn {
    display: none;
  }
  .connection {
    font-size: 10px;
  }
  .actions {
    gap: 6px;
  }
}
</style>
