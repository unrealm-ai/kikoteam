<script setup lang="ts">
import { videoStates } from '../utils/session-presentation';
import PublishedTaskVideos from './PublishedTaskVideos.vue';
import PublishedTaskImages from './PublishedTaskImages.vue';
import { copyText } from '../utils/clipboard';
import WorkItemTimeline from './WorkItemTimeline.vue';
import D2EmployeeAvatar from './D2EmployeeAvatar.vue';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { traceLocation } from '../api/trace-replay';
import { NButton, NInput, NSkeleton } from 'naive-ui';
import { taskApi, type TaskDetail, type TaskInput, type TaskReport } from '../api/tasks';
import type { TaskArtifact } from '../api/public-task';
import type { Page } from '../api/manager';
import { D2ApiError } from '../api/client';
import TaskCard from './TaskCard.vue';
import TaskRelatedCards from './TaskRelatedCards.vue';
import TaskCardComments from './TaskCardComments.vue';
import ManagerSessionPanel from './ManagerSessionPanel.vue';
import SessionMarkdown from './SessionMarkdown.vue';
import TaskSupplementReceipts from './TaskSupplementReceipts.vue';
import TaskProgressSummary from './TaskProgressSummary.vue';
import { usePublicTaskDetail } from '../composables/usePublicTaskDetail';
import { sessionStatus, taskOriginLabel, taskPhaseLabel, triggerCardSpace, workItemProgress } from '../utils/session-presentation';
import { classifyArtifact, fileExtension, formatArtifactSize, parseCsvRows } from '../utils/artifact-preview';
import { formatDateTime, t } from '../i18n';

const props = withDefaults(defineProps<{
  canTrace?: boolean;
  workspaceId?: string;
  taskId?: string;
  publicToken?: string;
  taskCenter?: boolean;
  taskRecordActions?: boolean;
  initialTurnId?: string | undefined;
  presentation?: 'sidebar' | 'drawer' | 'page';
  fullscreen?: boolean;
}>(), {
  workspaceId: '',
  taskId: '',
  publicToken: '',
  fullscreen: false,
});

const emit = defineEmits<{
  close: [];
  taskChanged: [];
  openWork: [id: string];
  openSourceConversation: [agent: string, conversation: string];
  'update:fullscreen': [value: boolean];
}>();

const guest = props.publicToken ? usePublicTaskDetail(props.publicToken) : undefined;
const guestTask = computed(() => guest?.task.value);
const visibleError = computed(() => guest ? guest.error.value : error.value);
const visibleLoading = computed(() => guest ? guest.loading.value : loading.value);
function reload() { return guest ? guest.load() : load(); }

const detail = ref<TaskDetail | null>(null);
const visibleTaskSpace = computed(() => triggerCardSpace(detail.value));
const loading = ref(false);
const error = ref('');
const actionError = ref('');
const notice = ref('');
const progress = computed(() => guestTask.value?.progress || detail.value?.progress);
const artifacts = computed<TaskArtifact[]>(() => guest ? (guestTask.value?.artifacts || []) : (detail.value?.artifacts || []));

const isFullscreen = ref(Boolean(props.fullscreen));
watch(() => props.fullscreen, v => { isFullscreen.value = Boolean(v); });
function setFullscreen(value: boolean) {
  isFullscreen.value = value;
  emit('update:fullscreen', value);
}
function toggleFullscreen() {
  setFullscreen(!isFullscreen.value);
}

const showDualSurface = computed(() => Boolean(guest) || props.presentation === 'page' || isFullscreen.value);
const narrowQuery = typeof window !== 'undefined' ? window.matchMedia('(max-width: 960px)') : undefined;
const narrow = ref(Boolean(narrowQuery?.matches));
const mobileSurface = ref(false);
let previewExpandedDrawer = false;
function updateNarrow(event: MediaQueryListEvent) {
  narrow.value = event.matches;
  if (!event.matches) mobileSurface.value = false;
}
function openMobileSurface() { mobileSurface.value = true; }
function closeMobileSurface() {
  mobileSurface.value = false;
  if (previewExpandedDrawer) setFullscreen(false);
  previewExpandedDrawer = false;
}
watch(isFullscreen, expanded => {
  if (!expanded && !guest) {
    mobileSurface.value = false;
    previewExpandedDrawer = false;
  }
});
const tab = ref<'process' | 'artifacts' | 'status' | 'inputs' | 'reports' | 'work'>('process');
const surfaceTab = ref<'artifacts' | 'status' | 'inputs' | 'reports' | 'work'>('artifacts');

const turn = ref(props.initialTurnId || '');
const inputs = ref<TaskInput[]>([]);
const reports = ref<TaskReport[]>([]);
const historicalReport = ref<TaskReport | null>(null);
const inputCursor = ref<string | null>(null);
const reportCursor = ref<string | null>(null);
const renameOpen = ref(false);
const title = ref('');
const renameRevision = ref('');
const busy = ref(false);
const refreshing = ref(false);
let generation = 0;
let controller = new AbortController();
let timer: ReturnType<typeof setInterval> | undefined;
let refreshAfterWrite = false;
let initialized = false;
let lastEventRefresh = 0;
let historicalRevision = 0;

const latestReport = computed(() => {
  const id = detail.value?.latest_turn?.id;
  return id ? reports.value.find(r => r.source_turn_id === id) ?? null : null;
});
const visibleReports = computed(() => {
  const selected = historicalReport.value;
  return selected && !reports.value.some(report => report.source_input_id === selected.source_input_id)
    ? [...reports.value, selected]
    : reports.value;
});

async function refreshHistoricalReport() {
  const id = turn.value, g = generation, taskId = detail.value?.task_id;
  if (!id || !taskId || reports.value.some(r => r.source_turn_id === id)) return;
  const revision = ++historicalRevision;
  try {
    const page = await taskApi.reports(props.workspaceId, taskId, '', controller.signal, id);
    if (g === generation && revision === historicalRevision && turn.value === id) historicalReport.value = page.items.find(r => r.source_turn_id === id) ?? null;
  } catch (e) {
    if (g === generation && revision === historicalRevision && turn.value === id && e instanceof D2ApiError && [401, 403, 404].includes(e.status)) historicalReport.value = null;
  }
}

const duration = computed(() => {
  const latest = detail.value?.latest_turn;
  if (!latest?.finished_at) return '';
  const seconds = (Date.parse(latest.finished_at) - Date.parse(latest.started_at)) / 1000;
  return seconds >= 0 ? t('tasks.detail.durationSeconds', { seconds: seconds.toFixed(1) }) : '';
});

