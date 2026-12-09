<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NInput, NCheckbox } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { feishuDirectoryApi, type FeishuDirectoryStatus, type FeishuDirectoryUser, type FeishuDirectoryDepartment, type FeishuRules } from '../api/feishu';
import { t } from '../i18n';
const props = defineProps<{ workspace: string; employeeId: string; identity: string; disabled: boolean; access: FeishuRules['access']; provider?: 'feishu'|'dingtalk' }>();
const channelName = computed(() => props.provider === 'dingtalk' ? t('common.channel.dingtalk') : t('common.channel.feishu'));
const emit = defineEmits<{ 'update:access': [value: FeishuRules['access']]; revoked: [] }>();
type Row = FeishuDirectoryUser | FeishuDirectoryDepartment;
type Selection = 'allow_ids' | 'deny_ids' | 'allow_department_ids' | 'deny_department_ids';
const opened = ref(false), loading = ref(false), syncing = ref(false), error = ref(''), denied = ref(false);
const status = ref<FeishuDirectoryStatus | null>(null), rows = ref<Row[]>([]), cursor = ref(''), query = ref(''), searched = ref('');
const kind = ref<'users' | 'departments'>('users'), names = ref<Record<string, string>>({}), now = ref(Date.now());
const trail = ref<FeishuDirectoryDepartment[]>([]);
let generation = 0, controller = new AbortController();
const timer = setInterval(() => { now.value = Date.now(); }, 1000);
const valid = computed(() => !!status.value && ['ready','syncing','failed'].includes(status.value.status) && status.value.complete && !!status.value.expires_at && Date.parse(status.value.expires_at) > now.value);
watch(valid, value => { if (!value) { rows.value = []; cursor.value = ''; names.value = {}; } });
const labels = computed<Record<string, string>>(() => ({
  never: t('channels.feishuDir.status.never'),
  syncing: t('channels.feishuDir.status.syncing'),
  ready: t('channels.feishuDir.status.ready'),
  failed: t('channels.feishuDir.status.failed'),
  invalidated: t('channels.feishuDir.status.invalidated'),
}));
const selections = computed<{ key: Selection; label: string; type: string }[]>(() => [
  { key: 'allow_ids', label: t('channels.feishuDir.selection.allowUsers'), type: 'users' },
  { key: 'deny_ids', label: t('channels.feishuDir.selection.denyUsers'), type: 'users' },
  { key: 'allow_department_ids', label: t('channels.feishuDir.selection.allowDepartments'), type: 'departments' },
  { key: 'deny_department_ids', label: t('channels.feishuDir.selection.denyDepartments'), type: 'departments' },
]);
function reset() { ++generation; controller.abort(); controller = new AbortController(); opened.value = false; loading.value = false; syncing.value = false; status.value = null; rows.value = []; cursor.value = ''; query.value = ''; searched.value = ''; names.value = {}; trail.value = []; error.value = ''; denied.value = false; }
watch(() => [props.workspace, props.employeeId, props.identity, props.provider], reset);
function fail(e: unknown) {
  rows.value = []; cursor.value = ''; names.value = {}; status.value = null;
  error.value = e instanceof Error ? e.message : t('channels.feishuDir.readFailed');
  if (e instanceof D2ApiError && [401, 403].includes(e.status)) { denied.value = true; emit('revoked'); }
}
async function refresh(sync = false) {
  if (props.disabled || loading.value || syncing.value || denied.value) return;
  const g = ++generation; controller.abort(); controller = new AbortController();
  opened.value = true; loading.value = !sync; syncing.value = sync; error.value = ''; rows.value = []; cursor.value = ''; names.value = {};
  try {
    const value = await (sync ? feishuDirectoryApi.sync : feishuDirectoryApi.status)(props.workspace, props.employeeId, controller.signal, props.provider);
    if (g !== generation) return;
    status.value = value; now.value = Date.now();
    if (valid.value) await readPage(false, g);
  } catch (e) { if (g === generation) { fail(e); if (sync) error.value += t('channels.feishuDir.syncUncertainSuffix'); } }
  finally { if (g === generation) { loading.value = false; syncing.value = false; } }
}
async function readPage(more: boolean, g: number) {
  const previous = more ? cursor.value : '';
  const result = await feishuDirectoryApi.list(props.workspace, props.employeeId, kind.value, { q: searched.value, cursor: previous, snapshot_version: status.value!.snapshot_version, ...(kind.value === 'departments' ? { parent_id: trail.value.at(-1)?.id || '' } : {}) }, controller.signal, props.provider);
  if (g !== generation) return;
  if (result.snapshot_version !== status.value?.snapshot_version || (previous && result.next_cursor === previous)) throw new Error(t('channels.feishuDir.snapshotChanged'));
  rows.value = more ? [...rows.value, ...result.items.filter(v => !rows.value.some(r => r.id === v.id))] : result.items;
  for (const row of result.items) names.value[`${kind.value}:${row.id}`] = row.display_name;
  cursor.value = result.next_cursor || '';
}
async function search(more = false) {
  if (props.disabled || !valid.value || loading.value || syncing.value || denied.value) return;
  const g = ++generation; controller.abort(); controller = new AbortController(); loading.value = true; error.value = '';
  if (!more) { searched.value = query.value.trim(); rows.value = []; cursor.value = ''; }
  try { await readPage(more, g); } catch (e) { if (g === generation) fail(e); } finally { if (g === generation) loading.value = false; }
}
function changeKind(value: 'users' | 'departments') { trail.value = []; kind.value = value; query.value = ''; searched.value = ''; rows.value = []; cursor.value = ''; void search(); }
function departmentKey(key: Selection) { return key === 'allow_department_ids' ? 'allow_department_rules' : 'deny_department_rules'; }
function selectedIds(key: Selection) {
  const rules = key.includes('department') ? props.access[departmentKey(key)] : undefined;
  return rules ? rules.map(r => r.department_id) : (props.access[key] || []);
}
function includesDescendants(key: Selection, id: string) { return props.access[departmentKey(key)]?.find(r => r.department_id === id)?.include_descendants ?? false; }
function setDescendants(key: Selection, id: string, value: boolean) {
  if (props.disabled || denied.value || !valid.value || Date.parse(status.value!.expires_at!) <= Date.now()) return;
  const ids = selectedIds(key);
  emit('update:access', { ...props.access, [key]: ids, [departmentKey(key)]: ids.map(department_id => ({ department_id, include_descendants: department_id === id ? value : includesDescendants(key, department_id) })) });
}
function descend(row: Row) {
  if (!('parent_id' in row) || props.disabled || loading.value || syncing.value || !valid.value || trail.value.some(v => v.id === row.id)) return;
  trail.value.push(row); query.value = ''; void search();
}
function ascend(index: number) {
  if (props.disabled || loading.value || syncing.value || !valid.value) return;
  trail.value = trail.value.slice(0, index + 1); query.value = ''; void search();
}
function add(row: Row, allow: boolean) {
  if (props.disabled || !valid.value || Date.parse(status.value!.expires_at!) <= Date.now() || denied.value || (allow && props.access.mode !== 'allowlist') || ('status' in row && row.status !== 'active')) return;
  const key: Selection = kind.value === 'users' ? (allow ? 'allow_ids' : 'deny_ids') : (allow ? 'allow_department_ids' : 'deny_department_ids');
  const ids = [...new Set([...selectedIds(key), row.id])];
  emit('update:access', { ...props.access, [key]: ids, ...(kind.value === 'departments' ? { [departmentKey(key)]: ids.map(department_id => ({ department_id, include_descendants: includesDescendants(key, department_id) })) } : {}) });
}
function remove(key: Selection, id: string) { if (!props.disabled && !denied.value) emit('update:access', { ...props.access, [key]: selectedIds(key).filter(v => v !== id), ...(key.includes('department') ? { [departmentKey(key)]: selectedIds(key).filter(v => v !== id).map(department_id => ({ department_id, include_descendants: includesDescendants(key, department_id) })) } : {}) }); }
onUnmounted(() => { reset(); clearInterval(timer); });
</script>
<template>
  <section class="directory-picker" :aria-label="t('channels.feishuDir.ariaLabel', { channel: channelName })">
    <header><strong>{{ t('channels.feishuDir.title', { channel: channelName }) }}</strong><NButton :disabled="disabled || loading || syncing || denied" @click="refresh()">{{ opened ? t('channels.shared.refreshDirectoryStatus') : t('channels.feishuDir.loadDirectory') }}</NButton></header>
    <p>{{ t('channels.feishuDir.scopeNote', { channel: channelName }) }}</p>
    <template v-if="opened">
      <p v-if="loading" role="status">{{ t('channels.feishuDir.loading') }}</p><p v-if="syncing" role="status">{{ t('channels.feishuDir.syncing', { channel: channelName }) }}</p>
      <NAlert v-if="error" type="error">{{ error }}</NAlert>
      <NAlert v-if="denied" type="warning">{{ t('channels.feishuDir.denied') }}</NAlert>
      <template v-else>
        <p v-if="status">{{ t('channels.feishuDir.statusSummary', { status: labels[status.status] ?? status.status, version: status.snapshot_version, users: status.user_count, departments: status.department_count }) }}<span v-if="status.synced_at">{{ t('channels.feishuDir.lastSyncedSuffix', { time: status.synced_at }) }}</span></p>
        <p v-if="status?.expires_at">{{ t('channels.feishuDir.expiresWithTtl', { time: status.expires_at }) }}</p>
        <p v-if="status?.error_code">{{ t('channels.feishuDir.syncError', { code: status.error_code }) }}</p><p v-if="valid && status?.status !== 'ready'">{{ t('channels.feishuDir.previousValidNote', { time: status?.expires_at ?? '' }) }}</p>
        <p v-if="status?.status === 'syncing'">{{ t('channels.feishuDir.syncAcceptedNote') }}</p>
        <NAlert v-if="status && !valid && !syncing" type="warning">{{ t('channels.feishuDir.noValidSnapshot') }}</NAlert>
        <NButton :disabled="disabled || loading || syncing || status?.status === 'syncing'" @click="refresh(true)">{{ t('channels.feishuDir.syncChannel', { channel: channelName }) }}</NButton>
        <div v-if="valid" class="directory-search"><NButton :type="kind === 'users' ? 'primary' : 'default'" :disabled="disabled || loading || syncing" @click="changeKind('users')">{{ t('channels.feishuDir.users') }}</NButton><NButton :type="kind === 'departments' ? 'primary' : 'default'" :disabled="disabled || loading || syncing" @click="changeKind('departments')">{{ t('channels.feishuDir.departments') }}</NButton><NInput v-model:value="query" :placeholder="t('channels.feishuDir.searchPlaceholder')" :disabled="disabled || loading || syncing" @keyup.enter="search()" /><NButton :disabled="disabled || loading || syncing" @click="search()">{{ t('channels.feishuDir.searchAction') }}</NButton></div>
        <nav v-if="valid && kind === 'departments'" :aria-label="t('channels.shared.departmentPathAria')" class="directory-search"><NButton size="small" :disabled="disabled || loading || syncing" @click="ascend(-1)">{{ t('channels.feishuDir.rootDepartment') }}</NButton><template v-for="(item,index) in trail" :key="item.id"><span>/</span><NButton size="small" :disabled="disabled || loading || syncing" @click="ascend(index)">{{ item.display_name || item.id }}</NButton></template></nav>
        <p v-if="valid && kind === 'departments'">{{ trail.length ? t('channels.feishuDir.deptHintChild') : (searched ? t('channels.feishuDir.deptHintSearched') : t('channels.feishuDir.deptHintRoot')) }}</p>
        <p v-if="valid && !loading && !syncing && !error && !rows.length">{{ t('channels.feishuDir.empty') }}</p>
        <ul v-if="valid && !error" class="directory-results"><li v-for="row in rows" :key="row.id"><div><strong>{{ row.display_name || row.id }}</strong><small>{{ row.id }}<span v-if="'status' in row && row.status !== 'active'">{{ t('channels.feishuDir.inactiveStatusSuffix') }}</span></small></div><div class="directory-actions"><NButton v-if="'parent_id' in row" size="small" :disabled="disabled || loading || syncing || trail.some(v => v.id === row.id)" @click="descend(row)">{{ t('channels.shared.viewSubDepartments') }}</NButton><NButton size="small" :disabled="disabled || loading || syncing || access.mode !== 'allowlist' || ('status' in row && row.status !== 'active')" @click="add(row,true)">{{ t('channels.shared.addToAllow') }}</NButton><NButton size="small" :disabled="disabled || loading || syncing || ('status' in row && row.status !== 'active')" @click="add(row,false)">{{ t('channels.shared.addToDeny') }}</NButton></div></li></ul>
        <NButton v-if="cursor && valid" :disabled="disabled || loading || syncing" @click="search(true)">{{ t('channels.feishuDir.loadMore') }}</NButton>
      </template>
    </template>
    <div v-for="selection in selections.filter(s => selectedIds(s.key).length)" :key="selection.key" class="directory-selected"><strong>{{ selection.label }}</strong><div v-for="id in selectedIds(selection.key)" :key="id"><span>{{ names[`${selection.type}:${id}`] || t('channels.feishuDir.unresolved') }} · {{ id }}</span><NCheckbox v-if="selection.type === 'departments'" :checked="includesDescendants(selection.key,id)" :disabled="disabled || denied || !valid" @update:checked="value => setDescendants(selection.key,id,value)">{{ t('channels.shared.includeSubDepartments') }}</NCheckbox><NButton size="tiny" :disabled="disabled || denied" @click="remove(selection.key,id)">{{ t('common.action.remove') }}</NButton></div></div>
    <p>{{ t('channels.feishuDir.footerNote') }}</p>
  </section>
</template>
<style scoped>
.directory-picker{border-top:1px solid var(--id-border-subtle);padding-top:16px;margin-top:16px}header,.directory-search,.directory-actions,.directory-results li,.directory-selected>div{display:flex;gap:10px;align-items:center;justify-content:space-between}.directory-search{margin-top:12px}.directory-search .n-select{max-width:100px}.directory-results{list-style:none;padding:0;max-height:320px;overflow:auto}.directory-results li{padding:10px 0;border-bottom:1px solid var(--id-border-subtle)}small{display:block;color:var(--id-text-muted);overflow-wrap:anywhere}.directory-selected{margin-top:12px}.directory-selected>div{margin-top:6px;overflow-wrap:anywhere}p{font-size:12px;color:var(--id-text-muted);line-height:1.7}@media(max-width:600px){.directory-results li{align-items:flex-start;flex-direction:column}.directory-search{flex-wrap:wrap}.directory-search .n-input{min-width:150px;flex:1}}
</style>
