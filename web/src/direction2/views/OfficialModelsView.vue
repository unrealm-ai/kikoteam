<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NDrawer, NDrawerContent, NEmpty, NForm, NFormItem, NInput, NPagination, NSelect, NTable } from 'naive-ui';
import { platformRequest, post } from '../api/platform';
import { modelProtocolLabel, modelProtocols, type ModelPrices } from '../api/models';
import type { ModelProtocol } from '../types';
import { t } from '../i18n';

interface OfficialModel {
  id: string; name: string; protocol: ModelProtocol; base_url: string; upstream_model_id: string;
  has_key: boolean; prices: ModelPrices; enabled: boolean; validated: boolean; is_default: boolean; version: number;
}
interface OfficialModelPage {items: OfficialModel[]; total: number}
const blank = () => ({name:'', protocol:'chat_completions' as ModelProtocol, base_url:'', upstream_model_id:'',
  api_key:'', omitKey:false, enabled:true, is_default:false, input:'', output:'', cache_read:'', cache_write:''});
const form = ref(blank()), items = ref<OfficialModel[]>([]), existing = ref<OfficialModel>();
const page = ref(1), total = ref(0), loading = ref(false), busy = ref(false), editing = ref(false);
const testing = ref(false), now = ref(Date.now());
const clock = setInterval(() => { now.value = Date.now(); }, 1000);
const error = ref(''), formError = ref(''), probe = ref(''), notice = ref('');
const receipt = ref<{token:string; stamp:string; expires:string}>();
let listRequest: AbortController | undefined;
let editRequest: AbortController | undefined;

const allowedProtocols = modelProtocols.filter(p => p.value !== 'codex_local');
const fields = computed(() => ({
  name: form.value.name, protocol: form.value.protocol, upstream_model_id: form.value.upstream_model_id,
  base_url: form.value.base_url,
  ...(form.value.omitKey ? {api_key: ''} : form.value.api_key ? {api_key: form.value.api_key} : {}),
  ...(existing.value ? {version: existing.value.version} : {})
}));
const stamp = computed(() => JSON.stringify(fields.value));
const validReceipt = computed(() => receipt.value?.stamp === stamp.value && Date.parse(receipt.value.expires) > now.value);
const canSave = computed(() => !busy.value);