const recordsEditable = computed(() => !props.taskCenter || props.taskRecordActions);
const canRename = computed(() => recordsEditable.value && detail.value?.actions.rename.allowed);
const canWithdraw = (input: TaskInput) => recordsEditable.value && input.status === 'queued' && !input.confirmation_request_id;
const canSupplement = computed(() => detail.value?.accepts_input && detail.value.actions.supplement?.allowed !== false);
const canArchive = computed(() => detail.value?.actions.archive.allowed);
const planned = computed(() => detail.value?.planning_state === 'planned' || detail.value?.planning_state === 'canceled');
const executionLabel = computed(() => detail.value?.execution.block_reason === 'engine_recovery_pending'
  ? taskPhaseLabel(detail.value.execution.block_reason)
  : detail.value?.planning_state === 'planned'
    ? t('tasks.detail.execution.planned')
    : detail.value?.planning_state === 'canceled'
      ? t('tasks.detail.execution.plannedCanceled')
      : workItemProgress(detail.value?.execution) || (detail.value?.execution.required_actions?.length ? t('tasks.detail.execution.awaitingConfirmation') : detail.value?.execution.state === 'idle' ? t('tasks.shared.noActiveTurn') : sessionStatus(detail.value?.execution.state)));
const primaryPhase = computed(() => progress.value?.phase || guestTask.value?.status || detail.value?.execution.state || '');
const primaryStatusLabel = computed(() => progress.value?.phase
  ? taskPhaseLabel(progress.value.phase)
  : guestTask.value
    ? taskPhaseLabel(guestTask.value.status)
    : executionLabel.value);

const reportStatus = computed<Record<string, string>>(() => ({
  pending: t('tasks.detail.reportStatus.pending'),
  admitted: t('tasks.detail.reportStatus.admitted'),
  suppressed: t('tasks.detail.reportStatus.suppressed'),
  not_enabled: t('tasks.detail.reportStatus.notEnabled'),
  not_applicable: t('tasks.detail.reportStatus.notApplicable'),
}));

function fail(e: unknown) { return e instanceof Error ? e.message : t('tasks.detail.error.loadFailed'); }

async function loadedPages<T>(read: (cursor: string) => Promise<Page<T>>, count: number) {
  const items: T[] = [], seen = new Set<string>();
  let cursor = '';
  for (;;) {
    const page = await read(cursor);
    items.push(...page.items);
    if (!page.next_cursor || items.length >= Math.max(count, 1)) return { items, next_cursor: page.next_cursor };
    if (seen.has(page.next_cursor) || page.next_cursor === cursor) throw new Error(t('tasks.detail.error.duplicateCursor'));
    seen.add(page.next_cursor);
    cursor = page.next_cursor;
  }
}

async function refresh(reset = false) {
  if (refreshing.value || !props.taskId || document.hidden) return;
  const g = generation, w = props.workspaceId, id = props.taskId;
  refreshing.value = true;
  try {
    const d = await taskApi.detail(w, id, controller.signal);
    if (g !== generation) return;
    detail.value = d;
    if (d.inline || d.card_facts_only) {initialized=true;error.value='';return}
    reset = reset || !initialized;
    const signal = controller.signal;
    const [i, r] = await Promise.all([
      loadedPages(c => taskApi.inputs(w, d.session_id, c, signal), reset ? 0 : inputs.value.length),
      loadedPages(c => taskApi.reports(w, id, c, signal), reset ? 0 : reports.value.length),
    ]);
    if (g !== generation) return;
    inputs.value = i.items;
    reports.value = r.items;
    inputCursor.value = i.next_cursor;
    reportCursor.value = r.next_cursor;
    initialized = true;
    void refreshHistoricalReport();
    error.value = '';
  } catch (e) {
    if (g === generation) {
      error.value = fail(e);
      if (e instanceof D2ApiError && [401, 403, 404].includes(e.status)) {
        detail.value = null;
        inputs.value = [];
        reports.value = [];
        historicalReport.value = null;
        controller.abort();
      }
    }
  } finally {
    if (g === generation) {
      loading.value = false;
      refreshing.value = false;
      if (refreshAfterWrite) {
        refreshAfterWrite = false;
        void refresh();
      }
    }
  }
}

async function load() {
  generation++;
  refreshAfterWrite = false;
  controller.abort();
  controller = new AbortController();
  initialized = false;
  detail.value = null;
  inputs.value = [];
  reports.value = [];
  historicalReport.value = null;
  error.value = '';
  actionError.value = '';
  notice.value = '';
  turn.value = props.initialTurnId || '';
  tab.value = 'process';
  surfaceTab.value = 'artifacts';
  mobileSurface.value = false;
  previewExpandedDrawer = false;
  clearArtifactPreview();
  renameOpen.value = false;
  refreshing.value = false;
  loading.value = true;
  inputCursor.value = null;
  reportCursor.value = null;
  await refresh(true);
}

async function more(kind: 'inputs' | 'reports') {
  const d = detail.value, g = generation;
  if (!d || busy.value || refreshing.value) return;
  busy.value = true;
  try {
    const cursor = kind === 'inputs' ? inputCursor.value : reportCursor.value;
    if (!cursor) return;
    if (kind === 'inputs') {
      const p = await taskApi.inputs(props.workspaceId, d.session_id, cursor, controller.signal);
      if (g !== generation) return;
      if (p.next_cursor === cursor) throw new Error(t('tasks.detail.error.duplicateInputCursor'));
      inputs.value = [...new Map([...inputs.value, ...p.items].map(v => [v.id, v])).values()];
      inputCursor.value = p.next_cursor;
    } else {
      const p = await taskApi.reports(props.workspaceId, props.taskId, cursor, controller.signal);
      if (g !== generation) return;
      if (p.next_cursor === cursor) throw new Error(t('tasks.detail.error.duplicateReportCursor'));
      reports.value = [...new Map([...reports.value, ...p.items].map(v => [v.source_input_id, v])).values()];
      reportCursor.value = p.next_cursor;
    }
  } catch (e) {
    if (g === generation) actionError.value = fail(e);
  } finally {
    if (g === generation) busy.value = false;
  }
}

function toggleRename() {
  const d = detail.value;
  if (!d || !canRename.value || busy.value) return;
  renameOpen.value = !renameOpen.value;
  if (!renameOpen.value) return;
  title.value = d.title || '';
  renameRevision.value = d.revision;
}

