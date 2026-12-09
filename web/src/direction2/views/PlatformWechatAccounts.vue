<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NInput, NSelect } from 'naive-ui';
import WechatCredentialHelp from '../components/WechatCredentialHelp.vue';
import { platformRequest, post } from '../api/platform';
import { wechatAccountsPath, type WechatAccount } from '../api/capabilities';
import { platformSettings } from '../api/platform-settings';
import { t } from '../i18n';

const props = defineProps<{ workspaceId: string; employeeId: string; disabled: boolean; startAdding?: boolean }>();
const selected = defineModel<string[]>({ required: true });
const emit = defineEmits<{ busy: [boolean]; dirty: [boolean] }>();
const accounts = ref<WechatAccount[]>([]);
const loading = ref(true), saving = ref(false), ready = ref(false), editing = ref(false), error = ref(''), ip = ref('');
const appID = ref(''), secret = ref('');
const renameID = ref(''), renameValue = ref('');
const chosen = computed(() => accounts.value.filter(a => selected.value.includes(a.id)));
const path = computed(() => wechatAccountsPath(props.workspaceId, props.employeeId));
const options = computed(() => [
  ...accounts.value.map(a => ({ value: a.id, label: t('channels.wechat.accountOption', { name: a.name, appId: a.app_id }) })),
  ...selected.value.filter(id => !accounts.value.some(a => a.id === id)).map(id => ({ value: id, label: t('channels.wechat.accountHidden') }))
]);
const busy = computed(() => loading.value || saving.value);
const maxAccounts = 10;
watch(busy, value => emit('busy', value), { immediate: true });
watch(() => (editing.value && !!(appID.value || secret.value)) || (!!renameID.value && renameValue.value !== accounts.value.find(a => a.id === renameID.value)?.name), value => emit('dirty', value));
let scope: AbortController | undefined;
watch(path, (url, _, cleanup) => {
  const controller = new AbortController();
  scope = controller;
  cleanup(() => { controller.abort(); secret.value = ''; emit('busy', false); emit('dirty', false); });
  ready.value = false; loading.value = true; saving.value = false; error.value = ''; accounts.value = []; ip.value = ''; renameID.value = ''; clear(); editing.value = !!props.startAdding;
  void Promise.all([
    platformRequest<WechatAccount[]>(url,{ signal: controller.signal }),
    platformSettings.wechatDraftSetup(controller.signal)
  ]).then(([rows, setup]) => {
    if (!controller.signal.aborted) { accounts.value = rows; ip.value = setup.egress_ip; ready.value = true; }
  }).catch(e => {
    if (!controller.signal.aborted) error.value = e instanceof Error ? e.message : t('channels.wechat.loadFailed');
  }).finally(() => { if (!controller.signal.aborted) loading.value = false; });
}, { immediate: true });
function clear() { editing.value = false; appID.value = ''; secret.value = ''; }
async function save() {
  if (busy.value || !ready.value || props.disabled || !ip.value || selected.value.length >= maxAccounts) return;
  const normalized = appID.value.trim().toLowerCase();
  if (!/^wx[0-9a-f]{16}$/.test(normalized) || !/^[0-9a-fA-F]{32}$/.test(secret.value)) { error.value = t('channels.wechat.invalidCredentials'); return; }
  const existing = accounts.value.find(a => a.app_id === normalized);
  if (existing) {
    error.value = t('channels.wechat.duplicateAppId');
    return;
  }
  const signal = scope?.signal || null;
  saving.value = true; error.value = '';
  try {
    const a = await platformRequest<WechatAccount>(path.value, { method:'POST', body:JSON.stringify({ app_id:normalized, app_secret:secret.value }), signal });
    if (signal?.aborted) return;
    accounts.value = [...accounts.value, a];
    if (!selected.value.includes(a.id)) selected.value = [...selected.value, a.id];
    clear();
  } catch (e) {
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : t('channels.wechat.verifyFailed');
  } finally { if (!signal?.aborted) saving.value = false; }
}
async function rename() {
  const id = renameID.value, name = renameValue.value.trim();
  if (!id || !name || busy.value || props.disabled) return;
  const signal = scope?.signal || null;
  saving.value = true; error.value = '';
  try {
    const a = await platformRequest<WechatAccount>(path.value + '/' + encodeURIComponent(id), { method:'PATCH', body:JSON.stringify({ name }), signal });
    if (signal?.aborted) return;
    accounts.value = accounts.value.map(row => row.id === a.id ? a : row);
    renameID.value = '';
  } catch (e) {
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : t('channels.wechat.renameFailed');
  } finally { if (!signal?.aborted) saving.value = false; }
}
async function refreshName(id: string) {
  if (busy.value || props.disabled || editing.value || renameID.value) return;
  const signal = scope?.signal || null;
  saving.value = true; error.value = '';
  try {
    const fresh = await platformRequest<WechatAccount>(path.value + '/' + encodeURIComponent(id) + '/refresh-name', { ...post({}), signal });
    if (!signal?.aborted) accounts.value = accounts.value.map(row => row.id === fresh.id ? fresh : row);
  } catch (e) {
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : t('channels.wechat.refreshNameFailed');
  } finally { if (!signal?.aborted) saving.value = false; }
}
function setSelected(values: string[]) {
  if (values.length <= maxAccounts) { selected.value = values; error.value = ''; }
  else error.value = t('channels.wechat.maxAccountsError');
}
</script>

