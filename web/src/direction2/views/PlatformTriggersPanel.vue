<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NCheckbox, NCheckboxGroup, NDrawer, NDrawerContent, NForm, NFormItem, NInput, NInputNumber, NModal, NSelect, NSkeleton, NTab, NTabs, NTag, useDialog } from 'naive-ui';
import { D2ApiError } from '../api/client';
import TriggerCronEditor from './TriggerCronEditor.vue';
import { describeCron } from './trigger-cron';
import { scheduleRunReason, scheduleExecutionStatus } from './schedule-run-labels';
import TraceEntryActions from '../components/TraceEntryActions.vue';
import { triggersApi, triggerLabel, type Trigger, type TriggerWrite, type TriggerCredential, type TriggerEvent, type TriggerTarget, type TriggerNotification } from '../api/triggers';
import PlatformChatSchedulesPanel from './PlatformChatSchedulesPanel.vue';
import PlatformIdentityPicker from '../components/PlatformIdentityPicker.vue';
import WebhookCopyField from '../components/WebhookCopyField.vue';
import type { EventSource } from '../api/triggers';
import type { SelectionCandidate } from '../api/selectors';
import { useDraftClose } from '../composables/useResourcePanel';
import { formatDateTime, t } from '../i18n';

const props = defineProps<{ workspace: string; employeeId: string; canManage: boolean; canTrace?: boolean; hideBackButton?: boolean }>();
const emit = defineEmits<{ close: [] }>(), dialog = useDialog();
const items = ref<Trigger[]>([]), loading = ref(false), busy = ref(false), denied = ref(false), error = ref(''), notice = ref('');
const editor = ref(false), existing = ref<Trigger>(), baseline = ref('');
const fresh = (): TriggerWrite => ({
  name: t('triggers.defaultName'),
  notification_targets: [],
  kind: 'schedule',
  enabled: true,
  config: { cron: '0 9 * * *', description: '', businessKey: { mode: 'empty' } },
  allowed_actions: ['create_task']
});
const form = ref<TriggerWrite>(fresh());
const scheduleTab = ref<'schedule' | 'webhook' | 'chat'>('schedule');
const visibleItems = computed(() => items.value.filter(row => row.kind === scheduleTab.value && row.config.action !== 'send_message'));
const needsGitLabSetup = computed(() => !existing.value && form.value.config.source === 'gitlab');
const saveEnabled = computed(() => form.value.enabled && !needsGitLabSetup.value);
const sources = computed(() => [
  { label: t('triggers.source.github'), value: 'github' },
  { label: t('triggers.source.gitlab'), value: 'gitlab' },
  { label: t('triggers.source.gitlabToken'), value: 'gitlab_token' },
  { label: t('triggers.source.custom'), value: 'custom' }
]);
const kindOptions = computed(() => [
  { label: t('triggers.editor.type.schedule'), value: 'schedule' },
  { label: t('triggers.tag.externalEvent'), value: 'event' },
  { label: t('triggers.editor.type.generic'), value: 'generic' },
  { label: t('triggers.editor.type.githubIssue'), value: 'github_issue' }
]);
function sourceChanged(source: EventSource) {
  form.value.config = { adapter: 'event', source, prompt: form.value.config.prompt ?? '' };
}
const eventSample = ref(''), sampleEventName = ref('push');
const eventPreview = computed(() => {
  const bytes = new TextEncoder().encode(eventSample.value).length;
  const metadata = { source: form.value.config.source, event: form.value.config.source === 'custom' ? '' : sampleEventName.value, content_type: 'application/json', method: 'POST', size_bytes: bytes };
  let body = JSON.stringify(eventSample.value);
  try { JSON.parse(eventSample.value); body = eventSample.value; } catch { /* Plain text stays a JSON string. */ }
  const data = bytes <= 8192
    ? '{"metadata":' + JSON.stringify(metadata) + ',"body":' + body + '}'
    : JSON.stringify({ metadata: { ...metadata, file: t('triggers.eventPreview.overflowFile') } });
  return t('triggers.eventPreview.header') + '\n' + data + '\n\n' + t('triggers.eventPreview.instructions') + '\n' + (form.value.config.prompt || '');
});
const selected = ref<Trigger>(), events = ref<TriggerEvent[]>([]), credentials = ref<TriggerCredential[]>([]), secret = ref<TriggerCredential>();
const eventError = ref(''), recordsLoading = ref(false), detailLoading = ref(false), cursor = ref(''), next = ref<string | null>(null), previous = ref<string[]>([]);
const credentialConfirming = ref(false);
const hasActiveCredential = computed(() => credentials.value.some(c => c.status === 'active'));
const selectedSource = computed(() => sources.value.find(s => s.value === selected.value?.config.source)?.label);
const signingToken = ref('');
watch(() => selected.value?.id, () => { signingToken.value = ''; });
async function importSigningToken() {
  const hook = selected.value, d = detailGeneration;
  if (!allowed.value || busy.value || !hook || !signingToken.value) return;
  busy.value = true;
  try {
    const saved = await triggersApi.importCredential(props.workspace, props.employeeId, hook.id, signingToken.value.trim(), detailController.signal);
    if (d !== detailGeneration) return;
    credentials.value = [saved, ...credentials.value];
    signingToken.value = '';
    notice.value = t('triggers.notice.credentialSaved');
  } catch (e) { if (d === detailGeneration) fail(e); }
  finally { if (d === detailGeneration) busy.value = false; }
}
async function enableEventHook(token?: string) {
  const hook = selected.value, d = detailGeneration;
  if (!hook || hook.enabled || !allowed.value || busy.value || detailLoading.value) return;
  const { name, kind, config, allowed_actions, notification_targets } = hook;
  busy.value = true;
  try {
    const updated = await triggersApi.save(props.workspace, props.employeeId, {
      name, kind, config, allowed_actions, notification_targets, enabled: true,
      ...(token ? { signing_token: token } : {})
    }, detailController.signal, hook);
    if (d !== detailGeneration) return;
    selected.value = updated;
    signingToken.value = '';
    notice.value = t('triggers.notice.enabled');
    busy.value = false;
    void load();
    void detail(updated);
  } catch (e) { if (d === detailGeneration) fail(e); }
  finally { if (d === detailGeneration) busy.value = false; }
}
function isLocalAddress(endpoint: string) {
  const url = new URL(endpoint, window.location.origin);
  return ['localhost', '127.0.0.1', '[::1]'].includes(url.hostname);
}
let credentialDialogEpoch = 0;
let editGeneration = 0, targetRead = 0, eventRead = 0, generation = 0, read = 0, detailGeneration = 0;
let controller = new AbortController(), detailController = new AbortController();
const targets = ref<TriggerTarget[]>([]), targetsLoading = ref(false), targetsError = ref(''), targetsTruncated = ref(false);
const notifications = ref<TriggerNotification[]>([]), notificationsTruncated = ref(false);
function providerLabel(provider: string): string {
  return ({
    web: t('common.channel.web'),
    feishu: t('common.channel.feishu'),
    dingtalk: t('common.channel.dingtalk'),
    wecom: t('triggers.provider.wecom')
  } as Record<string, string>)[provider] || provider;
}
const targetIDs = computed({
  get: () => form.value.notification_targets.map(item => item.conversation_id),
  set: (ids: string[]) => { form.value.notification_targets = ids.map(conversation_id => ({ conversation_id })); }
});
const targetOptions = computed(() => {
  const opts = targets.value.map(item => ({
    value: item.conversation_id,
    label: `${providerLabel(item.provider)} · ${item.label || item.conversation_id}`
  }));
  for (const id of targetIDs.value) if (!opts.some(item => item.value === id)) opts.push({ value: id, label: t('triggers.target.unresolved', { id }) });
  return opts;
});
const deliveryLabel = (v: string) => ({
  sent: t('triggers.delivery.sent'),
  unknown: t('triggers.delivery.unknown'),
  failed: t('triggers.delivery.failed'),
  accepted: t('triggers.delivery.accepted'),
  queued: t('triggers.delivery.queued'),
  leased: t('triggers.delivery.leased'),
  sending: t('triggers.delivery.sending'),
  pending: t('common.state.pending'),
  cancelled: t('common.state.cancelled')
} as Record<string, string>)[v] || v;
const contextStatusLabel = (v: string) => ({
  pending: t('triggers.context.pending'),
  admitted: t('triggers.context.admitted'),
  unavailable: t('triggers.context.unavailable'),
  suppressed: t('triggers.context.suppressed')
} as Record<string, string>)[v] || v;
function notificationTargetLabel(conversationId: string) {
  const match = targets.value.find(item => item.conversation_id === conversationId);
  if (!match) return t('triggers.target.groupFallback', { id: conversationId });
  return t('triggers.target.groupResolved', {
    provider: providerLabel(match.provider),
    label: match.label || conversationId,
    id: conversationId
  });
}
async function loadTargets() {
  const g = generation, e = editGeneration, rn = ++targetRead; targetsLoading.value = true; targetsError.value = '';
  try {
    const r = await triggersApi.targets(props.workspace, props.employeeId, controller.signal);
    if (g !== generation || e !== editGeneration || rn !== targetRead) return;
    targets.value = r.items; targetsTruncated.value = r.truncated;
  } catch (err) {
    if (g === generation && e === editGeneration && rn === targetRead) {
      targetsError.value = text(err);
      if (err instanceof D2ApiError && [401, 403].includes(err.status)) fail(err);
    }
  } finally { if (g === generation && e === editGeneration && rn === targetRead) targetsLoading.value = false; }
}
async function addCandidate(c: SelectionCandidate) {
  if (!allowed.value || busy.value || targetsLoading.value || targetsError.value || !c.selectable || !c.ref.id) return;
  const g = generation, e = editGeneration; busy.value = true; error.value = '';
  try {
    const r = await triggersApi.resolveCandidate(props.workspace, props.employeeId, c.ref.provider, c.ref.id, controller.signal);
    if (g !== generation || e !== editGeneration || !editor.value || denied.value) return;
    if (!r.conversation_id) throw new Error(t('triggers.error.invalidGroupConversation'));
    if (!targetIDs.value.includes(r.conversation_id)) form.value.notification_targets.push({ conversation_id: r.conversation_id });
    if (!targets.value.some(item => item.conversation_id === r.conversation_id)) {
      targets.value.push({ conversation_id: r.conversation_id, provider: c.ref.provider, label: c.name || c.ref.external_id });
    }
  } catch (err) { if (g === generation && e === editGeneration) fail(err); }
  finally { if (g === generation) busy.value = false; }
}

