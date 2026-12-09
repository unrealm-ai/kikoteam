<script setup lang="ts">
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NPagination, NRadio, NRadioGroup, NSpace, NSwitch, NTag, useDialog } from 'naive-ui';
import WorkforceSharingPicker from './WorkforceSharingPicker.vue';
import { sharingApi, type SharingDraft, type SharingPolicy, type SharingEdge } from '../../api/sharing';
import { selectorsApi, selectorKey, type SelectionCandidate, type SelectionRef } from '../../api/selectors';
import { D2ApiError } from '../../api/client';
import { listSeparator, t } from '../../i18n';

const props = withDefaults(defineProps<{workspace: string; employeeId: string; canManage?: boolean}>(), {canManage: true});
const dialog = useDialog();
const rows = ref<SharingPolicy[]>([]), total = ref(0), page = ref(1), loading = ref(false), busy = ref(false);
const searchText = ref(''), searchQuery = ref('');
const error = ref(''), notice = ref(''), denied = ref(false), uncertain = ref(false), open = ref(false);
const draft = ref<SharingDraft>(), editing = ref<SharingPolicy>(), baseline = ref('');
const previewEdges = ref<SharingEdge[]>(), previewLoading = ref(false), previewError = ref('');
let previewRequest = 0, previewController = new AbortController();
const historyLabels = computed<Record<string, string>>(() => ({
  local_history: t('workforce.sharing.historyLocal'),
  provider_history: t('workforce.sharing.historyProvider'),
  recent_window: t('workforce.sharing.historyRecentWindow'),
  unsupported: t('workforce.sharing.historyUnsupported'),
}));
function clearPreview() { ++previewRequest; previewController.abort(); previewController = new AbortController(); previewEdges.value = undefined; previewLoading.value = false; previewError.value = ''; }
async function preview() {
  if (!writable.value || !valid.value || !draft.value) return;
  clearPreview(); const g = generation, request = previewRequest;
  previewLoading.value = true;
  try {
    const result = await sharingApi.preview(props.workspace, props.employeeId, JSON.parse(JSON.stringify(draft.value)), previewController.signal);
    if (g === generation && request === previewRequest) previewEdges.value = result.edges;
  } catch (e) {
    if (g !== generation || request !== previewRequest) return;
    if (e instanceof D2ApiError && [401, 403].includes(e.status)) fail(e);
    else previewError.value = e instanceof Error ? e.message : t('workforce.sharing.previewFailed');
  } finally { if (g === generation && request === previewRequest) previewLoading.value = false; }
}
watch(draft, clearPreview, {deep: true, flush: 'sync'});
const targetKind = ref<'group' | 'user'>('group'), names = ref<SelectionCandidate[]>([]);
const labels = computed(() => ({
  web: t('common.channel.web'),
  feishu: t('common.channel.feishu'),
  dingtalk: t('common.channel.dingtalk'),
  wecom: t('workforce.utils.platformWecomShort'),
}));
let generation = 0, read = 0, resolution = 0, controller = new AbortController();
const writable = computed(() => props.canManage && !busy.value && !loading.value && !denied.value && !uncertain.value);
const hasHiddenChannels = computed(() => !!draft.value && [...draft.value.sources, ...draft.value.targets].some(item => !['feishu', 'wecom'].includes(item.provider)));
const dirty = computed(() => open.value && !!draft.value && JSON.stringify(draft.value) !== baseline.value);
const valid = computed(() => !!draft.value?.name.trim() && !!draft.value && draft.value.sources.length >= (draft.value.mode === 'mutual' ? 2 : 1) && (draft.value.mode === 'mutual' ? !draft.value.targets.length : !!draft.value.targets.length));
function name(ref: SelectionRef) { const row = names.value.find(item => selectorKey(item.ref) === selectorKey(ref)); return `${labels.value[ref.provider]} · ${row?.display_name || row?.name || ref.external_id}`; }
function fail(e: unknown) {
  error.value = e instanceof Error ? e.message : t('workforce.group.requestFailed');
  if (e instanceof D2ApiError && [401, 403].includes(e.status)) revoke();
}
function revoke() { denied.value = true; rows.value = []; open.value = false; draft.value = undefined; names.value = []; }
async function resolveNames() {
  const g = generation, n = ++resolution;
  const all = [...rows.value.flatMap(row => [...row.sources, ...row.targets]), ...(draft.value ? [...draft.value.sources, ...draft.value.targets] : [])];
  await Promise.all((['groups', 'people'] as const).map(async kind => {
    const refs = [...new Map(all.filter(item => (kind === 'groups') === (item.kind === 'group')).map(item => [selectorKey(item), item])).values()];
    if (!refs.length) return;
    try {
      const result = await selectorsApi.resolve(props.workspace, props.employeeId, kind, refs, 'sharing', controller.signal);
      if (g === generation && n === resolution) names.value = [...names.value.filter(old => !result.items.some(item => selectorKey(item.ref) === selectorKey(old.ref))), ...result.items];
    } catch (e) {
      if (g !== generation || n !== resolution) return;
      if (e instanceof D2ApiError && [401, 403].includes(e.status)) fail(e);
      else notice.value = t('workforce.sharing.resolvePartialNotice');
    }
  }));
}
async function list() {
  const g = generation, r = ++read; loading.value = true; error.value = '';
  try {
    const result = await sharingApi.list(props.workspace, props.employeeId, searchQuery.value, page.value, controller.signal);
    if (g !== generation || r !== read) return;
    rows.value = result.items; total.value = result.total; void resolveNames();
  } catch (e) { if (g === generation && r === read) fail(e); }
  finally { if (g === generation && r === read) loading.value = false; }
}
function search(clear = false) {
  if (busy.value || denied.value || !props.canManage) return;
  if (clear) searchText.value = '';
  searchQuery.value = searchText.value.trim(); page.value = 1;
  ++resolution; rows.value = []; total.value = 0;
  void list();
}
function edit(row?: SharingPolicy) {
  if (!writable.value) return;
  editing.value = row;
  draft.value = row ? JSON.parse(JSON.stringify({name: row.name, mode: row.mode, enabled: row.enabled, sources: row.sources, targets: row.targets})) : {name: '', mode: 'directed', enabled: true, sources: [], targets: []};
  baseline.value = JSON.stringify(draft.value); targetKind.value = row?.targets.some(item => item.kind === 'user') ? 'user' : 'group';
  open.value = true; error.value = ''; void resolveNames();
}
function dismiss() { if (!busy.value) { open.value = false; draft.value = undefined; editing.value = undefined; } }
function close() {
  if (busy.value) return;
  const g = generation;
  if (!dirty.value) { dismiss(); return; }
  dialog.warning({title: t('workforce.sharing.unsavedTitle'), content: t('workforce.sharing.unsavedContent'), positiveText: t('common.confirm.discard'), negativeText: t('common.confirm.stay'), onPositiveClick: () => { if (g === generation) dismiss(); }});
}
function mode(value: 'directed' | 'mutual') {
  if (!draft.value || !writable.value) return;
  if (value === 'mutual' && draft.value.targets.length) { error.value = t('workforce.sharing.removeTargetsBeforeMutual'); return; }
  draft.value.mode = value; error.value = '';
}
function pick(side: 'sources' | 'targets', candidate: SelectionCandidate) {
  if (!writable.value || !draft.value || !candidate.selectable || candidate.ref.kind === 'department') return;
  if (!['feishu', 'wecom'].includes(candidate.ref.provider)) return;
  if (side === 'sources' && candidate.ref.kind !== 'group') return;
  if (side === 'targets' && draft.value.mode === 'mutual') return;
  if (!draft.value[side].some(item => selectorKey(item) === selectorKey(candidate.ref))) draft.value[side].push(candidate.ref);
  names.value = [...names.value.filter(item => selectorKey(item.ref) !== selectorKey(candidate.ref)), candidate];
}
function unpick(side: 'sources' | 'targets', ref: SelectionRef) { if (writable.value && draft.value) draft.value[side] = draft.value[side].filter(item => selectorKey(item) !== selectorKey(ref)); }
async function persist(value: SharingDraft, row?: SharingPolicy) {
  if (!writable.value) return false;
  const g = generation; busy.value = true; error.value = ''; notice.value = '';
  try {
    const saved = await sharingApi.save(props.workspace, props.employeeId, value, row?.id, row?.version, controller.signal);
    if (g !== generation) return false;
    if (open.value) { editing.value = saved; baseline.value = JSON.stringify(draft.value); open.value = false; draft.value = undefined; }
    notice.value = t('workforce.sharing.savedNotice');
    await list(); return true;
  } catch (e) {
    if (g === generation) {
      fail(e);
      if (!(e instanceof D2ApiError) || e.status >= 500) { uncertain.value = true; error.value += t('workforce.sharing.saveUnknownSuffix'); }
    }
    return false;
  } finally { if (g === generation) busy.value = false; }
}
function save() { return valid.value && draft.value ? persist(JSON.parse(JSON.stringify(draft.value)), editing.value) : Promise.resolve(false); }
function toggle(row: SharingPolicy, enabled: boolean) { void persist({name: row.name, mode: row.mode, enabled, sources: row.sources, targets: row.targets}, row); }
function remove(row: SharingPolicy) {
  if (!writable.value) return;
  const g = generation;
  dialog.warning({title: t('workforce.sharing.deleteTitle'), content: t('workforce.sharing.deleteContent', { name: row.name }), positiveText: t('common.action.delete'), negativeText: t('common.action.cancel'), onPositiveClick: async () => {
    if (g !== generation || !writable.value) return;
    busy.value = true; error.value = '';
    try { await sharingApi.remove(props.workspace, props.employeeId, row.id, row.version, controller.signal); if (g === generation) { if (rows.value.length === 1 && page.value > 1) page.value--; await list(); } }
    catch (e) { if (g === generation) fail(e); }
    finally { if (g === generation) busy.value = false; }
  }});
}
function reload() { if (busy.value) return; open.value = false; draft.value = undefined; uncertain.value = false; void list(); }
watch(() => [props.workspace, props.employeeId, props.canManage], () => {
  clearPreview(); ++generation; ++read; ++resolution; controller.abort(); controller = new AbortController();
  rows.value = []; names.value = []; draft.value = undefined; editing.value = undefined; open.value = false; page.value = 1; searchText.value = ''; searchQuery.value = '';
  error.value = ''; notice.value = ''; busy.value = false; uncertain.value = false; denied.value = !props.canManage;
  if (props.canManage) void list();
}, {immediate: true});
const guard = inject<{register: (value: unknown) => void; unregister: (value: unknown) => void} | null>('d2DraftGuard', null);
const draftGuard = {hasUnsaved: () => dirty.value || busy.value, getLabel: () => t('workforce.sharing.guardLabel'), save, discard: dismiss};
guard?.register(draftGuard);
onUnmounted(() => { clearPreview(); ++generation; controller.abort(); guard?.unregister(draftGuard); });
</script>