async function load() {
  listRequest?.abort();
  const request = listRequest = new AbortController();
  loading.value = true;
  error.value = '';
  try {
    const result = await platformRequest<OfficialModelPage>(`/platform-models?page=${page.value}`, {signal:request.signal});
    if (request.signal.aborted) return;
    items.value = result.items;
    total.value = result.total;
  } catch (e) {
    if (!request.signal.aborted) {
      error.value = e instanceof Error ? e.message : t('settings.models.loadFailed');
    }
  } finally { if (!request.signal.aborted) loading.value = false; }
}
function open(model?: OfficialModel) {
  editRequest?.abort();
  existing.value = model;
  form.value = model ? {...blank(), name:model.name, protocol:model.protocol, base_url:model.base_url,
    upstream_model_id:model.upstream_model_id, enabled:model.enabled, is_default:model.is_default,
    input:model.prices.input, output:model.prices.output,
    cache_read:model.prices.cache_read ?? '', cache_write:model.prices.cache_write ?? ''} : blank();
  receipt.value = undefined;
  formError.value = probe.value = '';
  editing.value = true;
}
async function test() {
  if (busy.value) return;
  const request = editRequest = new AbortController();
  const tested = stamp.value;
  busy.value = testing.value = true;
  formError.value = probe.value = '';
  receipt.value = undefined;
  try {
    const result = await platformRequest<{connected:boolean; usage_available:boolean; receipt?:string; expires_at?:string}>(
      '/platform-models/test', {...post({...fields.value, ...(existing.value ? {id:existing.value.id} : {})}), signal:request.signal});
    if (request.signal.aborted || tested !== stamp.value) return;
    if (result.receipt && result.expires_at) {
      now.value = Date.now();
      receipt.value = {token:result.receipt, stamp:tested, expires:result.expires_at};
      probe.value = t('settings.models.probeSuccess');
    } else formError.value = result.connected ? t('settings.models.probeNoUsage') : t('settings.models.probeFailed');
  } catch (e) {
    if (!request.signal.aborted) formError.value = e instanceof Error ? e.message : t('settings.models.testFailed');
  } finally { if (!request.signal.aborted) busy.value = testing.value = false; }
}
async function save() {
  now.value = Date.now();
  if (!canSave.value) return;
  const request = editRequest = new AbortController();
  busy.value = true;
  formError.value = '';
  try {
    const f = form.value;
    const tested = receipt.value;
    const body = {...fields.value, enabled:f.enabled, is_default:f.enabled && f.is_default,
      prices:{input:f.input, output:f.output, cache_read:f.cache_read || null, cache_write:f.cache_write || null},
      ...(tested?.stamp === stamp.value && Date.parse(tested.expires) > Date.now() ? {test_receipt:tested.token} : {})};
    await platformRequest(existing.value ? `/platform-models/${existing.value.id}` : '/platform-models',
      {method:existing.value ? 'PATCH' : 'POST', body:JSON.stringify(body), signal:request.signal});
    if (request.signal.aborted) return;
    editing.value = false;
    form.value = blank();
    notice.value = t('settings.models.savedNotice');
    await load();
  } catch (e) {
    if (!request.signal.aborted) formError.value = e instanceof Error ? e.message : t('settings.shared.saveFailed');
  } finally { if (!request.signal.aborted) busy.value = false; }
}
onMounted(() => void load());
onUnmounted(() => {listRequest?.abort(); editRequest?.abort(); clearInterval(clock);});
</script>