const dirty = computed(() => JSON.stringify(form.value) !== baseline.value);
const allowed = computed(() => props.canManage && !denied.value);
const actionLabels = computed<Record<string, string>>(() => ({
  create_task: t('triggers.action.createTask'),
  supplement_task: t('triggers.action.supplementTask'),
  cancel_task: t('triggers.action.cancelTask'),
  send_message: t('triggers.action.sendMessage')
}));
const modes = computed(() => [
  { label: t('triggers.businessKey.mode.empty'), value: 'empty' },
  { label: t('triggers.businessKey.mode.fixed'), value: 'fixed' },
  { label: t('triggers.businessKey.mode.period'), value: 'period' }
]);
const periods = computed(() => [
  { value: 'minute', label: t('triggers.businessKey.period.minute') },
  { value: 'hour', label: t('triggers.businessKey.period.hour') },
  { value: 'day', label: t('triggers.businessKey.period.day') },
  { value: 'week', label: t('triggers.businessKey.period.week') },
  { value: 'month', label: t('triggers.businessKey.period.month') },
  { value: 'year', label: t('triggers.businessKey.period.year') }
]);
function text(e: unknown) { return e instanceof Error ? e.message : t('triggers.error.requestFailed'); }
function fail(e: unknown) {
  error.value = text(e);
  if (e instanceof D2ApiError && [401, 403].includes(e.status)) {
    denied.value = true; ++generation; ++detailGeneration; controller.abort(); detailController.abort();
    items.value = []; selected.value = undefined; secret.value = undefined; credentials.value = []; events.value = [];
    editor.value = false; ++editGeneration; targets.value = []; notifications.value = [];
    busy.value = false; loading.value = false; detailLoading.value = false; recordsLoading.value = false;
  }
}
async function load() {
  if (!allowed.value) return;
  const g = generation, r = ++read; loading.value = true; error.value = '';
  try {
    const v = await triggersApi.list(props.workspace, props.employeeId, controller.signal);
    if (g !== generation || r !== read) return;
    items.value = v.items;
  } catch (e) { if (g === generation && r === read) fail(e); }
  finally { if (g === generation && r === read) loading.value = false; }
}
function discard() {
  ++editGeneration; editor.value = false; targetsLoading.value = false;
  error.value = '';
  existing.value = undefined; form.value = fresh(); baseline.value = JSON.stringify(form.value);
}
const closeEditor = useDraftClose(t('triggers.draftLabel'), editor, dirty, busy, discard, save);
function open(row?: Trigger) {
  if (!allowed.value || busy.value) return;
  eventSample.value = '';
  sampleEventName.value = 'push';
  ++editGeneration; existing.value = row;
  form.value = row ? JSON.parse(JSON.stringify({ name: row.name || t('triggers.fallbackName'), kind: row.kind, enabled: row.enabled, config: row.config, allowed_actions: row.allowed_actions, notification_targets: row.notification_targets || [] })) : fresh();
  if (!row && scheduleTab.value === 'webhook') {
    form.value.kind = 'webhook';
    sourceChanged('custom');
  }
  baseline.value = JSON.stringify(form.value); editor.value = true; error.value = ''; notice.value = ''; secret.value = undefined;
  void loadTargets();
}
function kind(v: 'schedule' | 'generic' | 'github_issue' | 'event') {
  form.value.kind = v === 'schedule' ? 'schedule' : 'webhook';
  if (v === 'event') {
    form.value.config = { adapter: v, source: 'github', prompt: '' };
  } else {
    form.value.config = v === 'schedule' ? fresh().config : { adapter: v };
  }
  form.value.allowed_actions = ['create_task'];
}
function keyMode(v: 'empty' | 'fixed' | 'period') {
  form.value.config.businessKey = v === 'fixed' ? { mode: v, value: '' } : v === 'period' ? { mode: v, period: 'day' } : { mode: v };
}
async function save() {
  if (!allowed.value || busy.value || targetsLoading.value || !!targetsError.value) return false;
  if (!form.value.name.trim()) { error.value = t('triggers.error.nameRequired'); return false; }
  if (form.value.config.adapter === 'event' && !form.value.config.prompt?.trim()) {
    error.value = t('triggers.error.promptRequired'); return false;
  }
  if (form.value.config.action === 'send_message' && !form.value.notification_targets.length) { error.value = t('triggers.error.reminderTargetRequired'); return false; }
  const g = generation, w = props.workspace, a = props.employeeId, row = existing.value;
  busy.value = true; error.value = ''; notice.value = '';
  try {
    const config = { ...form.value.config };
    if (form.value.kind === 'schedule') delete config.timezone;
    const { initial_credential, ...result } = await triggersApi.save(w, a, { ...form.value, config, enabled: saveEnabled.value, name: form.value.name.trim() }, controller.signal, row);
    if (g !== generation) return false;
    scheduleTab.value = form.value.kind;
    discard();
    notice.value = row ? t('triggers.notice.saved') : result.enabled ? t('triggers.notice.createdEnabled') : t('triggers.notice.createdDisabled');
    void load();
    void detail(result, initial_credential);
    return true;
  } catch (e) {
    if (g === generation) {
      fail(e);
      if (!denied.value) error.value += t('triggers.error.noAutoRetrySuffix');
    }
    return false;
  } finally { if (g === generation) busy.value = false; }
}
async function detail(row: Trigger, initialCredential?: TriggerCredential) {
  if ((busy.value && !notice.value) || !allowed.value) return;
  const g = generation, d = ++detailGeneration;
  detailController.abort(); detailController = new AbortController();
  if (selected.value?.id !== row.id || initialCredential) secret.value = initialCredential;
  selected.value = row; notifications.value = []; credentials.value = []; events.value = [];
  cursor.value = ''; next.value = null; previous.value = []; eventError.value = ''; detailLoading.value = true;
  try {
    const current = await triggersApi.get(props.workspace, props.employeeId, row.id, detailController.signal);
    if (g !== generation || d !== detailGeneration) return;
    selected.value = current;
    await records();
    if (g !== generation || d !== detailGeneration || denied.value) return;
    const ns = await triggersApi.notifications(props.workspace, props.employeeId, row.id, detailController.signal);
    if (g !== generation || d !== detailGeneration) return;
    notifications.value = ns.items; notificationsTruncated.value = ns.truncated;
    if (current.kind === 'webhook') {
      const r = await triggersApi.credentials(props.workspace, props.employeeId, row.id, detailController.signal);
      if (g !== generation || d !== detailGeneration) return;
      credentials.value = r.items;
    }
  } catch (e) { if (g === generation && d === detailGeneration) fail(e); }
  finally { if (g === generation && d === detailGeneration) detailLoading.value = false; }
}
async function records() {
  if (!selected.value || !allowed.value) return;
  const g = generation, d = detailGeneration, rn = ++eventRead, id = selected.value.id;
  eventError.value = ''; recordsLoading.value = true;
  try {
    const r = await triggersApi.events(props.workspace, props.employeeId, id, cursor.value, detailController.signal);
    if (g !== generation || d !== detailGeneration || rn !== eventRead) return;
    if (r.next_cursor && (r.next_cursor === cursor.value || previous.value.includes(r.next_cursor))) throw new Error(t('triggers.error.duplicateEventCursor'));
    events.value = r.items; next.value = r.next_cursor;
  } catch (e) {
    if (g === generation && d === detailGeneration) { if (rn !== eventRead) return; eventError.value = text(e); fail(e); }
  } finally { if (g === generation && d === detailGeneration && rn === eventRead) recordsLoading.value = false; }
}
function page(forward: boolean) {
  if (busy.value || detailLoading.value || recordsLoading.value) return;
  if (forward && next.value) { previous.value.push(cursor.value); cursor.value = next.value; }
  else if (!forward && previous.value.length) cursor.value = previous.value.pop() || '';
  void records();
}
function credential(key?: string) {
  if (!selected.value || busy.value || credentialConfirming.value || !allowed.value) return;
  credentialConfirming.value = true;
  const token = ++credentialDialogEpoch;
  const target = selected.value.id, g = generation, d = detailGeneration;
  dialog.warning({
    style: { width: 'min(446px, 94vw)' },
    onAfterLeave: () => { if (token === credentialDialogEpoch) credentialConfirming.value = false; },
    title: key ? t('triggers.credential.revokeTitle') : t('triggers.credential.createTitle'),
    content: key ? t('triggers.credential.revokeContent') : t('triggers.credential.createContent'),
    positiveText: key ? t('triggers.credential.confirmRevoke') : t('triggers.credential.confirmCreate'),
    negativeText: t('common.action.cancel'),
    onPositiveClick: async () => {
      if (busy.value || token !== credentialDialogEpoch || g !== generation || d !== detailGeneration || selected.value?.id !== target || !allowed.value) return;
      busy.value = true; error.value = '';
      try {
        if (key) {
          await triggersApi.revokeCredential(props.workspace, props.employeeId, target, key, detailController.signal);
          if (d === detailGeneration && secret.value?.key_id === key) secret.value = undefined;
        }
        else {
          const result = await triggersApi.createCredential(props.workspace, props.employeeId, target, detailController.signal);
          if (g !== generation || d !== detailGeneration) return;
          secret.value = result;
        }
        if (g !== generation || d !== detailGeneration || denied.value) return;
        const r = await triggersApi.credentials(props.workspace, props.employeeId, target, detailController.signal);
        if (g !== generation || d !== detailGeneration) return;
        credentials.value = r.items; notice.value = key ? t('triggers.notice.credentialRevoked') : t('triggers.notice.credentialCreated');
      } catch (e) { if (g === generation && d === detailGeneration) fail(e); }
      finally { if (g === generation) busy.value = false; }
    }
  });
}
function closeDetail() {
  if (busy.value || credentialConfirming.value) return;
  ++detailGeneration;
  detailController.abort();
  selected.value = undefined;
  secret.value = undefined;
  error.value = '';
  notice.value = '';
  detailLoading.value = false;
  recordsLoading.value = false;
}
function close() {
  if (busy.value) return;
  if (editor.value) { closeEditor(); return; }
  secret.value = undefined; emit('close');
}
function reset() {
  ++credentialDialogEpoch; credentialConfirming.value = false; ++generation; ++detailGeneration;
  controller.abort(); detailController.abort(); controller = new AbortController(); detailController = new AbortController();
  items.value = []; selected.value = undefined; events.value = []; credentials.value = []; secret.value = undefined;
  denied.value = false; busy.value = false; loading.value = false; detailLoading.value = false;
  error.value = ''; notice.value = ''; targets.value = []; targetsError.value = ''; targetsLoading.value = false;
  notifications.value = []; discard(); void load();
}
watch(() => [props.workspace, props.employeeId, props.canManage], reset, { immediate: true });
onUnmounted(() => { ++generation; ++detailGeneration; controller.abort(); detailController.abort(); secret.value = undefined; });
</script>