<template>
  <div class="settings-card-block">
    <div class="cs-header-flex">
      <div><h4 class="cb-title">{{ t('workforce.sharing.title') }}</h4><p class="cb-sub">{{ t('workforce.sharing.subtitleBefore') }}<strong>{{ t('workforce.sharing.subtitleHighlight') }}</strong>{{ t('workforce.sharing.subtitleAfter') }}</p></div>
      <NButton size="tiny" type="primary" secondary :disabled="!writable" @click="edit()">{{ t('workforce.sharing.createAction') }}</NButton>
    </div>
    <form v-if="!denied" class="sharing-search" role="search" :aria-label="t('workforce.sharing.searchFormAria')" @submit.prevent="search()">
      <NInput v-model:value="searchText" :placeholder="t('workforce.sharing.searchPlaceholder')" :aria-label="t('workforce.sharing.searchAria')" maxlength="120" :disabled="busy"/>
      <NButton attr-type="submit" :disabled="busy">{{ t('common.action.search') }}</NButton>
      <NButton :disabled="busy || (!searchText && !searchQuery)" @click="search(true)">{{ t('workforce.sharing.clearSearch') }}</NButton>
    </form>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NAlert v-if="notice" type="info">{{ notice }}</NAlert>
    <NAlert v-if="denied" type="warning">{{ t('workforce.sharing.denied') }}</NAlert>
    <NButton v-if="uncertain || (error && !denied)" size="small" style="align-self: flex-start;" :disabled="busy || loading" @click="reload">{{ t('workforce.sharing.reloadAction') }}</NButton>
    <p v-if="loading" role="status">{{ t('workforce.sharing.loading') }}</p>
    <div v-else-if="!denied" class="sharing-rules-grid">
      <div v-for="rule in rows" :key="rule.id" class="sharing-rule-card">
        <div class="src-top"><div class="src-name-row"><strong>{{ rule.name }}</strong><NTag size="tiny" :type="rule.mode === 'mutual' ? 'info' : 'warning'" round>{{ rule.mode === 'mutual' ? t('workforce.sharing.modeMutual') : t('workforce.sharing.modeDirected') }}</NTag><NTag size="tiny" :type="rule.enabled ? 'success' : 'default'">{{ rule.enabled ? t('common.state.enabled') : t('common.state.disabled') }}</NTag></div><div class="src-actions"><NSwitch size="small" :value="rule.enabled" :disabled="!writable" @update:value="value => toggle(rule, value)"/><NButton size="tiny" quaternary :disabled="!writable" @click="edit(rule)">{{ t('common.action.edit') }}</NButton><NButton size="tiny" type="error" quaternary :disabled="!writable" @click="remove(rule)">{{ t('common.action.delete') }}</NButton></div></div>
        <div class="src-details"><div class="src-row"><span class="sr-lbl">{{ t('workforce.sharing.sourcesLabel') }}</span><span class="sr-val">{{ rule.sources.map(name).join(listSeparator()) }}</span></div><div v-if="rule.mode === 'directed'" class="src-row"><span class="sr-lbl">{{ t('workforce.sharing.targetsLabel') }}</span><span class="sr-val">{{ rule.targets.map(name).join(listSeparator()) }}</span></div></div>
      </div>
      <div v-if="!rows.length && !error" class="empty-note">{{ searchQuery ? t('workforce.sharing.emptySearch') : t('workforce.sharing.empty') }}</div>
      <NPagination v-if="total > 20" :page="page" :item-count="total" :page-size="20" :disabled="busy || loading" @update:page="value => { page = value; list(); }"/>
    </div>
    <NModal v-if="!denied" :show="open" preset="card" :title="t('workforce.sharing.modalTitle')" style="width: min(540px, 94vw);" :mask-closable="!busy" :closable="!busy" @update:show="value => { if (!value) close(); }">
      <NAlert v-if="error" type="error">{{ error }}</NAlert>
      <NAlert v-if="hasHiddenChannels" type="info">{{ t('workforce.sharing.hiddenChannelsInfo') }}</NAlert>
      <div v-if="draft" class="sharing-rule-form"><NForm label-placement="top">
        <NFormItem :label="t('workforce.sharing.nameLabel')"><NInput v-model:value="draft.name" :disabled="!writable" maxlength="120" :placeholder="t('workforce.sharing.namePlaceholder')"/></NFormItem>
        <NFormItem :label="t('workforce.sharing.modeLabel')"><NRadioGroup :value="draft.mode" :disabled="!writable" @update:value="mode"><NSpace wrap><NRadio value="directed">{{ t('workforce.sharing.modeDirected') }}</NRadio><NRadio value="mutual">{{ t('workforce.sharing.modeMutual') }}</NRadio></NSpace></NRadioGroup></NFormItem>
        <NFormItem :label="draft.mode === 'mutual' ? t('workforce.sharing.mutualSourcesLabel') : t('workforce.sharing.directedSourcesLabel')"><div class="selection-field"><NSpace wrap><NTag v-for="item in draft.sources" :key="selectorKey(item)" :closable="writable" @close="unpick('sources', item)">{{ name(item) }}</NTag></NSpace><WorkforceSharingPicker :workspace="workspace" :employee-id="employeeId" kind="groups" :disabled="!writable" @pick="candidate => pick('sources', candidate)" @revoked="revoke"/></div></NFormItem>
        <template v-if="draft.mode === 'directed'"><NFormItem :label="t('workforce.sharing.targetKindLabel')"><NRadioGroup v-model:value="targetKind" :disabled="!writable"><NSpace wrap><NRadio value="group">{{ t('workforce.sharing.targetKindGroup') }}</NRadio><NRadio value="user">{{ t('workforce.sharing.targetKindUser') }}</NRadio></NSpace></NRadioGroup></NFormItem><NFormItem :label="t('workforce.sharing.targetsSelectLabel')"><div class="selection-field"><NSpace wrap><NTag v-for="item in draft.targets" :key="selectorKey(item)" :closable="writable" @close="unpick('targets', item)">{{ name(item) }}</NTag></NSpace><WorkforceSharingPicker :workspace="workspace" :employee-id="employeeId" :kind="targetKind === 'group' ? 'groups' : 'people'" :disabled="!writable" @pick="candidate => pick('targets', candidate)" @revoked="revoke"/></div></NFormItem></template>
        <NAlert type="info" :bordered="false" style="margin-top: 10px;">{{ t('workforce.sharing.infoBefore') }}<strong>{{ t('workforce.sharing.infoHighlight') }}</strong>{{ t('workforce.sharing.infoAfter') }}</NAlert>
      </NForm></div>
      <NAlert v-if="previewError" type="error">{{ previewError }}</NAlert>
      <section v-if="previewEdges" class="sharing-preview" :aria-label="t('workforce.sharing.previewAria')">
        <strong>{{ t('workforce.sharing.previewTitle') }}</strong><p>{{ t('workforce.sharing.previewDesc') }}</p>
        <p v-if="!previewEdges.length">{{ t('workforce.sharing.previewEmpty') }}</p>
        <div v-for="(edge, index) in previewEdges" :key="index" class="preview-edge">
          <div>{{ t('workforce.sharing.previewEdge', { source: name(edge.source), target: name(edge.target) }) }}</div>
          <small>{{ t('workforce.sharing.previewHistory', { capability: historyLabels[edge.history_capability] || t('workforce.sharing.historyUnknown') }) }}<template v-if="edge.unavailable_reason"> · {{ edge.unavailable_reason }}</template></small>
        </div>
      </section>
      <template #footer><div style="display:flex;justify-content:flex-end;gap:8px;flex-wrap:wrap;"><NButton :disabled="busy" @click="close">{{ t('common.action.cancel') }}</NButton><NButton :loading="previewLoading" :disabled="!writable || !valid || previewLoading" @click="preview">{{ t('workforce.sharing.previewAction') }}</NButton><NButton type="primary" :loading="busy" :disabled="!writable || !valid" @click="save">{{ t('workforce.sharing.saveAction') }}</NButton></div></template>
    </NModal>
  </div>