async function action(kind: 'rename' | 'archive' | 'withdraw', input = '') {
  const d = detail.value, g = generation;
  if (!d || busy.value) return;
  if (kind === 'archive' && !canArchive.value) return;
  if (kind === 'rename' && (!canRename.value || !title.value.trim() || !renameRevision.value)) return;
  if (kind === 'withdraw' && !inputs.value.some(item => item.id === input && canWithdraw(item))) return;
  busy.value = true;
  actionError.value = '';
  notice.value = '';
  try {
    if (kind === 'rename') await taskApi.rename(props.workspaceId, d.session_id, title.value.trim(), renameRevision.value);
    else if (kind === 'archive') await taskApi.archive(props.workspaceId, d.session_id);
    else await taskApi.withdraw(props.workspaceId, d.session_id, input);
    if (g !== generation) return;
    renameOpen.value = false;
    notice.value = kind === 'archive' ? t('tasks.detail.notice.archived') : kind === 'withdraw' ? t('tasks.detail.notice.withdrawn') : t('tasks.detail.notice.renamed');
    await commandAccepted();
  } catch (e) {
    if (g === generation) {
      actionError.value = fail(e);
      await refresh();
    }
  } finally {
    if (g === generation) busy.value = false;
  }
}

async function commandAccepted() {
  if (guest) return;
  emit('taskChanged');
  if (refreshing.value) refreshAfterWrite = true;
  else await refresh();
}

function changed() {
  emit('taskChanged');
  if (Date.now() - lastEventRefresh > 1000) {
    lastEventRefresh = Date.now();
    void refresh();
  }
}

async function copyID() {
  try {
    await copyText(props.taskId);
    notice.value = t('tasks.detail.notice.idCopied');
  } catch {
    actionError.value = t('tasks.shared.copyFailed');
  }
}

function visible() { if (!document.hidden) void refresh(); }

// Right Surface: Artifact Selection & Inline Preview
const PREVIEW_TEXT_LIMIT = 2 * 1024 * 1024;
const selectedArtifact = ref<TaskArtifact | null>(null);
const artifactViewMode = ref<'preview' | 'source'>('preview');
const previewLoading = ref(false);
const previewError = ref('');
const previewText = ref('');
const previewImageUrl = ref('');
const previewCsvRows = ref<string[][]>([]);
const downloadBusyId = ref('');
let previewSeq = 0;

function revokePreviewImage() {
  if (previewImageUrl.value) {
    URL.revokeObjectURL(previewImageUrl.value);
    previewImageUrl.value = '';
  }
}

function clearArtifactPreview() {
  previewSeq++;
  selectedArtifact.value = null;
  artifactViewMode.value = 'preview';
  previewLoading.value = false;
  previewError.value = '';
  previewText.value = '';
  previewCsvRows.value = [];
  revokePreviewImage();
}

async function copyArtifactContent() {
  if (!previewText.value) return;
  try {
    await copyText(previewText.value);
    notice.value = t('tasks.detail.notice.artifactCopied');
  } catch {
    actionError.value = t('tasks.shared.copyFailed');
  }
}

async function readArtifactBlob(file: TaskArtifact): Promise<Blob> {
  if (guest) return guest.readArtifact(file);
  return taskApi.artifactBlob(props.workspaceId, props.taskId, file.id, controller.signal);
}

async function selectArtifactForPreview(file: TaskArtifact, reveal = true) {
  if (reveal && !guest && props.presentation !== 'page' && !isFullscreen.value) {
    previewExpandedDrawer = narrow.value;
    setFullscreen(true);
  }
  if (reveal && narrow.value) openMobileSurface();
  surfaceTab.value = 'artifacts';
  tab.value = showDualSurface.value ? 'process' : 'artifacts';
  selectedArtifact.value = file;
  artifactViewMode.value = 'preview';
  const seq = ++previewSeq;
  previewError.value = '';
  previewText.value = '';
  previewCsvRows.value = [];
  revokePreviewImage();

  const meta = classifyArtifact(file);
  if (!meta.previewable) return;
  if (file.size > PREVIEW_TEXT_LIMIT) {
    previewError.value = t('tasks.detail.preview.tooLarge');
    return;
  }

  previewLoading.value = true;
  try {
    const blob = await readArtifactBlob(file);
    if (seq !== previewSeq) return;
    if (meta.kind === 'image') {
      previewImageUrl.value = URL.createObjectURL(blob);
      return;
    }
    const content = await blob.text();
    if (seq !== previewSeq) return;
    previewText.value = content;
    if (meta.kind === 'csv') {
      const delimiter = fileExtension(file.name) === 'tsv' ? '\t' : ',';
      previewCsvRows.value = parseCsvRows(content, delimiter, 200);
    }
  } catch (e) {
    if (seq === previewSeq) {
      previewError.value = e instanceof Error ? e.message : t('tasks.detail.preview.loadFailed');
    }
  } finally {
    if (seq === previewSeq) previewLoading.value = false;
  }
}

async function downloadArtifact(file: TaskArtifact) {
  if (downloadBusyId.value) return;
  downloadBusyId.value = file.id;
  actionError.value = '';
  try {
    if (guest) await guest.download(file);
    else await taskApi.downloadArtifact(props.workspaceId, props.taskId, file, controller.signal);
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : t('tasks.detail.error.downloadFailed');
  } finally {
    downloadBusyId.value = '';
  }
}

function pickDefaultArtifact(list: TaskArtifact[]): TaskArtifact | undefined {
  return list.find(item => classifyArtifact(item).previewable) ?? list[0];
}

watch(artifacts, list => {
  if (!list.length) {
    if (selectedArtifact.value) clearArtifactPreview();
    return;
  }
  if (selectedArtifact.value && list.some(item => item.id === selectedArtifact.value?.id)) return;
  if (showDualSurface.value && (!narrow.value || mobileSurface.value) && !selectedArtifact.value) {
    const preferred = pickDefaultArtifact(list);
    if (preferred) void selectArtifactForPreview(preferred, false);
  }
}, { immediate: true });

watch([showDualSurface, narrow, mobileSurface], ([dual, isNarrow, mobileOpen]) => {
  if (dual && (!isNarrow || mobileOpen) && !selectedArtifact.value && artifacts.value.length) {
    const preferred = pickDefaultArtifact(artifacts.value);
    if (preferred) void selectArtifactForPreview(preferred, false);
  }
});

function selectTab(next: 'process' | 'artifacts' | 'status' | 'inputs' | 'reports' | 'work') {
  if (showDualSurface.value) {
    if (next === 'process') {
      tab.value = 'process';
      return;
    }
    surfaceTab.value = next;
    return;
  }
  tab.value = next;
  if (next === 'artifacts' && !selectedArtifact.value && artifacts.value.length) {
    const preferred = pickDefaultArtifact(artifacts.value);
    if (preferred) void selectArtifactForPreview(preferred, false);
  }
}