<template>
  <section class="tab-panel-inner">
    <NTabs v-if="allowed" v-model:value="scheduleTab" type="segment" size="small" style="margin-bottom: 12px">
      <NTab name="schedule" :disabled="busy || editor || !!selected">{{ t('triggers.tabs.schedule') }}</NTab>
      <NTab name="webhook" :disabled="busy || editor || !!selected">{{ t('triggers.tabs.webhook') }}</NTab>
      <NTab name="chat" :disabled="busy || editor || !!selected">{{ t('triggers.tabs.chat') }}</NTab>
    </NTabs>
    <template v-if="allowed && scheduleTab === 'chat'">
      <NButton v-if="!hideBackButton" size="small" quaternary @click="close">{{ t('triggers.action.backToEmployees') }}</NButton>
      <PlatformChatSchedulesPanel :workspace="workspace" :employee-id="employeeId" />
    </template>
    <template v-else>
    <div class="panel-desc-bar">
      <span v-if="scheduleTab === 'schedule'">{{ t('triggers.desc.schedule') }}</span>
      <span v-else>{{ t('triggers.desc.webhook') }}</span>
      <div class="btn-group">
        <NButton v-if="!hideBackButton" size="small" quaternary :disabled="busy" @click="close">{{ t('triggers.action.backToEmployees') }}</NButton>
        <template v-if="allowed">
          <NButton size="small" secondary :disabled="busy || editor || loading" @click="load">{{ t('triggers.action.refresh') }}</NButton>
          <NButton size="small" type="primary" :disabled="busy || editor || items.length >= 100" @click="open()">{{ t('triggers.action.create') }}</NButton>
        </template>
      </div>
    </div>
    <NAlert v-if="!allowed" type="warning">{{ t('triggers.alert.adminRequired') }}</NAlert>
    <NAlert v-if="error && (!allowed || (!editor && !selected))" type="error">{{ error }}</NAlert>
    <NAlert v-if="notice && allowed && !editor && !selected" type="success">{{ notice }}</NAlert>

    <template v-if="allowed">
      <NSkeleton v-if="loading" text :repeat="3" />
      <div v-else-if="!visibleItems.length && !error" class="empty-channel-box">
        <p>{{ t('triggers.empty.text') }}</p>
        <NButton size="small" type="primary" :disabled="busy || editor" @click="open()">{{ t('triggers.empty.action') }}</NButton>
      </div>
      <div v-else class="trigger-list">
        <article v-for="item in visibleItems" :key="item.id" class="ch-section trigger-card">
          <div class="cs-header-flex">
            <div class="trigger-title-group">
              <h3 class="cs-title">{{ item.name || t('triggers.fallbackName') }}</h3>
              <NTag v-if="item.kind === 'schedule'" size="tiny" type="info" round>{{ t('triggers.tag.scheduleCron') }}</NTag>
              <NTag v-else-if="item.config.adapter === 'github_issue'" size="tiny" type="success" round>{{ t('triggers.tag.githubIssue') }}</NTag>
              <NTag v-else-if="item.config.adapter === 'event'" size="tiny" type="success" round>{{ t('triggers.tag.externalEvent') }}</NTag>
              <NTag v-else size="tiny" type="warning" round>{{ t('triggers.tag.webhookHmac') }}</NTag>
              <NTag v-for="action in item.allowed_actions" :key="action" size="tiny" type="info">{{ actionLabels[action] || action }}</NTag>
              <NTag size="tiny" :type="item.enabled ? 'success' : 'default'">{{ item.enabled ? t('common.state.enabled') : t('common.state.disabled') }}</NTag>
            </div>
            <div class="btn-group">
              <NButton size="tiny" secondary :disabled="busy || editor" @click="detail(item)">{{ t('triggers.action.viewDetail') }}</NButton>
              <NButton size="tiny" :disabled="busy || editor" @click="open(item)">{{ t('triggers.action.editConfig') }}</NButton>
            </div>
          </div>
          <div class="trigger-summary">
            <span v-if="item.kind === 'schedule'">{{ t('triggers.card.scheduleSummary', { schedule: describeCron(item.config.cron), timezone: item.config.timezone || t('triggers.card.platformTimezone') }) }}</span>
            <span v-else-if="item.config.adapter === 'github_issue'">{{ t('triggers.card.repositoryIdPrefix') }}<code>{{ item.config.repositoryId }}</code></span>
            <WebhookCopyField v-else-if="item.endpoint" :key="item.endpoint" :value="item.endpoint" :label="t('triggers.copy.endpointLabel')" :copy-label="t('triggers.copy.endpointButton')" compact />
            <span v-else>{{ t('triggers.card.endpointPrefix') }}<code>/api/triggers/webhook/{{ item.id }}</code></span>
            <p v-if="item.config.description" class="trigger-description">{{ item.config.action === 'send_message' ? t('triggers.card.reminderBody', { text: item.config.description }) : t('triggers.card.executionContent', { text: item.config.description }) }}</p>
            <span v-if="item.next_due">{{ t('triggers.card.nextDue', { time: formatDateTime(item.next_due) }) }}</span>
            <small class="mono-sub">ID {{ item.id }} · v{{ item.version }}</small>
            <div class="trigger-target-summary">{{ item.notification_targets?.length ? t('triggers.card.targetsConfigured', { count: item.notification_targets.length }) : t('triggers.card.targetsEmpty') }}</div>
          </div>
        </article>
      </div>

      <NDrawer
        :show="editor" width="min(600px, 95vw)" placement="right"
        :mask-closable="!busy" :close-on-esc="!busy" @update:show="shown => { if (!shown) closeEditor(); }"
      >
        <NDrawerContent :title="existing ? t('triggers.editor.editTitle') : t('triggers.action.create')" :closable="!busy">
          <NForm v-if="editor" label-placement="top" :disabled="busy" class="trigger-editor-form">
            <p class="field-note">{{ t('triggers.editor.identityNote') }}</p>
            <NFormItem :label="t('triggers.editor.nameLabel')"><NInput v-model:value="form.name" maxlength="100" :placeholder="t('triggers.editor.namePlaceholder')" /></NFormItem>
            <NFormItem :label="t('triggers.editor.typeLabel')">
              <NSelect
                :virtual-scroll="false"
                :value="form.kind === 'schedule' ? 'schedule' : form.config.adapter || 'generic'"
                :disabled="!!existing || busy"
                :options="kindOptions"
                @update:value="kind"
              />
            </NFormItem>
            <div class="editor-check-block">
              <NCheckbox :checked="saveEnabled" :disabled="needsGitLabSetup" @update:checked="v => form.enabled = v">{{ t('triggers.editor.enableCheckbox') }}</NCheckbox>
              <p v-if="needsGitLabSetup" class="field-note">{{ t('triggers.editor.gitlabSetupNote') }}</p>
              <p v-else class="field-note">{{ form.config.action === 'send_message' ? t('triggers.editor.enableReminderNote') : t('triggers.editor.enableModelNote') }}</p>
            </div>

            <template v-if="form.kind === 'schedule'">
              <TriggerCronEditor :disabled="busy" :value="form.config.cron || ''" @update:value="v => form.config.cron = v" />
              <p class="field-note">{{ t('triggers.editor.timezoneNote') }}</p>
              <NFormItem :label="form.config.action === 'send_message' ? t('triggers.editor.reminderBodyLabel') : t('triggers.editor.taskDescriptionLabel')">
                <NInput :value="form.config.description || ''" @update:value="v => form.config.description = v" type="textarea" :placeholder="t('triggers.editor.taskDescriptionPlaceholder')" />
              </NFormItem>
              <template v-if="form.config.action !== 'send_message'">
                <NFormItem :label="t('triggers.editor.businessKeyLabel')">
                  <div class="business-key-stack">
                    <NSelect :virtual-scroll="false" :value="form.config.businessKey?.mode || 'empty'" :options="modes" @update:value="keyMode" />
                    <NInput v-if="form.config.businessKey?.mode === 'fixed'" :value="form.config.businessKey.value || ''" @update:value="v => { if (form.config.businessKey) form.config.businessKey.value = v; }" :placeholder="t('triggers.businessKey.mode.fixed')" />
                    <NSelect v-if="form.config.businessKey?.mode === 'period'" :virtual-scroll="false" :value="form.config.businessKey.period || 'day'" @update:value="v => { if (form.config.businessKey) form.config.businessKey.period = v; }" :options="periods" />
                    <p class="field-note">{{ t('triggers.editor.businessKeyNote') }}</p>
                  </div>
                </NFormItem>
              </template>
              <p v-else class="field-note">{{ t('triggers.editor.reminderNote') }}</p>
            </template>

            <template v-else-if="form.config.adapter === 'event'">
              <NFormItem :label="t('triggers.editor.eventSourceLabel')"><NSelect :value="form.config.source ?? null" :options="sources" :disabled="!!existing" :virtual-scroll="false" @update:value="sourceChanged" /></NFormItem>
              <NFormItem :label="t('triggers.editor.eventPromptLabel')">
                <NInput :value="form.config.prompt ?? ''" @update:value="v => form.config.prompt=v" type="textarea" maxlength="4000" show-count :autosize="{minRows:3,maxRows:8}"
                  :placeholder="t('triggers.editor.eventPromptPlaceholder')" />
              </NFormItem>
              <details class="sig-details event-preview-details"><summary>{{ t('triggers.editor.previewSummary') }}</summary>
                <div class="event-preview-body">
                  <NFormItem v-if="form.config.source !== 'custom'" :label="t('triggers.editor.sampleEventNameLabel')"><NInput v-model:value="sampleEventName" /></NFormItem>
                  <NFormItem :label="t('triggers.editor.sampleBodyLabel')"><NInput v-model:value="eventSample" type="textarea" :placeholder="t('triggers.editor.sampleBodyPlaceholder')" /></NFormItem>
                  <pre v-if="eventSample" class="event-preview">{{ eventPreview }}</pre>
                </div>
              </details>
              <p class="field-note">{{ t('triggers.editor.eventSaveNote') }}</p>
            </template>
            <template v-else-if="form.config.adapter === 'github_issue'">
              <NFormItem :label="t('triggers.editor.githubRepoIdLabel')">
                <NInputNumber :value="form.config.repositoryId || null" :min="1" :precision="0" @update:value="v => { if (v) form.config.repositoryId = v; else delete form.config.repositoryId; }" />
              </NFormItem>
              <NFormItem :label="t('triggers.editor.githubInstallationIdLabel')">
                <NInputNumber :value="form.config.installationId || null" :min="1" :precision="0" @update:value="v => { if (v) form.config.installationId = v; else delete form.config.installationId; }" />
              </NFormItem>
              <p class="field-note">{{ t('triggers.editor.githubIssueNote') }}</p>
            </template>

            <NFormItem v-else :label="t('triggers.editor.allowedActionsLabel')">
              <NCheckboxGroup v-model:value="form.allowed_actions">
                <NCheckbox value="create_task">{{ t('triggers.action.createTask') }}</NCheckbox>
                <NCheckbox value="supplement_task">{{ t('triggers.editor.actionSupplementTask') }}</NCheckbox>
                <NCheckbox value="cancel_task">{{ t('triggers.action.cancelTask') }}</NCheckbox>
              </NCheckboxGroup>
            </NFormItem>

            <div class="flow-section">
              <h3 class="fs-title">{{ t('triggers.editor.targetsTitle') }}</h3>
              <PlatformIdentityPicker :workspace="workspace" :employee-id="employeeId" kind="groups" purpose="notification" :disabled="busy || targetsLoading || !!targetsError" @pick="addCandidate" @revoked="denied = true" />
              <div v-for="id in targetIDs" :key="id" class="target-chip-row">
                <span>{{ targetOptions.find(opt => opt.value === id)?.label || id }}</span>
                <NButton size="tiny" quaternary type="error" :disabled="busy" @click="targetIDs = targetIDs.filter(v => v !== id)">{{ t('triggers.editor.removeTarget') }}</NButton>
              </div>
              <p class="field-note">{{ t('triggers.editor.targetsNote') }}</p>
              <p v-if="targetsLoading" class="field-note">{{ t('triggers.editor.targetsLoading') }}</p>
              <NAlert v-if="targetsError" type="error">{{ targetsError }} <NButton size="small" @click="loadTargets">{{ t('triggers.editor.retryTargets') }}</NButton></NAlert>
              <NAlert v-if="targetsTruncated" type="warning">{{ t('triggers.editor.targetsTruncated') }}</NAlert>
            </div>

          </NForm>
          <template #footer>
            <div class="editor-footer">
              <NAlert v-if="error" type="error">{{ error }}</NAlert>
              <div class="btn-group">
                <NButton :disabled="busy" @click="closeEditor">{{ t('triggers.editor.closeButton') }}</NButton>
                <NButton type="primary" :loading="busy" :disabled="busy || targetsLoading || !!targetsError" @click="save">{{ existing ? t('triggers.editor.saveButton') : saveEnabled ? t('triggers.editor.createAndEnableButton') : t('triggers.editor.createOnlyButton') }}</NButton>
              </div>
            </div>
          </template>
        </NDrawerContent>
      </NDrawer>

      <NModal
        :show="!!selected" preset="card" :title="t('triggers.detail.title')" :aria-label="t('triggers.detail.title')"
        style="width: min(600px, 94vw); max-height: 90dvh"
        :closable="!busy && !credentialConfirming" :mask-closable="!busy && !credentialConfirming"
        :close-on-esc="!busy && !credentialConfirming" @update:show="shown => { if (!shown) closeDetail(); }"
        :content-style="{ overflowY: 'auto' }"
      >
        <section v-if="selected" class="trigger-detail">
          <NAlert v-if="error && error !== eventError" type="error">{{ error }}</NAlert>
          <NAlert v-if="notice" type="success">{{ notice }}</NAlert>
          <div v-if="selected.kind === 'webhook'" class="webhook-box">
            <p v-if="selectedSource" class="field-note">{{ t('triggers.detail.eventSource', { source: selectedSource }) }}</p>
            <WebhookCopyField v-if="selected.endpoint" :key="selected.endpoint" :value="selected.endpoint" :label="t('triggers.copy.endpointLabel')" :copy-label="t('triggers.copy.endpointButton')" />
            <NAlert v-if="secret?.secret" type="warning">
              <WebhookCopyField :key="secret.key_id" :value="secret.secret" :label="t('triggers.copy.secretLabel')" :copy-label="t('triggers.copy.secretButton')" />
              <p v-if="selected.config.adapter === 'generic'" class="field-note">X-Key-Id · {{ secret.key_id }}</p>
              <p class="field-note">{{ t('triggers.detail.secretSaveOnceNote') }}</p>
              <NButton size="small" @click="secret = undefined">{{ t('triggers.detail.hideSecret') }}</NButton>
            </NAlert>
            <template v-if="selected.config.source === 'gitlab'">
              <NInput v-model:value="signingToken" type="password" placeholder="GitLab Signing token" />
              <div class="btn-group">
                <NButton v-if="!selected.enabled" type="primary" size="small" :disabled="!signingToken.trim() || busy || detailLoading" @click="enableEventHook(signingToken.trim())">{{ t('triggers.detail.saveAndEnable') }}</NButton>
                <NButton size="small" :disabled="!signingToken.trim() || busy || detailLoading" @click="importSigningToken">{{ t('triggers.detail.saveCredential') }}</NButton>
              </div>
            </template>
            <NAlert v-if="selected.endpoint && isLocalAddress(selected.endpoint)" type="warning">{{ t('triggers.detail.localAddressWarning') }}</NAlert>
            <p v-if="selected.config.adapter === 'event'" class="field-note">{{ selected.last_verified_at ? t('triggers.detail.lastVerifiedAt', { time: formatDateTime(selected.last_verified_at) }) : t('triggers.detail.neverVerified') }}</p>
            <template v-if="!selected.enabled">
              <NButton v-if="hasActiveCredential" size="small" type="primary" :disabled="busy || detailLoading" @click="enableEventHook()">{{ t('triggers.detail.enableTrigger') }}</NButton>
            </template>
          </div>
          <div>
            <h3 class="cs-title">{{ triggerLabel(selected) }}</h3>
            <p class="cs-sub">{{ t('triggers.detail.receiptDisclaimer') }}</p>
          </div>
          <p v-if="detailLoading" class="field-note">{{ t('triggers.detail.loading') }}</p>

          <div class="flow-section">
            <div class="cs-header-flex">
              <h4 class="fs-title" style="border: 0; padding: 0;">{{ t('triggers.detail.eventsTitle') }}</h4>
              <NButton size="tiny" secondary :disabled="busy || detailLoading || recordsLoading" @click="records">{{ t('triggers.detail.refreshEvents') }}</NButton>
            </div>
            <NAlert v-if="eventError" type="error">{{ eventError }}</NAlert>
            <p v-if="!detailLoading && !events.length && !eventError" class="field-note">{{ t('triggers.detail.eventsEmpty') }}</p>
            <div v-if="events.length" class="history-records">
              <article v-for="e in events" :key="e.id" class="detail-record-card">
                <strong>{{ actionLabels[e.action] || e.action }} · {{ e.scheduled_for && e.status === 'rejected' ? t('triggers.detail.statusSkipped') : e.scheduled_for && e.status === 'accepted' ? t('triggers.detail.statusAccepted') : e.status }}</strong>
                <p class="field-note">{{ t('triggers.detail.eventMeta', { time: formatDateTime(e.received_at), version: e.binding_version }) }}</p>
                <p v-if="e.scheduled_for" class="field-note">{{ t('triggers.detail.scheduledFor', { time: formatDateTime(e.scheduled_for) }) }}</p>
                <p v-if="e.reason" class="field-note">{{ scheduleRunReason(e.reason) }}</p>
                <small class="mono-sub">{{ t('triggers.detail.eventId', { id: e.event_id }) }}</small>
                <TraceEntryActions v-if="canTrace && e.status === 'accepted' && e.receipt?.task_id" :workspace="workspace" kind="trigger" :id="e.id" :label="t('triggers.detail.traceLabel')" />
                <p v-if="e.receipt" class="field-note" style="margin-top: 4px;">
                  <span v-if="e.event_name">{{ e.event_name }} · </span><span v-if="e.execution_status">{{ t('triggers.detail.executionLine', { status: e.scheduled_for ? scheduleExecutionStatus(e.execution_status) : e.execution_status }) }}<br /></span>
                  {{ t('triggers.detail.receiptStatus', { status: e.receipt.status, kind: e.receipt.duplicate ? t('triggers.detail.receiptDuplicate') : t('triggers.detail.receiptFirst') }) }}<br />
                  {{ t('triggers.detail.receiptTask', { value: e.action === 'send_message' ? t('triggers.detail.reminderNoTask') : e.receipt.task_id || t('triggers.detail.notCreated') }) }}<br />
                  {{ t('triggers.detail.receiptSpace', { value: e.action === 'send_message' ? t('triggers.detail.reminderNoSpace') : e.receipt.task_space_id || t('triggers.detail.notCreated') }) }}
                </p>
              </article>
            </div>
            <div class="btn-group" style="justify-content: flex-end;">
              <NButton size="small" secondary :disabled="busy || detailLoading || recordsLoading || !previous.length" @click="page(false)">{{ t('triggers.detail.prevPage') }}</NButton>
              <NButton size="small" secondary :disabled="busy || detailLoading || recordsLoading || !next" @click="page(true)">{{ t('triggers.detail.nextPage') }}</NButton>
            </div>
          </div>

          <div class="flow-section">
            <div class="cs-header-flex">
              <h4 class="fs-title" style="border: 0; padding: 0;">{{ t('triggers.detail.notificationsTitle') }}</h4>
              <NButton size="tiny" secondary :disabled="busy || detailLoading" @click="detail(selected)">{{ t('triggers.detail.refreshDetail') }}</NButton>
            </div>
            <p v-if="!notifications.length && !detailLoading" class="field-note">{{ t('triggers.detail.notificationsEmpty') }}</p>
            <p v-if="notificationsTruncated" class="field-note">{{ t('triggers.detail.notificationsTruncated') }}</p>
            <div v-if="notifications.length" class="history-records">
              <article v-for="(n, i) in notifications" :key="n.source_input_id + ':' + n.conversation_id + ':' + i" class="detail-record-card">
                <strong>{{ deliveryLabel(n.status) }}</strong>
                <p class="field-note">{{ n.reminder_event_id ? t('triggers.detail.notificationReminder', { id: n.reminder_event_id }) : t('triggers.detail.notificationTask', { id: n.task_id || t('triggers.detail.unlinked') }) }} · {{ notificationTargetLabel(n.conversation_id) }}</p>
                <small class="mono-sub">
                  {{ t('triggers.detail.contextLine', { status: contextStatusLabel(n.context_status) }) }}
                  <template v-if="n.error_code"> · {{ n.error_code }}</template>
                  <template v-if="n.context_error"> · {{ n.context_error }}</template>
                </small>
              </article>
            </div>
          </div>

          <template v-if="selected.kind === 'webhook'">
            <div class="webhook-box">
              <h4 class="cs-title">{{ selected.config.adapter === 'github_issue' ? t('triggers.setup.githubTitle') : t('triggers.setup.webhookTitle') }}</h4>
              <code v-if="!selected.endpoint && selected.config.adapter !== 'event'" class="webhook-url">/api/triggers/{{ selected.config.adapter === 'github_issue' ? 'github' : 'webhook' }}/{{ selected.id }}</code>
              <template v-if="selected.config.adapter === 'event'">
                <p v-if="selected.config.source==='github'">{{ t('triggers.setup.eventGithub') }}</p>
                <p v-else-if="selected.config.source==='gitlab'">{{ t('triggers.setup.eventGitlab') }}</p>
                <p v-else-if="selected.config.source==='gitlab_token'">{{ t('triggers.setup.eventGitlabToken') }}</p>
                <p v-else>{{ t('triggers.setup.eventCustom') }}</p>
                <p v-if="selected.config.source?.startsWith('gitlab')" class="field-note">{{ t('triggers.setup.eventGitlabTestNote') }}</p>
              </template>
              <p v-else-if="selected.config.adapter === 'github_issue'" class="field-note">
                {{ t('triggers.setup.githubIssueNote') }}
              </p>
              <template v-else>
                <p class="field-note">{{ t('triggers.setup.genericNote') }}</p>
                <details class="sig-details">
                  <summary>{{ t('triggers.setup.genericSigSummary') }}</summary>
                  <p class="field-note" style="margin: 8px 0;">{{ t('triggers.setup.genericSigIntro') }}</p>
                  <pre class="sig-pre">v1