</template>
<style scoped>
@import './workforce-shared.css';
.settings-card-block { background:var(--id-bg-surface);border:1px solid var(--id-border-subtle);border-radius:var(--id-radius-lg);padding:16px;display:flex;flex-direction:column;gap:10px; }
.cb-title { font-size:14px;font-weight:600;color:var(--id-text-primary);margin:0; }
.cb-sub { font-size:12px;color:var(--id-text-secondary);margin:0; }
@media(max-width:760px) { .settings-card-block { padding:12px; } }
.sharing-search { display:flex;gap:8px;align-items:center; }
.sharing-search .n-input { flex:1;min-width:0; }
.sharing-preview { margin-top:12px;font-size:12px;overflow-wrap:anywhere; }
.preview-edge { padding:8px 0;border-top:1px solid var(--id-border-subtle); }
.selection-field { width:100%;display:flex;flex-direction:column;gap:8px; }
.sharing-rules-grid { display:flex;flex-direction:column;gap:10px; }
.sharing-rule-card { background:var(--id-bg-subtle);border:1px solid var(--id-border-subtle);border-radius:var(--id-radius-md);padding:12px;display:flex;flex-direction:column;gap:8px; }
.src-top { display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap; }
.src-name-row { display:flex;align-items:center;gap:8px;flex-wrap:wrap; }
.src-name-row strong { font-size:13px;color:var(--id-text-primary); }
.src-actions { display:flex;align-items:center;gap:8px; }
.src-details { display:flex;flex-direction:column;gap:4px;font-size:12px; }
.src-row { display:flex;gap:6px;flex-wrap:wrap; }
.sr-lbl { color:var(--id-text-secondary);min-width:110px; }
.sr-val { color:var(--id-text-primary);font-weight:500;word-break:break-word; }
</style>