type TabId = 'process' | 'artifacts' | 'status' | 'inputs' | 'reports' | 'work';

const navTabs = computed(() => {
  const artifactsLabel = artifacts.value.length
    ? t('tasks.detail.tab.artifactsCount', { count: artifacts.value.length })
    : t('tasks.detail.tab.artifacts');
  if (guest) {
    return [
      { id: 'artifacts' as const, label: artifactsLabel },
      { id: 'status' as const, label: t('tasks.shared.taskStatus') },
    ];
  }
  const base: Array<{ id: TabId; label: string }> = showDualSurface.value
    ? [
        { id: 'artifacts', label: artifactsLabel },
        { id: 'status', label: t('tasks.shared.taskStatus') },
        { id: 'inputs', label: t('tasks.detail.tab.inputs') },
        { id: 'reports', label: t('tasks.detail.tab.reports') },
      ]
    : [
        { id: 'process', label: t('tasks.detail.tab.process') },
        { id: 'artifacts', label: artifactsLabel },
        { id: 'status', label: t('tasks.shared.taskStatus') },
        { id: 'inputs', label: t('tasks.detail.tab.inputs') },
        { id: 'reports', label: t('tasks.detail.tab.reports') },
      ];
  if (detail.value?.work_item_id && !detail.value.card) base.push({ id: 'work', label: t('tasks.shared.workItemTimeline') });
  return base;
});

function isTabActive(id: 'process' | 'artifacts' | 'status' | 'inputs' | 'reports' | 'work') {
  return showDualSurface.value ? surfaceTab.value === id : tab.value === id;
}

if (!guest) watch(() => [props.workspaceId, props.taskId], () => { busy.value = false; void load(); }, { immediate: true });
watch(() => props.initialTurnId, v => { turn.value = v || ''; });
watch(turn, () => { historicalRevision++; historicalReport.value = null; void refreshHistoricalReport(); });
onMounted(() => {
  narrowQuery?.addEventListener('change', updateNarrow);
  if (guest) return;
  timer = setInterval(() => { void refresh(); }, 5000);
  document.addEventListener('visibilitychange', visible);
});
onUnmounted(() => {
  narrowQuery?.removeEventListener('change', updateNarrow);
  generation++;
  controller.abort();
  revokePreviewImage();
  if (timer) clearInterval(timer);
  document.removeEventListener('visibilitychange', visible);
});
</script>

