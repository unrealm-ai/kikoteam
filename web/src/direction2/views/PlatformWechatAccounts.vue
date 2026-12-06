<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NInput, NSelect } from 'naive-ui';
import WechatCredentialHelp from '../components/WechatCredentialHelp.vue';
import { platformRequest, post } from '../api/platform';
import { wechatAccountsPath, type WechatAccount } from '../api/capabilities';
import { platformSettings } from '../api/platform-settings';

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
  ...accounts.value.map(a => ({ value: a.id, label: `${a.name}（${a.app_id}）` })),
  ...selected.value.filter(id => !accounts.value.some(a => a.id === id)).map(id => ({ value: id, label: '账号暂不可见' }))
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
    if (!controller.signal.aborted) error.value = e instanceof Error ? e.message : '读取公众号账号失败';
  }).finally(() => { if (!controller.signal.aborted) loading.value = false; });
}, { immediate: true });
function clear() { editing.value = false; appID.value = ''; secret.value = ''; }
async function save() {
  if (busy.value || !ready.value || props.disabled || !ip.value || selected.value.length >= maxAccounts) return;
  const normalized = appID.value.trim().toLowerCase();
  if (!/^wx[0-9a-f]{16}$/.test(normalized) || !/^[0-9a-fA-F]{32}$/.test(secret.value)) { error.value = '请检查 AppID 和 AppSecret'; return; }
  const existing = accounts.value.find(a => a.app_id === normalized);
  if (existing) {
    error.value = '此 AppID 已绑定，请从此员工已有的账号中选择。';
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
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : '公众号验证失败';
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
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : '保存名称失败';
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
    if (!signal?.aborted) error.value = e instanceof Error ? e.message : '刷新公众号名称失败';
  } finally { if (!signal?.aborted) saving.value = false; }
}
function setSelected(values: string[]) {
  if (values.length <= maxAccounts) { selected.value = values; error.value = ''; }
  else error.value = '一个能力包最多绑定 10 个公众号。';
}
</script>

<template>
  <NAlert v-if="error" type="error">{{ error }}</NAlert>
  <NSelect v-if="options.length" :value="selected" multiple filterable :virtual-scroll="false" :max-tag-count="4" @update:value="setSelected" :loading="loading" :options="options" :disabled="disabled || busy || !ready || editing || !!renameID" placeholder="选择此员工已有的账号" />
  <div v-for="a in chosen" :key="a.id" class="resource-fieldset-head">
    <template v-if="renameID === a.id">
      <NInput v-model:value="renameValue" :maxlength="100" :disabled="busy || disabled" :input-props="{ 'aria-label': '公众号账号名称' }" @keydown.enter.prevent="rename" />
      <NButton size="tiny" :disabled="busy || disabled || !renameValue.trim()" @click="rename">保存名称</NButton>
      <NButton size="tiny" quaternary :disabled="busy" @click="renameID=''">取消</NButton>
    </template>
    <template v-else>
      <span>{{ a.name }}</span>
      <div>
        <NButton size="tiny" quaternary :disabled="busy || disabled || editing || !!renameID" @click="renameID=a.id; renameValue=a.name">改名称</NButton>
        <NButton size="tiny" quaternary :disabled="busy || disabled || editing || !!renameID" @click="refreshName(a.id)">从微信刷新名称</NButton>
      </div>
    </template>
  </div>
  <NButton v-if="!editing" size="small" :disabled="disabled || busy || !ready || !!renameID || selected.length >= maxAccounts" @click="editing=true">添加公众号账号</NButton>
  <div v-else class="resource-fieldset">
    <NAlert :type="ip ? 'info' : 'warning'">
      <WechatCredentialHelp />
      <p>KIKO 出口 IP：<code>{{ ip || '尚未配置' }}</code></p>
    </NAlert>
    <label>公众号 AppID<NInput v-model:value="appID" :disabled="disabled || busy" :input-props="{ 'aria-label': '公众号 AppID' }" /></label>
    <label>公众号 AppSecret<NInput v-model:value="secret" type="password" :disabled="disabled || busy" :input-props="{ 'aria-label': '公众号 AppSecret', autocomplete:'new-password' }" /></label>
    <NButton size="small" type="primary" :loading="saving" :disabled="disabled || busy || !ip || selected.length >= maxAccounts" @click="save">测试并保存账号</NButton>
    <NButton size="small" quaternary :disabled="busy" @click="clear">取消</NButton>
  </div>
</template>