<template>
  <NAlert v-if="error" type="error">{{ error }}</NAlert>
  <NSelect v-if="options.length" :value="selected" multiple filterable :virtual-scroll="false" :max-tag-count="4" @update:value="setSelected" :loading="loading" :options="options" :disabled="disabled || busy || !ready || editing || !!renameID" :placeholder="t('channels.shared.selectExistingAccountPlaceholder')" />
  <div v-for="a in chosen" :key="a.id" class="resource-fieldset-head">
    <template v-if="renameID === a.id">
      <NInput v-model:value="renameValue" :maxlength="100" :disabled="busy || disabled" :input-props="{ 'aria-label': t('channels.wechat.accountNameAria') }" @keydown.enter.prevent="rename" />
      <NButton size="tiny" :disabled="busy || disabled || !renameValue.trim()" @click="rename">{{ t('channels.wechat.saveName') }}</NButton>
      <NButton size="tiny" quaternary :disabled="busy" @click="renameID=''">{{ t('common.action.cancel') }}</NButton>
    </template>
    <template v-else>
      <span>{{ a.name }}</span>
      <div>
        <NButton size="tiny" quaternary :disabled="busy || disabled || editing || !!renameID" @click="renameID=a.id; renameValue=a.name">{{ t('channels.wechat.rename') }}</NButton>
        <NButton size="tiny" quaternary :disabled="busy || disabled || editing || !!renameID" @click="refreshName(a.id)">{{ t('channels.wechat.refreshName') }}</NButton>
      </div>
    </template>
  </div>
  <NButton v-if="!editing" size="small" :disabled="disabled || busy || !ready || !!renameID || selected.length >= maxAccounts" @click="editing=true">{{ t('channels.wechat.addAccount') }}</NButton>
  <div v-else class="resource-fieldset">
    <NAlert :type="ip ? 'info' : 'warning'">
      <WechatCredentialHelp />
      <p>{{ t('channels.wechat.egressIpLabel') }}<code>{{ ip || t('channels.wechat.notConfigured') }}</code></p>
    </NAlert>
    <label>{{ t('channels.wechat.appIdLabel') }}<NInput v-model:value="appID" :disabled="disabled || busy" :input-props="{ 'aria-label': t('channels.wechat.appIdLabel') }" /></label>
    <label>{{ t('channels.wechat.appSecretLabel') }}<NInput v-model:value="secret" type="password" :disabled="disabled || busy" :input-props="{ 'aria-label': t('channels.wechat.appSecretLabel'), autocomplete:'new-password' }" /></label>
    <NButton size="small" type="primary" :loading="saving" :disabled="disabled || busy || !ip || selected.length >= maxAccounts" @click="save">{{ t('channels.wechat.testAndSave') }}</NButton>
    <NButton size="small" quaternary :disabled="busy" @click="clear">{{ t('common.action.cancel') }}</NButton>
  </div>
</template>