POST
/api/triggers/webhook/{{ selected.id }}
{{ t('triggers.setup.genericSigTimestamp') }}
{{ t('triggers.setup.genericSigBodyHash') }}</pre>
                  <p class="field-note" style="margin-top: 8px;">{{ t('triggers.setup.genericBodyNote') }}</p>
                </details>
              </template>
              <div class="btn-group">
                <NButton v-if="selected.config.source !== 'gitlab'" size="small" secondary :disabled="busy || detailLoading || credentialConfirming" @click="credential()">{{ t('triggers.credential.generateButton') }}</NButton>
              </div>
              <div v-for="c in credentials" :key="c.key_id" class="cred-row">
                <span class="mono-sub">{{ c.key_id }} · {{ c.status }}</span>
                <NButton v-if="c.status === 'active'" size="tiny" quaternary type="error" :disabled="busy || credentialConfirming" @click="credential(c.key_id)">{{ t('triggers.credential.revokeButton') }}</NButton>
              </div>
            </div>
          </template>
        </section>
      </NModal>
    </template>
    </template>
  </section>
</template>

<style scoped>
@import '../components/workforce/workforce-shared.css';

.event-preview { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 18rem; overflow: auto; }

.trigger-list,
.trigger-detail,
.trigger-summary {
  display: flex;
  flex-direction: column;
}