<template>
  <section
    class="task-detail-panel"
    :class="[presentation, { 'task-drawer-body': taskCenter, 'dual-surface': showDualSurface, 'is-fullscreen': isFullscreen }]"
    :aria-label="t('tasks.detail.aria.panel')"
  >
    <!-- Compact Agent Session Header -->
    <header class="session-topbar">
      <div class="topbar-left">
        <NButton v-if="!guest && isFullscreen" size="small" secondary @click="setFullscreen(false)">
          ← {{ taskCenter ? t('tasks.detail.action.backToList') : t('tasks.detail.action.backToChat') }}
        </NButton>
        <D2EmployeeAvatar
          v-if="detail"
          :name="detail.agent.name"
          :preset="detail.agent.avatar"
          :identity-key="detail.agent.id"
          size="sm"
        />
        <div class="task-summary">
          <div class="title-row">
            <h2>{{ (detail?.title ?? guestTask?.title) || t('tasks.shared.untitledTask') }}</h2>
            <span class="status-badge" :class="primaryPhase">
              {{ primaryStatusLabel }}
            </span>
            <span v-if="guestTask?.permission === 'read'" class="meta-chip">{{ t('common.state.readOnly') }}</span>
            <span v-if="guestTask" class="meta-chip connection-chip">{{ guest?.connection.value || t('tasks.detail.connection.connecting') }}</span>
          </div>
          <div class="sub-row">
            <template v-if="detail">
              <span>{{ detail.agent.name }}</span>
              <span>·</span>
              <span>{{ taskOriginLabel(detail) }}</span>
              <span>·</span>
              <span>{{ sessionStatus(detail.lifecycle) }}</span>
              <template v-if="detail.latest_turn"><span>·</span><span>{{ t('tasks.shared.latestStatus', { status: sessionStatus(detail.latest_turn.status) }) }}</span></template>
              <template v-if="duration"><span>·</span><span>{{ t('tasks.detail.elapsed', { duration }) }}</span></template>
            </template>
            <template v-else>
              <span class="eyebrow">{{ t('tasks.detail.guestEyebrow') }}</span>
            </template>
          </div>
        </div>
      </div>

      <div class="topbar-actions">
        <NButton v-if="narrow && showDualSurface && (guestTask || (detail && !detail.card_facts_only))" size="tiny" secondary
          @click="mobileSurface ? closeMobileSurface() : openMobileSurface()">
          {{ mobileSurface ? t('tasks.detail.action.backToProcess') : t('tasks.detail.action.viewArtifactsAndStatus') }}
        </NButton>
        <template v-if="detail && !detail.card_facts_only">
          <NButton
            v-if="detail.source.chat_session_id && detail.conversation_id && presentation !== 'sidebar'"
            size="tiny"
            secondary
            @click="emit('openSourceConversation', detail.agent.id, detail.conversation_id)"
          >
            {{ t('tasks.detail.action.backToSourceChat') }}
          </NButton>
          <NButton v-if="recordsEditable" size="tiny" secondary :disabled="!canRename || busy" @click="toggleRename">{{ t('tasks.detail.action.rename') }}</NButton>
          <NButton size="tiny" secondary :disabled="!canArchive || busy" @click="action('archive')">{{ t('tasks.detail.action.archive') }}</NButton>
        </template>
        <NButton v-if="!guest && canTrace && detail && !detail.card_facts_only" tag="a" size="tiny" secondary :href="traceLocation(workspaceId, 'task', taskId)">{{ t('tasks.trace.viewTrace') }}</NButton>
        <NButton v-if="!guest && presentation !== 'page'" size="tiny" secondary @click="toggleFullscreen">
          {{ isFullscreen ? t('tasks.detail.action.exitFullscreen') : artifacts.length ? t('tasks.detail.action.enterFullscreenWithCount', { count: artifacts.length }) : t('tasks.detail.action.enterFullscreen') }}
        </NButton>
        <NButton v-if="!guest" size="small" @click="emit('close')">{{ t('tasks.detail.action.close') }}</NButton>
      </div>
    </header>

    <!-- Inline Rename Bar & Lightweight Runtime Banners -->
    <div v-if="renameOpen && recordsEditable && detail" class="rename rename-strip">
      <NInput v-model:value="title" size="small" maxlength="200" :placeholder="t('tasks.detail.rename.placeholder')" />
      <NButton size="small" type="primary" :disabled="!canRename || !title.trim() || busy" @click="action('rename')">{{ t('tasks.detail.rename.save') }}</NButton>
      <NButton size="small" @click="renameOpen = false">{{ t('common.action.cancel') }}</NButton>
    </div>

    <div v-if="visibleError" class="banner error" role="alert">
      {{ visibleError }} <NButton size="tiny" @click="reload">{{ t('tasks.shared.reload') }}</NButton>
    </div>
    <NSkeleton v-if="visibleLoading" text :repeat="4" style="padding: 16px;" />
    <TaskRelatedCards v-if="detail && visibleTaskSpace" :key="workspaceId + ':' + detail.task_id + ':' + visibleTaskSpace"
      :workspace="workspaceId" :space-id="visibleTaskSpace" :task-id="detail.task_id" />

    <template v-if="detail?.card && (detail.inline || detail.card_facts_only)">
      <TaskCard :workspace="workspaceId" :task="detail" @changed="refresh()" />
      <TaskCardComments :key="detail.task_id" :workspace="workspaceId" :task-id="detail.task_id" :version="detail.card.version" :edition="detail.card.edition" :waiting="!!detail.card.waiting_confirmation" @submitted="commandAccepted" />
    </template>
    <template v-else-if="detail || guestTask">
      <div v-if="detail && (detail.execution.queued_input_count || detail.execution.background_process_count === null || detail.execution.background_process_count || detail.latest_turn?.has_unknown_tool_results || planned)" class="runtime-strips">
        <span v-if="detail.execution.queued_input_count" class="strip-pill">{{ t('tasks.detail.strip.queuedInputs', { count: detail.execution.queued_input_count }) }}</span>
        <span v-if="detail.execution.background_process_count === null || detail.execution.background_process_count" class="strip-pill">
          {{ detail.execution.background_process_count === null ? t('tasks.shared.backgroundCheckPending') : t('tasks.detail.strip.backgroundProcesses', { count: detail.execution.background_process_count }) }}
        </span>
        <span v-if="detail.latest_turn?.has_unknown_tool_results" class="strip-pill warn">{{ t('tasks.detail.strip.unknownTools') }}</span>
        <span v-if="planned" class="strip-pill warn" role="status">
          {{ detail.planning_state === 'planned' ? t('tasks.detail.strip.planned') : t('tasks.detail.strip.plannedCanceled') }}
        </span>
      </div>
      <p v-if="actionError" class="banner error" role="alert">{{ actionError }}</p>
      <p v-if="notice" class="banner muted" role="status">{{ notice }}</p>

      <!-- Drawer Single-Column Mode: Only show nav strip when not dual-surface -->
      <nav v-if="!showDualSurface" class="drawer-nav" :aria-label="t('tasks.detail.aria.nav')">
        <button
          v-for="navTab in navTabs"
          :key="navTab.id"
          :aria-current="isTabActive(navTab.id) ? 'page' : undefined"
          @click="selectTab(navTab.id)"
        >
          {{ navTab.label }}
        </button>
      </nav>

      <!-- Main Body: Single-column in Drawer, Dual-column (Sequential Stream + Right Surface) in Fullscreen/Page -->
      <div class="workspace-body" :class="{ 'dual-pane': showDualSurface }">
        <!-- Left / Primary Pane: Sequential Agent Stream -->
        <div v-show="showDualSurface ? !narrow || !mobileSurface : tab === 'process'" class="process">
          <TaskCard v-if="detail?.card" :workspace="workspaceId" :task="detail" @changed="refresh()" />
          <TaskCardComments v-if="detail?.card" :key="detail.task_id" :workspace="workspaceId" :task-id="detail.task_id" :version="detail.card.version" :edition="detail.card.edition" :waiting="!!detail.card.waiting_confirmation" @submitted="commandAccepted" />
          <PublishedTaskImages v-if="!detail?.card && detail?.images?.length" :workspace="workspaceId" :task="detail.task_id" :images="detail.images" />
          <PublishedTaskVideos v-if="!detail?.card && detail?.videos?.length" :workspace="workspaceId" :task="detail.task_id" :videos="detail.videos" />
          <p v-for="v in detail?.video_generations" :key="v.generation_id">{{ t('tasks.detail.videoGeneration', { seconds: v.seconds, status: videoStates[v.status] || v.status }) }}</p>
          <TaskSupplementReceipts v-if="detail" :report="latestReport" />
          <p v-if="detail && taskCenter && detail.actions.supplement?.reason === 'system_managed_input'" class="banner muted">
            {{ t('tasks.detail.systemManagedInput') }}
          </p>
          <ManagerSessionPanel
            v-if="!planned"
            :key="detail?.session_id || 'shared'"
            :workspace="workspaceId"
            :session-id="detail?.session_id || ''"
            :initial-progress="detail?.reported_progress"
            :title="detail?.agent.name || t('tasks.detail.defaultAgentTitle')"
            :read-only="!guest && (!!detail?.card || !canSupplement)"
            :task-center="taskCenter"
            :public-detail="guest"
            :artifacts="artifacts"
            :selected-artifact-id="selectedArtifact?.id"
            :initial-input-text="detail?.initial_input?.text"
            :initial-input-time="detail?.initial_input?.created_at || detail?.created_at"
            :stop-disabled="!!detail?.card || !detail?.actions.stop.allowed"
            :hide-stop="!!detail?.card"
            task
            embedded
            @changed="changed"
            @sent="commandAccepted"
            @stopped="commandAccepted"
            @select-artifact="selectArtifactForPreview"
            @download-artifact="downloadArtifact"
          />
          <div v-if="!showDualSurface && progress" class="drawer-inline-progress">
            <TaskProgressSummary :progress="progress" />
          </div>
        </div>

        <!-- Secondary / Right Surface Pane (Always visible in Dual-Surface; tab-switched in Drawer) -->
        <aside v-show="showDualSurface ? !narrow || mobileSurface : tab !== 'process'" class="surface-pane" :aria-label="t('tasks.detail.aria.surfacePane')">
          <nav v-if="showDualSurface" class="surface-nav" :aria-label="t('tasks.detail.aria.nav')">
            <button
              v-for="navTab in navTabs"
              :key="navTab.id"
              :aria-current="isTabActive(navTab.id) ? 'page' : undefined"
              @click="selectTab(navTab.id)"
            >
              {{ navTab.label }}
            </button>
          </nav>

          <!-- Surface Pane 1: Artifacts & Inline Preview -->
          <div v-if="isTabActive('artifacts')" class="surface-content artifacts-surface">
            <div v-if="!artifacts.length" class="surface-empty">
              <strong>{{ t('tasks.detail.artifacts.emptyTitle') }}</strong>
              <p class="muted">{{ t('tasks.detail.artifacts.emptyBody') }}</p>
            </div>
            <template v-else>
              <div class="artifact-selector-list">
                <div
                  v-for="file in artifacts"
                  :key="file.id"
                  :class="['artifact-row', { active: selectedArtifact?.id === file.id }]"
                >
                  <button type="button" class="artifact-row-select" @click="selectArtifactForPreview(file, false)">
                    <span class="artifact-badge" :class="classifyArtifact(file).kind">{{ classifyArtifact(file).badge }}</span>
                    <span class="artifact-meta">
                      <strong>{{ file.name }}</strong>
                      <small>{{ classifyArtifact(file).label }}<template v-if="file.size != null"> · {{ formatArtifactSize(file.size) }}</template></small>
                    </span>
                  </button>
                  <NButton size="tiny" secondary :loading="downloadBusyId === file.id" @click="downloadArtifact(file)">{{ t('common.action.download') }}</NButton>
                </div>
              </div>

              <section v-if="selectedArtifact" class="artifact-preview-surface" :aria-label="t('tasks.detail.artifacts.previewAria')">
                <header class="preview-header">
                  <div class="preview-title">
                    <strong>{{ selectedArtifact.name }}</strong>
                    <small>{{ classifyArtifact(selectedArtifact).label }}<template v-if="selectedArtifact.size != null"> · {{ formatArtifactSize(selectedArtifact.size) }}</template></small>
                  </div>
                  <div class="preview-toolbar-actions">
                    <div
                      v-if="!previewLoading && !previewError && previewText && (classifyArtifact(selectedArtifact).kind === 'markdown' || classifyArtifact(selectedArtifact).kind === 'csv')"
                      class="preview-mode-switch"
                      role="group"
                      :aria-label="t('tasks.detail.artifacts.viewModeAria')"
                    >
                      <button type="button" :class="{ active: artifactViewMode === 'preview' }" @click="artifactViewMode = 'preview'">{{ t('common.action.preview') }}</button>
                      <button type="button" :class="{ active: artifactViewMode === 'source' }" @click="artifactViewMode = 'source'">{{ t('tasks.detail.artifacts.source') }}</button>
                    </div>
                    <NButton v-if="!previewLoading && !previewError && previewText" size="tiny" secondary @click="copyArtifactContent">{{ t('tasks.detail.artifacts.copyContent') }}</NButton>
                    <NButton size="tiny" type="primary" secondary :loading="downloadBusyId === selectedArtifact.id" @click="downloadArtifact(selectedArtifact)">{{ t('tasks.detail.artifacts.downloadOriginal') }}</NButton>
                  </div>
                </header>
                <div class="preview-body">
                  <NSkeleton v-if="previewLoading" text :repeat="6" />
                  <p v-else-if="previewError" class="error">{{ previewError }}</p>
                  <pre v-else-if="artifactViewMode === 'source' && previewText" class="surface-code-block">{{ previewText }}</pre>
                  <SessionMarkdown v-else-if="classifyArtifact(selectedArtifact).kind === 'markdown'" :text="previewText" />
                  <div v-else-if="classifyArtifact(selectedArtifact).kind === 'csv'" class="csv-preview-wrap">
                    <table v-if="previewCsvRows.length" class="surface-csv-table">
                      <thead>
                        <tr><th v-for="(cell, idx) in previewCsvRows[0]" :key="idx">{{ cell }}</th></tr>
                      </thead>
                      <tbody>
                        <tr v-for="(row, rIdx) in previewCsvRows.slice(1)" :key="rIdx">
                          <td v-for="(cell, cIdx) in row" :key="cIdx">{{ cell }}</td>
                        </tr>
                      </tbody>
                    </table>
                    <p v-else class="muted">{{ t('tasks.detail.artifacts.emptyCsv') }}</p>
                  </div>
                  <pre v-else-if="classifyArtifact(selectedArtifact).kind === 'code'" class="surface-code-block">{{ previewText }}</pre>
                  <div v-else-if="classifyArtifact(selectedArtifact).kind === 'image' && previewImageUrl" class="image-preview-wrap">
                    <img :src="previewImageUrl" :alt="selectedArtifact.name" />
                  </div>
                  <div v-else class="binary-preview-card">
                    <strong>{{ selectedArtifact.name }}</strong>
                    <p class="muted">{{ t('tasks.detail.artifacts.binaryHint') }}</p>
                    <NButton size="small" type="primary" :loading="downloadBusyId === selectedArtifact.id" @click="downloadArtifact(selectedArtifact)">{{ t('tasks.detail.artifacts.downloadNamed', { name: selectedArtifact.name }) }}</NButton>
                  </div>
                </div>
              </section>
            </template>
          </div>

          <!-- Surface Pane 2: Task Status Summary (Keep mounted cleanly in DOM so summary facts remain accessible) -->
          <div v-show="isTabActive('status')" class="surface-content status-surface">
            <div class="surface-card">
              <h3>{{ t('tasks.shared.taskStatusSummary') }}</h3>
              <TaskProgressSummary v-if="progress" :progress="progress" />
              <p v-else class="muted">{{ t('tasks.detail.status.currentPhase', { phase: primaryStatusLabel }) }}</p>
            </div>
            <div v-if="!guest && detail?.card?.handoffs?.length" class="surface-card">
              <h3>{{ t('tasks.detail.handoffs.title') }}</h3>
              <article v-for="handoff in detail.card.handoffs" :key="handoff.id">
                <strong>{{ handoff.from }} → {{ handoff.to }}</strong>
                <small class="muted"> · {{ handoff.state === 'committed' ? t('tasks.detail.handoffs.committed') : handoff.state === 'blocked' ? t('tasks.detail.handoffs.blocked') : handoff.state === 'cancelled' ? t('common.state.cancelled') : t('tasks.detail.handoffs.inProgress') }}</small>
                <p>{{ handoff.facts }}</p>
              </article>
            </div>
            <div v-if="detail" class="surface-card">
              <h3>{{ t('tasks.detail.meta.title') }}</h3>
              <p class="muted">{{ t('tasks.detail.meta.taskId', { id: detail.task_id }) }}<br />{{ t('tasks.detail.meta.createdAt', { time: formatDateTime(detail.created_at) }) }}</p>
              <NButton size="tiny" secondary @click="copyID">{{ t('tasks.detail.meta.copyId') }}</NButton>
              <details v-if="detail.card?.requirements || detail.initial_input?.text" style="margin-top:10px">
                <summary>{{ t('tasks.detail.meta.initialRequirements') }}</summary>
                <SessionMarkdown :text="detail.card?.requirements || detail.initial_input?.text || ''" />
              </details>
              <details v-if="taskCenter && detail.latest_result?.text" style="margin-top:10px">
                <summary>{{ detail.latest_result.truncated ? t('tasks.detail.meta.latestResultSummary') : t('tasks.detail.meta.latestResult') }}</summary>
                <SessionMarkdown :text="detail.latest_result.text" />
              </details>
            </div>
            <p v-if="guest" class="muted guest-boundary-note">
              {{ t('tasks.detail.guestBoundaryNote') }}
            </p>
          </div>

          <!-- Surface Pane 3: Inputs (Web Only) -->
          <div v-if="!guest && isTabActive('inputs')" class="surface-content records">
            <p v-if="!inputs.length" class="muted">{{ t('tasks.detail.inputs.empty') }}</p>
            <article v-for="i in inputs" :key="i.id">
              <strong>{{ t('tasks.detail.inputs.heading', { seq: i.seq, status: sessionStatus(i.status) }) }}</strong>
              <small>{{ i.confirmation_request_id ? t('tasks.detail.inputs.mode.confirmation') : i.delivery_mode === 'steer' ? t('tasks.detail.inputs.mode.steer') : t('tasks.detail.inputs.mode.nextTurn') }}</small>
              <SessionMarkdown :text="i.text" />
              <p v-if="i.rejection_reason || i.cancel_reason" class="muted">{{ i.rejection_reason || i.cancel_reason }}</p>
              <NButton v-if="canWithdraw(i)" size="tiny" :disabled="busy" @click="action('withdraw', i.id)">{{ t('tasks.detail.inputs.withdraw') }}</NButton>
            </article>
            <NButton v-if="inputCursor" size="small" :disabled="busy" @click="more('inputs')">{{ t('tasks.detail.inputs.loadMore') }}</NButton>
          </div>

          <!-- Surface Pane 4: Reports (Web Only) -->
          <div v-if="!guest && isTabActive('reports') && detail" class="surface-content records">
            <p v-if="!detail.source.chat_session_id" class="muted">{{ t('tasks.detail.reports.noSourceChat') }}</p>
            <p v-else class="muted">{{ t('tasks.detail.reports.hint') }}</p>
            <p v-if="!visibleReports.length" class="muted">{{ t('tasks.detail.reports.empty') }}</p>
            <article v-for="r in visibleReports" :key="r.source_input_id">
              <strong>{{ r.source_turn_id ? t('tasks.detail.reports.kind.turn') : t('tasks.detail.reports.kind.unexecuted') }} · {{ sessionStatus(r.outcome) }}</strong>
              <p>{{ reportStatus[r.status] || r.status }}</p>
              <p v-if="r.reason" class="warning">{{ r.reason }}</p>
              <p v-if="r.target" class="muted">
                {{ t('tasks.detail.reports.targetInput', { status: sessionStatus(r.target.input_status) }) }}<br />
                {{ t('tasks.detail.reports.targetContext', { state: r.target.context_state === 'committed' ? t('tasks.detail.reports.contextCommitted') : r.target.context_state || t('tasks.detail.reports.contextUnknown') }) }}<br />
                {{ t('tasks.detail.reports.targetTurn', { status: sessionStatus(r.target.turn_status || undefined) }) }}
              </p>
              <TaskSupplementReceipts :report="r" />
            </article>
            <NButton v-if="reportCursor" size="small" :disabled="busy" @click="more('reports')">{{ t('tasks.detail.reports.loadMore') }}</NButton>
          </div>

          <!-- Surface Pane 5: Work Item Timeline (Web Only) -->
          <div v-if="!guest && isTabActive('work') && detail?.work_item_id" class="surface-content records">
            <NButton v-if="taskCenter" size="tiny" secondary style="margin-bottom: 10px;" @click="emit('openWork', detail.work_item_id)">{{ t('tasks.detail.work.openBoard') }}</NButton>
            <WorkItemTimeline :workspace="workspaceId" :item-id="detail.work_item_id" />
          </div>
        </aside>
      </div>
    </template>
  </section>