<template>
  <section class="official">
    <header class="panel-top-actions">
      <div class="panel-top-copy">
        <h2>{{ t('settings.models.title') }}</h2>
        <p class="sub-desc">{{ t('settings.models.desc') }}</p>
      </div>
      <NButton type="primary" size="small" @click="open()">{{ t('settings.models.addButton') }}</NButton>
    </header>

    <NAlert v-if="error" type="error">{{error}} <NButton text @click="load">{{ t('common.action.retry') }}</NButton></NAlert>
    <NAlert v-if="notice" type="success">{{notice}}</NAlert>

    <div v-if="loading" class="settings-card official-state-card">
      <p class="sub-desc">{{ t('settings.models.loading') }}</p>
    </div>
    <div v-else-if="!items.length && !error" class="settings-card official-state-card">
      <NEmpty :description="t('settings.models.empty')">
        <template #extra>
          <NButton size="small" type="primary" @click="open()">{{ t('settings.models.addButton') }}</NButton>
        </template>
      </NEmpty>
    </div>
    <div v-else class="members-table-card table-wrap">
      <NTable :bordered="false" :single-line="false">
        <thead>
          <tr>
            <th>{{ t('settings.models.colName') }}</th>
            <th>{{ t('settings.models.colProtocol') }}</th>
            <th>{{ t('settings.models.colPrice') }}</th>
            <th>{{ t('settings.shared.colStatus') }}</th>
            <th class="col-actions">{{ t('settings.shared.colActions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="m in items" :key="m.id" :class="{ 'row-disabled': !m.enabled }">
            <td>
              <div class="model-name-cell">
                <div class="model-title-row">
                  <strong>{{m.name}}</strong>
                  <span v-if="m.is_default" class="default-micro-badge">{{ t('settings.models.defaultBadge') }}</span>
                </div>
                <code class="mono-text model-sub-code" :title="m.upstream_model_id">{{m.upstream_model_id}}</code>
              </div>
            </td>
            <td>
              <div class="model-name-cell">
                <span class="protocol-micro-pill">{{modelProtocolLabel(m.protocol)}}</span>
                <code class="mono-text model-sub-code" :title="m.base_url">{{m.base_url}}</code>
              </div>
            </td>
            <td>
              <div class="model-name-cell">
                <span class="tabular-num price-main">{{ t('settings.models.pricePerMillion', { input: m.prices.input, output: m.prices.output }) }}</span>
                <span v-if="m.prices.cache_read || m.prices.cache_write" class="muted-text tabular-num price-sub">
                  {{ t('settings.models.cachePriceSummary', {
                    read: m.prices.cache_read ?? t('settings.models.sameAsInput'),
                    write: m.prices.cache_write ?? t('settings.models.sameAsInput'),
                  }) }}
                </span>
              </div>
            </td>
            <td>
              <div class="model-status-cell">
                <span class="status-pill" :class="m.enabled ? 'status-pill--success' : 'status-pill--muted'">
                  <span class="status-dot" :class="m.enabled ? 'dot--success' : 'dot--muted'"></span>
                  <span>{{m.enabled ? (m.is_default ? t('settings.models.statusDefaultEnabled') : t('common.state.enabled')) : t('common.state.disabled')}}</span>
                </span>
                <span class="neutral-pill">{{ m.has_key ? t('settings.models.authConfigured') : t('settings.models.authNone') }}</span>
              </div>
            </td>
            <td class="col-actions">
              <div class="table-action-btns">
                <NButton size="small" secondary @click="open(m)">{{ t('common.action.edit') }}</NButton>
              </div>
            </td>
          </tr>
        </tbody>
      </NTable>
    </div>

    <div v-if="total > 20" class="official-pagination">
      <NPagination :page="page" :page-size="20" :item-count="total" @update:page="p=>{page=p;load()}"/>
    </div>

    <NDrawer v-model:show="editing" :width="'min(580px, 96vw)'" :mask-closable="!busy" :close-on-esc="!busy">
      <NDrawerContent :title="existing ? t('settings.models.editTitle') : t('settings.models.addButton')" :closable="!busy">
        <div class="drawer-stack">
          <NAlert v-if="formError" type="error">{{formError}}</NAlert>
          <NAlert v-if="probe && validReceipt" type="success">{{probe}}</NAlert>
          <NAlert v-if="probe && !validReceipt && receipt?.stamp === stamp" type="warning">{{ t('resources.models.test.expired') }}</NAlert>
          <NForm :disabled="busy" label-placement="top">
            <div class="drawer-section">
              <h3 class="drawer-section-title">{{ t('settings.models.sectionConnection') }}</h3>
              <NFormItem :label="t('settings.models.fieldName')" label-for="official-model-name"><NInput :input-props="{ id: 'official-model-name' }" v-model:value="form.name" :placeholder="t('settings.models.fieldNamePlaceholder')" /></NFormItem>
              <div class="prices">
                <NFormItem :label="t('settings.models.fieldProtocol')"><NSelect v-model:value="form.protocol" :options="allowedProtocols" :virtual-scroll="false" :aria-label="t('settings.models.fieldProtocol')"/></NFormItem>
                <NFormItem :label="t('settings.models.fieldUpstreamId')" label-for="official-model-id"><NInput :input-props="{ id: 'official-model-id' }" v-model:value="form.upstream_model_id" :placeholder="t('settings.models.fieldUpstreamIdPlaceholder')" /></NFormItem>
              </div>
              <NFormItem :label="t('settings.models.fieldBaseUrl')"><NInput v-model:value="form.base_url" placeholder="https://provider.example/v1"/></NFormItem>
            </div>

            <div class="drawer-section">
              <h3 class="drawer-section-title">{{ t('settings.models.sectionAuth') }}</h3>
              <NFormItem :label="t('settings.models.fieldApiKey')">
                <NInput v-model:value="form.api_key" type="password" show-password-on="click" autocomplete="new-password"
                  :disabled="form.omitKey" :placeholder="existing?.has_key ? t('settings.models.fieldApiKeyKeepPlaceholder') : t('settings.models.fieldApiKeyPlaceholder')"/>
              </NFormItem>
              <div class="setting-toggle-box">
                <NCheckbox v-model:checked="form.omitKey">{{ t('settings.models.fieldOmitKey') }}</NCheckbox>
              </div>
            </div>

            <div class="drawer-section">
              <h3 class="drawer-section-title">{{ t('settings.models.sectionPricing') }}</h3>
              <div class="prices">
                <NFormItem :label="t('settings.models.fieldInputPrice')" label-for="official-model-input-price"><NInput :input-props="{ id: 'official-model-input-price' }" v-model:value="form.input" :placeholder="t('settings.models.priceUnitPlaceholder')"/></NFormItem>
                <NFormItem :label="t('settings.models.fieldOutputPrice')" label-for="official-model-output-price"><NInput :input-props="{ id: 'official-model-output-price' }" v-model:value="form.output" :placeholder="t('settings.models.priceUnitPlaceholder')"/></NFormItem>
                <NFormItem :label="t('settings.models.fieldCacheReadPrice')" label-for="official-model-cache-read-price"><NInput :input-props="{ id: 'official-model-cache-read-price' }" v-model:value="form.cache_read" :placeholder="t('settings.models.cachePricePlaceholder')"/></NFormItem>
                <NFormItem :label="t('settings.models.fieldCacheWritePrice')" label-for="official-model-cache-write-price"><NInput :input-props="{ id: 'official-model-cache-write-price' }" v-model:value="form.cache_write" :placeholder="t('settings.models.cachePricePlaceholder')"/></NFormItem>
              </div>
            </div>

            <div class="drawer-section">
              <h3 class="drawer-section-title">{{ t('settings.models.sectionPolicy') }}</h3>
              <div class="setting-toggle-box">
                <div class="setting-toggle-row">
                  <NCheckbox v-model:checked="form.enabled">{{ t('common.action.enable') }}</NCheckbox>
                  <NCheckbox v-model:checked="form.is_default" :disabled="!form.enabled">{{ t('settings.models.fieldIsDefault') }}</NCheckbox>
                </div>
                <p class="setting-toggle-help">{{ t('settings.models.testRequiredHint') }}</p>
              </div>
            </div>
          </NForm>
        </div>
        <template #footer>
          <div class="modal-footer-actions">
            <NButton :disabled="busy" @click="editing = false">{{ t('common.action.cancel') }}</NButton>
            <NButton :disabled="busy" :loading="testing" secondary @click="test">{{ t('settings.models.testButton') }}</NButton>
            <NButton type="primary" :disabled="!canSave" :loading="busy && !testing" @click="save">{{ t('common.action.save') }}</NButton>
          </div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </section>
</template>

<style scoped>
.official {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.official-state-card {
  padding: 36px 20px;
  align-items: center;
  justify-content: center;
}
.table-wrap {
  overflow-x: auto;
}
.table-wrap :deep(.n-table th) {
  background: var(--id-bg-canvas);
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-muted);
}
.row-disabled td {
  opacity: 0.6;
}
.model-name-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.model-title-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.model-sub-code {
  display: inline-block;
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.model-status-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.price-main {
  font-size: 13px;
  color: var(--id-text-primary);
}
.price-sub {
  font-size: 11px;
}
.official-pagination {
  display: flex;
  justify-content: flex-end;
}
.drawer-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.drawer-section {
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 14px 16px;
  margin-bottom: 14px;
}
.drawer-section:last-child {
  margin-bottom: 0;
}
.drawer-section-title {
  margin: 0 0 12px 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
}
.prices {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 12px;
}
@media (max-width: 760px) {
  .prices {
    grid-template-columns: 1fr;
  }
}
</style>

<style scoped src="../components/workspace-settings-shared.css"></style>