.trigger-list,
.trigger-detail {
  gap: 12px;
}

.trigger-card {
  padding: 14px;
  gap: 10px;
  overflow-wrap: anywhere;
}

.trigger-card .cs-header-flex {
  align-items: center;
}

.trigger-title-group {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.trigger-summary {
  gap: 6px;
  font-size: 12px;
  color: var(--id-text-secondary);
  font-variant-numeric: tabular-nums;
}

.trigger-description {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
  margin: 0;
  color: var(--id-text-primary);
}

.trigger-target-summary {
  padding: 4px 8px;
  border-radius: var(--id-radius-sm);
  background: var(--id-bg-muted);
}

.trigger-detail,
.target-chip-row {
  overflow-wrap: anywhere;
}

.editor-footer {
  width: 100%;
  display: grid;
  gap: 8px;
}

.editor-footer .btn-group {
  justify-content: flex-end;
}

.mono-sub {
  display: block;
  font-size: 12px;
  font-family: var(--id-font-mono);
  color: var(--id-text-muted);
  overflow-wrap: anywhere;
}

.trigger-editor-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.business-key-stack {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.event-preview-details {
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 10px 12px;
  background: var(--id-bg-subtle);
}

.event-preview-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 10px;
}

.editor-check-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 8px;
}

.target-chip-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  font-size: 12px;
}

.webhook-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
}

.webhook-url {
  display: block;
  font-family: var(--id-font-mono);
  font-size: 12px;
  padding: 8px 10px;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-sm);
  overflow-wrap: anywhere;
}

.sig-details summary {
  cursor: pointer;
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-primary);
}

.sig-pre {
  margin: 0;
  padding: 10px 12px;
  background: var(--id-bg-terminal);
  color: var(--id-text-terminal);
  border-radius: var(--id-radius-md);
  font-family: var(--id-font-mono);
  font-size: 12px;
  overflow: auto;
}

.cred-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-sm);
}

.history-records {
  display: grid;
  gap: 8px;
  max-height: min(340px, 40dvh);
  overflow-y: auto;
}

.detail-record-card {
  padding: 10px 12px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.detail-record-card strong {
  font-size: 13px;
  color: var(--id-text-primary);
}
</style>