</template>

<style scoped>
.task-detail-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 420px;
  min-width: 0;
  background: var(--id-bg-surface);
  color: var(--id-text-primary);
}
.task-detail-panel.sidebar.is-fullscreen {
  position: fixed;
  inset: 0;
  z-index: 1200;
  width: 100vw;
  height: 100dvh;
}
.session-topbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--id-border-subtle);
  background: var(--id-bg-surface);
  flex-wrap: wrap;
}
.topbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1 1 18rem;
}
.task-summary {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.title-row h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.35;
  overflow-wrap: anywhere;
}
.sub-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--id-text-muted);
}
.status-badge {
  display: inline-flex;
  align-items: center;
  white-space: nowrap;
  padding: 2px 8px;
  border-radius: var(--id-radius-pill);
  font-size: 11px;
  font-weight: 500;
  background: var(--id-bg-muted);
  color: var(--id-text-secondary);
  border: 1px solid var(--id-border-subtle);
}
.status-badge.running,
.status-badge.queued,
.status-badge.preparing_environment,
.status-badge.background_active,
.status-badge.waiting_resume {
  background: var(--id-status-info-soft);
  color: var(--id-status-info);
  border-color: var(--id-status-info-border);
}
.status-badge.completed, .status-badge.success {
  background: var(--id-status-success-soft);
  color: var(--id-status-success);
  border-color: var(--id-status-success-border);
}
.status-badge.waiting_confirmation,
.status-badge.waiting_for_confirmation,
.status-badge.preparing_confirmation,
.status-badge.waiting_handoff,
.status-badge.waiting_for_handoff,
.status-badge.waiting_acceptance,
.status-badge.waiting_for_action,
.status-badge.stopping,
.status-badge.engine_recovery_pending {
  background: var(--id-status-warning-soft);
  color: var(--id-status-warning);
  border-color: var(--id-status-warning-border);
}
.status-badge.failed,
.status-badge.handoff_failed,
.status-badge.blocked,
.status-badge.interrupted,
.status-badge.rejected {
  background: var(--id-status-danger-soft);
  color: var(--id-status-danger);
  border-color: var(--id-status-danger-border);
}
.meta-chip {
  padding: 2px 7px;
  border-radius: var(--id-radius-pill);
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  font-size: 11px;
  color: var(--id-text-secondary);
}
.topbar-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.rename-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-bottom: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
}
.rename-strip .n-input {
  max-width: 360px;
}
.runtime-strips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 6px 16px;
  background: var(--id-bg-subtle);
  border-bottom: 1px solid var(--id-border-subtle);
}
.strip-pill {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: var(--id-radius-sm);
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  color: var(--id-text-secondary);
}
.strip-pill.warn {
  color: var(--id-status-warning);
  border-color: var(--id-status-warning-border);
  background: var(--id-status-warning-soft);
}
.banner {
  margin: 0;
  padding: 6px 16px;
  font-size: 12px;
  border-bottom: 1px solid var(--id-border-subtle);
}
.error { color: var(--id-status-danger); }
.warning { color: var(--id-status-warning); }
.muted, .eyebrow, small { font-size: 12px; color: var(--id-text-muted); }

nav {
  display: flex;
  gap: 4px;
  padding: 0 14px;
  border-bottom: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
  flex-wrap: wrap;
}
nav button {
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
  padding: 10px 8px;
  cursor: pointer;
  color: var(--id-text-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
}
nav button[aria-current=page] {
  border-color: var(--id-accent-primary);
  color: var(--id-accent-primary);
  font-weight: 600;
}

.workspace-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.workspace-body.dual-pane {
  flex-direction: row;
}
.process {
  display: flex;
  flex-direction: column;
  flex: 1.35;
  min-width: 0;
  min-height: 0;
}
.process :deep(.session-panel) {
  border: 0;
  border-radius: 0;
  min-height: 260px;
}
.drawer-inline-progress {
  padding: 8px 16px;
  border-top: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
}

.surface-pane {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--id-bg-surface);
}
.workspace-body.dual-pane .surface-pane {
  width: clamp(340px, 40%, 540px);
  flex: none;
  border-left: 1px solid var(--id-border-subtle);
}
.surface-content {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.surface-empty {
  margin: auto;
  text-align: center;
  max-width: 280px;
}
.surface-empty strong {
  display: block;
  margin-bottom: 6px;
  font-size: 13px;
}
.artifact-selector-list {
  display: flex;
  flex-direction: row;
  flex-wrap: nowrap;
  overflow-x: auto;
  gap: 6px;
  flex-shrink: 0;
  padding-bottom: 2px;
}
.artifact-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px;
  border-radius: var(--id-radius-md);
  border: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
  flex: 0 0 auto;
  max-width: 240px;
  transition: border-color var(--id-transition-fast), background-color var(--id-transition-fast);
}
.artifact-row.active {
  border-color: var(--id-accent-primary);
  background: var(--id-accent-primary-soft);
}
.artifact-row-select {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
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
  min-width: 32px;
  text-align: center;
  padding: 2px 5px;
  border-radius: 5px;
  font-family: var(--id-font-mono);
  font-size: 10px;
  font-weight: 700;
  background: var(--id-bg-muted);
  color: var(--id-text-secondary);
  border: 1px solid var(--id-border-subtle);
}
.artifact-badge.markdown { background: var(--id-accent-primary-soft); color: var(--id-accent-primary); border-color: var(--id-accent-primary-border); }
.artifact-badge.csv { background: var(--id-status-success-soft); color: var(--id-status-success); border-color: var(--id-status-success-border); }
.artifact-badge.code { background: var(--id-status-info-soft); color: var(--id-status-info); border-color: var(--id-status-info-border); }
.artifact-badge.image { background: var(--id-status-warning-soft); color: var(--id-status-warning); border-color: var(--id-status-warning-border); }
.artifact-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.artifact-meta strong {
  font-size: 12px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.artifact-meta small {
  font-size: 10px;
  white-space: nowrap;
}

.artifact-preview-surface {
  flex: 1;
  min-height: 220px;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--id-border-subtle);
  border-radius: 10px;
  background: var(--id-bg-subtle);
  overflow: hidden;
}
.preview-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--id-border-subtle);
  background: var(--id-bg-surface);
  flex-wrap: wrap;
}
.preview-toolbar-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.preview-mode-switch {
  display: inline-flex;
  padding: 2px;
  border-radius: var(--id-radius-sm);
  border: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
}
.preview-mode-switch button {
  border: 0;
  background: transparent;
  padding: 2px 8px;
  border-radius: 3px;
  font: inherit;
  font-size: 11px;
  color: var(--id-text-secondary);
  cursor: pointer;
}
.preview-mode-switch button.active {
  background: var(--id-bg-surface);
  color: var(--id-text-primary);
  font-weight: 600;
  box-shadow: var(--id-shadow-xs);
}
.preview-title {
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.preview-title strong {
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.preview-title small {
  font-size: 11px;
}
.preview-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 14px;
}
.surface-code-block {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font: 12px/1.65 var(--id-font-mono);
  color: var(--id-text-primary);
}
.csv-preview-wrap {
  overflow: auto;
}
.surface-csv-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.surface-csv-table th, .surface-csv-table td {
  padding: 6px 10px;
  border-bottom: 1px solid var(--id-border-subtle);
  text-align: left;
  white-space: nowrap;
}
.surface-csv-table th {
  background: var(--id-bg-surface);
  font-weight: 600;
  color: var(--id-text-secondary);
}
.image-preview-wrap {
  display: flex;
  justify-content: center;
  align-items: center;
}
.image-preview-wrap img {
  max-width: 100%;
  max-height: 460px;
  border-radius: 8px;
  border: 1px solid var(--id-border-subtle);
}
.binary-preview-card {
  padding: 20px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.surface-card {
  padding: 12px 14px;
  border-radius: var(--id-radius-lg);
  border: 1px solid var(--id-border-subtle);
  background: var(--id-bg-subtle);
}
.surface-card h3 {
  margin: 0 0 8px;
  font-size: 13px;
  font-weight: 600;
}
.records article {
  border-bottom: 1px solid var(--id-border-subtle);
  padding: 12px 0;
  overflow-wrap: anywhere;
}
.records strong { font-size: 13px; }
.records small { display: block; margin: 4px 0; }
.guest-boundary-note {
  padding: 10px 12px;
  border-radius: var(--id-radius-md);
  border: 1px dashed var(--id-border-subtle);
  background: var(--id-bg-subtle);
  line-height: 1.6;
}
summary { cursor: pointer; font-size: 12px; }
button:focus-visible, summary:focus-visible { outline: 2px solid var(--id-accent-primary); outline-offset: 2px; }

@media (max-width: 960px) {
  .workspace-body.dual-pane {
    flex-direction: column;
  }
  .workspace-body.dual-pane .surface-pane {
    width: 100%;
    flex: 1;
    border-left: 0;
    border-top: 1px solid var(--id-border-subtle);
  }
}
</style>
