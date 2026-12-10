<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue';
import {
  NButton, NInput, NSelect, NEmpty, NForm, NFormItem, NDrawer, NDrawerContent,
  NAlert, NPopconfirm, NPagination, NSkeleton, NTabs, NTab, useMessage
} from 'naive-ui';
import { activeWorkspaceId } from '../api/client';
import { platformRequest } from '../api/platform';
import { modelProfilesApi, modelProtocolLabel, modelProtocols, effectiveCodexDefault, type ModelProfile, type ModelConfiguration, type ModelTestResult, type ModelCaseResult, type LocalCodexModel } from '../api/models';
import { formatDateTime, t } from '../i18n';

const message = useMessage();
const profiles = ref<ModelProfile[]>([]);
const role = ref('');
const developerMode = ref(false);
const canManage = computed(() => ['owner', 'admin'].includes(role.value));
const loading = ref(false);
const error = ref('');
const page = ref(1);
const total = ref(0);
const show = ref(false);
const existing = ref<ModelProfile>();
const fresh = (): ModelConfiguration & {base_url:string} => ({ name: '', description: '', protocol: 'chat_completions', base_url: '', model_id: '' });
const form = ref(fresh());
const key = ref('');
const testing = ref(false);
const saving = ref(false);
const actionBusy = ref(false);
const result = ref<ModelTestResult>();
const defaultEffort = ref('');
const testError = ref('');
const now = ref(Date.now());
let epoch = 0;
let testEpoch = 0;
let loadController: AbortController | undefined;
let testController: AbortController | undefined;
let discoveryController: AbortController | undefined;
const createTab = ref<'api' | 'local'>('api');
const discoveredModels = ref<LocalCodexModel[]>([]);
const selectedCodex = ref<string | null>(null);
const selectedReasoning = computed(() => discoveredModels.value.find(m => m.id === selectedCodex.value)?.reasoning);
const newLocalCodex = computed(() => !existing.value && createTab.value === 'local' && developerMode.value && discoveredModels.value.length > 0);
const showModelTabs = computed(() => !existing.value && developerMode.value && discoveredModels.value.length > 0);
const clock = setInterval(() => { now.value = Date.now(); }, 1000);
const localCodex = computed(() => newLocalCodex.value || form.value.protocol === 'codex_local');
const allowedProtocols = computed(() => existing.value
  ? modelProtocols.filter(p => (p.value === 'codex_local') === (existing.value?.protocol === 'codex_local'))
  : modelProtocols.filter(p => p.value !== 'codex_local'));
const isLocalBlocked = (protocol: ModelProfile['protocol']) => protocol === 'codex_local' && !developerMode.value;
const localBlocked = computed(() => isLocalBlocked(form.value.protocol));
function normalizedBaseURL(value: string): string {
  try {
    const url = new URL(value.trim());
    url.pathname = url.pathname.replace(/\/+$/, '') || '/v1';
    return url.href;
  } catch { return value.trim(); }
}
const needsExplicitKey = computed(() => !localCodex.value && !!existing.value?.has_key && normalizedBaseURL(form.value.base_url) !== normalizedBaseURL(existing.value.base_url));
const expiry = computed(() => result.value ? Date.parse(result.value.expires_at) : 0);
const canSave = computed(() => canManage.value && !localBlocked.value && !testing.value && !saving.value &&
  (newLocalCodex.value ? !!selectedCodex.value : !!result.value?.receipt && result.value.text.status === 'passed' && expiry.value > now.value && !!form.value.name.trim()));
function changeCreateTab(value: 'api' | 'local') {
  if (saving.value || value === createTab.value) return;
  invalidate();
  createTab.value = value;
}
function invalidate() {
  ++testEpoch;
  testController?.abort();
  testing.value = false;
  result.value = undefined;
  testError.value = '';
}
watch([form, key], invalidate, { deep: true, flush: 'sync' });
watch(show, value => { if (!value) { invalidate(); discoveryController?.abort(); key.value = ''; } });
watch(selectedCodex, () => { if (!existing.value) { testError.value = ''; defaultEffort.value = ''; } });
async function discoverLocalCodex() {
  const workspace = activeWorkspaceId.value;
  const controller = new AbortController();
  discoveryController = controller;
  try {
    const data = await modelProfilesApi.discoverLocalCodex(workspace, controller.signal);
    if (controller.signal.aborted || workspace !== activeWorkspaceId.value || !show.value || !developerMode.value) return;
    discoveredModels.value = data.items;
    selectedCodex.value = data.items.find(model => model.is_default)?.id ?? data.items[0]?.id ?? null;
  } catch { /* Missing or temporarily unavailable Codex leaves the API form unchanged. */ }
}
function open(profile?: ModelProfile) {
  invalidate();
  discoveryController?.abort();
  discoveredModels.value = [];
  selectedCodex.value = null;
  createTab.value = 'api';
  existing.value = profile;
  defaultEffort.value = profile?.codex_reasoning?.configured_default || '';
  form.value = profile ? { name: profile.name, description: profile.description || '', protocol: profile.protocol, base_url: profile.base_url, model_id: profile.model_id } : fresh();
  key.value = '';
  show.value = true;
  if (!profile && developerMode.value) void discoverLocalCodex();
}
function config(): ModelConfiguration {
  const f = form.value;
  return {
    name: f.name.trim(), description: f.description.trim(), protocol: f.protocol, model_id: f.model_id.trim(),
    ...(!localCodex.value ? {base_url: f.base_url.trim(), ...(key.value.trim() ? {api_key: key.value.trim()} : {})} : {})
  };
}
async function load() {
  const current = ++epoch;
  loadController?.abort();
  loadController = new AbortController();
  const workspace = activeWorkspaceId.value;
  profiles.value = []; role.value = ''; error.value = ''; loading.value = true;
  if (!workspace) { loading.value = false; return; }
  try {
    const [list, workspaceInfo] = await Promise.all([
      modelProfilesApi.list(workspace, page.value, loadController.signal),
      platformRequest<{ role: string }>(`/workspaces/${encodeURIComponent(workspace)}`, { signal: loadController.signal })
    ]);
    if (current !== epoch) return;
    profiles.value = list.items; total.value = list.total; role.value = workspaceInfo.role;
    developerMode.value = list.developer_mode_enabled === true;
    if (!developerMode.value && show.value && localCodex.value) {
      invalidate();
      if (!existing.value) form.value.protocol = 'chat_completions';
    }
  } catch (err) {
    if (current === epoch) error.value = err instanceof Error ? err.message : t('resources.models.error.loadFailed');
  } finally { if (current === epoch) loading.value = false; }
}
watch(activeWorkspaceId, () => { show.value = false; invalidate(); page.value = 1; void load(); }, { immediate: true });
watch(page, () => { void load(); });
async function runTest() {
  if (!canManage.value || localBlocked.value || testing.value || saving.value) return;
  if (!localCodex.value && (!existing.value?.has_key || needsExplicitKey.value) && !key.value.trim()) { testError.value = needsExplicitKey.value ? t('resources.models.error.baseUrlChangedNeedKey') : t('resources.models.error.apiKeyRequired'); return; }
  if (!form.value.name.trim() || (!localCodex.value && !form.value.base_url.trim()) || !form.value.model_id.trim()) {
    testError.value = localCodex.value ? t('resources.models.codex.requiredFields') : t('resources.models.error.requiredFields');
    return;
  }
  invalidate();
  const current = testEpoch;
  const workspace = activeWorkspaceId.value;
  testController = new AbortController(); testing.value = true;
  try {
    const response = await modelProfilesApi.test(workspace, config(), existing.value, testController.signal);
    if (current !== testEpoch || workspace !== activeWorkspaceId.value || !show.value) return;
    if (!response.codex_reasoning?.options.includes(defaultEffort.value)) defaultEffort.value = '';
    result.value = response; now.value = Date.now();
  } catch (err) {
    if (current === testEpoch) testError.value = err instanceof Error && err.name === 'TimeoutError' ? t('resources.models.error.testTimeout') : err instanceof Error ? err.message : t('resources.models.error.testFailed');
  } finally { if (current === testEpoch) testing.value = false; }
}
async function save() {
  now.value = Date.now();
  if (!canSave.value) return;
  const workspace = activeWorkspaceId.value;
  const current = epoch;
  saving.value = true;
  try {
    if (newLocalCodex.value && selectedCodex.value) {
      await modelProfilesApi.saveDiscoveredCodex(workspace, {
        name: form.value.name.trim(),
        description: form.value.description.trim(),
        model_id: selectedCodex.value,
        ...(defaultEffort.value ? {codex_default_effort: defaultEffort.value} : {}),
      });
    } else if (result.value) {
      await modelProfilesApi.save(workspace, config(), result.value.receipt, existing.value, localCodex.value ? defaultEffort.value : undefined);
    } else {
      return;
    }
    if (workspace !== activeWorkspaceId.value || current !== epoch) return;
    show.value = false; message.success(t('resources.models.toast.saved'));
    await load(); // load has its own error state; never turn a successful save into failure.
  } catch (err) {
    if (workspace === activeWorkspaceId.value && current === epoch) testError.value = err instanceof Error ? err.message : t('resources.common.saveFailed');
  } finally { saving.value = false; }
}
async function action(kind: 'status' | 'setDefault' | 'revokeKey', profile: ModelProfile) {
  if (!canManage.value || actionBusy.value || (kind === 'status' && !profile.enabled && isLocalBlocked(profile.protocol))) return;
  const workspace = activeWorkspaceId.value; const current = epoch; actionBusy.value = true;
  try {
    await modelProfilesApi[kind](workspace, profile);
    if (workspace !== activeWorkspaceId.value || current !== epoch) return;
    message.success(t('resources.models.toast.updated')); await load();
  } catch (err) { if (workspace === activeWorkspaceId.value && current === epoch) message.error(err instanceof Error ? err.message : t('resources.common.actionFailed')); }
  finally { actionBusy.value = false; }
}
function status(value: string) {
  return ({
    passed: t('resources.models.status.passed'),
    failed: t('resources.models.status.failed'),
    unsupported: t('resources.models.status.unsupported'),
    unknown: t('resources.models.status.unknown'),
  } as Record<string, string>)[value] || t('resources.models.status.unknown');
}
function cases(value: ModelTestResult): { id: 'text' | 'image'; name: string; result: ModelCaseResult }[] {
  if (localCodex.value) return [{ id: 'text', name: t('resources.models.codex.caseTitle'), result: value.text }];
  return [
    { id: 'text', name: t('resources.models.case.text'), result: value.text },
    { id: 'image', name: t('resources.models.case.image'), result: value.image },
  ];
}
onUnmounted(() => { ++epoch; invalidate(); discoveryController?.abort(); loadController?.abort(); clearInterval(clock); });
</script>

<template>
  <section class="tab-content-panel">
    <div class="panel-action-bar">
      <div class="resource-toolbar-copy">
        <p v-if="developerMode" class="panel-hint"><strong>{{ t('resources.models.codex.hintLead') }}</strong>{{ t('resources.models.codex.hintBody') }}</p>
        <p v-else-if="!loading && !error" class="panel-hint">{{ t('resources.models.codex.developerModeOff') }}</p>
      </div>
      <NButton v-if="canManage" type="primary" size="small" @click="open()">{{ t('resources.models.action.add') }}</NButton>
    </div>

    <div v-if="loading" class="resource-loading">
      <div v-for="n in 3" :key="'m-sk-' + n" class="resource-skeleton-card">
        <NSkeleton text style="width: 55%; height: 18px;" />
        <NSkeleton style="height: 84px; border-radius: 6px;" />
        <NSkeleton text style="width: 80%; height: 22px;" />
      </div>
    </div>
    <NAlert v-else-if="error" type="error" :title="t('resources.models.error.alertTitle')">
      <p style="margin: 0 0 8px 0;">{{ error }}</p>
      <NButton size="small" @click="load">{{ t('common.action.retry') }}</NButton>
    </NAlert>
    <template v-else>
      <NAlert v-if="!canManage" type="info">{{ t('resources.models.readonlyNotice') }}</NAlert>
      <div v-if="!profiles.length" class="empty-panel-box">
        <NEmpty :description="t('resources.models.empty')">
          <template v-if="canManage" #extra>
            <NButton size="small" type="primary" @click="open()">{{ t('resources.models.action.add') }}</NButton>
          </template>
        </NEmpty>
      </div>
      <div v-else class="models-grid">
        <div
          v-for="m in profiles"
          :key="m.id"
          class="model-card"
          :class="{ 'is-default': m.is_default, disabled: !m.enabled || isLocalBlocked(m.protocol) }"
        >
          <div class="m-card-header">
            <div class="m-title-group">
              <div class="m-title-row">
                <h4 class="m-name" :title="m.name">{{ m.name }}</h4>
                <span v-if="m.is_default" class="default-micro-badge">{{ t('resources.models.badge.default') }}</span>
              </div>
              <div class="m-title-badges">
                <span class="protocol-micro-pill">
                  {{ modelProtocolLabel(m.protocol) }}
                </span>
              </div>
            </div>
            <span class="status-pill" :class="isLocalBlocked(m.protocol) || m.validated === false ? 'status-pill--warning' : m.enabled ? 'status-pill--success' : 'status-pill--muted'">
              <span class="status-dot" :class="isLocalBlocked(m.protocol) || m.validated === false ? 'dot--warning' : m.enabled ? 'dot--success' : 'dot--muted'"></span>
              <span>{{ isLocalBlocked(m.protocol) ? t('resources.models.codex.developerModeOffBadge') : m.validated === false ? t('resources.models.state.needsRetest') : m.enabled ? (m.protocol === 'codex_local' ? t('resources.models.codex.verified') : t('common.state.enabled')) : t('common.state.disabled') }}</span>
            </span>
          </div>

          <p v-if="m.description" class="field-note">{{ m.description }}</p>
          <div class="m-details-table">
            <div class="m-row">
              <span class="m-lbl">Model ID</span>
              <code class="m-code" :title="m.model_id">{{ m.model_id }}</code>
            </div>
            <div v-if="m.codex_reasoning" class="m-row">
              <span class="m-lbl">{{ t('workforce.view.thinkingLevelLabel') }}</span>
              <span class="m-txt">{{ t('resources.models.codex.effortSummary', { options: m.codex_reasoning.options.join(' / '), name: effectiveCodexDefault(m.codex_reasoning) }) }}</span>
            </div>
            <template v-if="m.protocol !== 'codex_local'">
            <div class="m-row">
              <span class="m-lbl">{{ t('resources.models.field.endpoint') }}</span>
              <code class="m-code" :title="m.base_url">{{ m.base_url }}</code>
            </div>
            <div class="m-row">
              <span class="m-lbl">{{ t('resources.models.field.credentialStatus') }}</span>
              <span class="m-txt m-code">{{ m.has_key ? t('common.state.configured') : t('common.state.unconfigured') }}</span>
            </div>
            <div class="m-row">
              <span class="m-lbl">{{ t('resources.models.field.vision') }}</span>
              <span class="m-txt strong-txt tabular-num">{{ status(m.vision_status) }}</span>
            </div>
            </template>
          </div>

          <div class="m-card-footer">
            <span class="latency-pill ok tabular-num">
              {{ t('resources.models.lastTested', { time: formatDateTime(m.tested_at, undefined, '—') }) }}
            </span>
            <div v-if="canManage" class="m-btn-group">
              <NButton size="tiny" secondary :disabled="actionBusy" @click="open(m)">{{ t('resources.models.action.edit') }}</NButton>
              <NButton size="tiny" :disabled="actionBusy || (!m.enabled && (m.validated === false || isLocalBlocked(m.protocol)))" @click="action('status', m)">
                {{ m.enabled ? t('common.action.disable') : t('common.action.enable') }}
              </NButton>
              <NButton
                v-if="m.protocol !== 'codex_local' && !m.is_default && m.enabled && m.validated !== false"
                size="tiny"
                type="primary"
                quaternary
                :disabled="actionBusy"
                @click="action('setDefault', m)"
              >
                {{ t('resources.models.action.setDefault') }}
              </NButton>
              <NPopconfirm v-if="m.protocol !== 'codex_local' && m.has_key"
                :positive-text="t('resources.models.action.confirmRevoke')"
                :negative-text="t('common.action.cancel')"
                @positive-click="action('revokeKey', m)"
              >
                <template #trigger>
                  <NButton size="tiny" type="error" quaternary :disabled="actionBusy">
                    {{ t('resources.models.action.revokeKey') }}
                  </NButton>
                </template>
                {{ t('resources.models.confirmRevokeBody', { name: m.name }) }}
              </NPopconfirm>
            </div>
          </div>
        </div>
      </div>
      <div v-if="total > 20" class="resource-pagination">
        <NPagination v-model:page="page" :page-size="20" :item-count="total" />
      </div>
    </template>

    <NDrawer class="library-drawer" v-model:show="show" :width="'min(580px, 95vw)'" :mask-closable="!saving" :close-on-esc="!saving">
      <NDrawerContent :title="existing ? t('resources.models.drawer.editTitle') : t('resources.models.drawer.addTitle')" :closable="!saving">
        <NTabs v-if="showModelTabs" type="segment" role="tablist" :value="createTab" @update:value="changeCreateTab">
          <NTab name="api" role="tab" tabindex="0" :aria-selected="createTab === 'api'" :disabled="saving"
            @keydown.enter.prevent="changeCreateTab('api')" @keydown.space.prevent="changeCreateTab('api')">{{ t('resources.models.codex.apiTab') }}</NTab>
          <NTab name="local" role="tab" tabindex="0" :aria-selected="createTab === 'local'" :disabled="saving"
            @keydown.enter.prevent="changeCreateTab('local')" @keydown.space.prevent="changeCreateTab('local')">{{ t('resources.models.codex.localTab') }}</NTab>
        </NTabs>
        <NForm label-placement="top" :disabled="saving">
          <NFormItem :label="t('resources.models.form.name')" label-for="workspace-model-name"><NInput :input-props="{ id: 'workspace-model-name' }" v-model:value="form.name" :maxlength="100" :placeholder="newLocalCodex && selectedCodex ? selectedCodex : t('resources.models.form.namePlaceholder')" /></NFormItem>
          <NFormItem :label="t('resources.common.description')"><NInput v-model:value="form.description" :maxlength="2000" :placeholder="t('resources.models.form.descPlaceholder')" /></NFormItem>
          <NFormItem v-if="localCodex" :label="t('workforce.employees.engineLabel')"><span>{{ t('workforce.employees.codexFixed') }}</span></NFormItem>
          <NFormItem v-if="!newLocalCodex" :label="t('resources.models.form.protocol')"><NSelect :aria-label="t('resources.models.form.protocol')" v-model:value="form.protocol" :options="allowedProtocols" :virtual-scroll="false" :disabled="existing?.protocol === 'codex_local'" /></NFormItem>
          <NFormItem v-if="newLocalCodex" :label="t('resources.models.codex.selectModel')">
            <NSelect data-testid="local-codex-model-select" v-model:value="selectedCodex" :aria-label="t('resources.models.codex.selectModel')"
              :options="discoveredModels.map(model => ({ value: model.id, label: model.id }))" :virtual-scroll="false" />
          </NFormItem>
          <NFormItem v-else label="Model ID" label-for="workspace-model-id"><NInput :input-props="{ id: 'workspace-model-id' }" v-model:value="form.model_id" :disabled="existing?.protocol==='codex_local'" :maxlength="256" :placeholder="localCodex ? t('resources.models.codex.idPlaceholder') : t('resources.models.form.modelIdPlaceholder')" /></NFormItem>
          <NFormItem v-if="!localCodex" label="API Base URL"><NInput v-model:value="form.base_url" :maxlength="2048" placeholder="https://api.example.com/v1" /></NFormItem>
          <NFormItem v-if="!localCodex" :label="t('resources.models.form.apiKey')">
            <NInput v-model:value="key" type="password" show-password-on="click" autocomplete="new-password" :maxlength="8192"
              :placeholder="existing?.has_key && !needsExplicitKey ? t('resources.models.form.apiKeyKeepPlaceholder') : t('resources.models.form.apiKeyPlaceholder')" />
          </NFormItem>
          <NAlert v-if="localBlocked" type="warning">{{ t('resources.models.codex.developerModeOff') }}</NAlert>
          <NAlert v-else-if="localCodex" type="info">{{ t('resources.models.codex.localNote') }}</NAlert>
          <NAlert v-if="needsExplicitKey" type="warning">{{ t('resources.models.form.baseUrlChangedWarning') }}</NAlert>
          <NFormItem v-if="newLocalCodex && selectedReasoning" :label="t('resources.models.codex.defaultEffort')">
            <NSelect data-testid="codex-model-default-effort" :aria-label="t('resources.models.codex.defaultEffort')" v-model:value="defaultEffort" :virtual-scroll="false"
              :options="[{ label: t('resources.models.codex.followDefault', { name: selectedReasoning.default }), value: '' }, ...selectedReasoning.options.map(value => ({label:value,value}))]" />
          </NFormItem>
          <NAlert v-if="newLocalCodex && testError" type="error">{{ testError }}</NAlert>
          <div v-if="!newLocalCodex" class="test-receipt-block">
            <div class="trb-header">
              <strong>{{ t('resources.models.test.title') }}</strong>
              <NButton type="primary" secondary size="small" :loading="testing" :disabled="saving || testing || localBlocked" @click="runTest">{{ t('resources.models.test.run') }}</NButton>
            </div>
            <p v-if="testing" class="resource-hint-sm">{{ localCodex ? t('resources.models.codex.testing') : t('resources.models.test.running') }}</p>
            <NAlert v-if="testError" type="error">{{ testError }}</NAlert>
            <template v-if="result">
              <article v-for="item in cases(result)" :key="item.id" class="case-result">
                <div class="case-result-head">
                  <strong>{{ item.name }} · {{ status(item.result.status) }}</strong>
                  <span class="tabular-num">{{ item.result.duration_ms }} ms</span>
                </div>
                <pre v-if="item.result.output">{{ item.result.output }}</pre>
                <p v-else>{{ t('resources.models.test.noOutput') }}</p>
                <p v-if="item.result.issue" style="color: var(--id-status-warning);">{{ item.result.issue }}</p>
              </article>
              <NFormItem v-if="localCodex && result.codex_reasoning && result.text.status === 'passed'" :label="t('resources.models.codex.defaultEffort')">
                <NSelect data-testid="codex-model-default-effort" :aria-label="t('resources.models.codex.defaultEffort')" v-model:value="defaultEffort" :virtual-scroll="false" :disabled="saving || expiry <= now"
                  :options="[{ label: t('resources.models.codex.followDefault', { name: result.codex_reasoning.default }), value: '' }, ...result.codex_reasoning.options.map(value => ({label:value,value}))]"/>
                <template #feedback>{{ t('resources.models.codex.defaultHint') }}</template>
              </NFormItem>
              <NAlert v-if="result.text.status !== 'passed'" type="error">{{ localCodex ? t('resources.models.codex.testFailed') : t('resources.models.test.textFailed') }}</NAlert>
              <NAlert v-else-if="expiry <= now" type="warning">{{ t('resources.models.test.expired') }}</NAlert>
              <NAlert v-else type="success">{{ localCodex ? t('resources.models.codex.testPassed') : t('resources.models.test.textPassed') }}</NAlert>
            </template>
            <p v-else-if="!testing" class="resource-hint-sm">{{ localCodex ? t('resources.models.codex.testHint') : t('resources.models.test.hint') }}</p>
          </div>
        </NForm>
        <template #footer>
          <div class="m-btn-group">
            <NButton :disabled="saving" @click="show = false">{{ t('common.action.cancel') }}</NButton>
            <NButton type="primary" :disabled="!canSave" :loading="saving" @click="save">{{ t('resources.models.action.save') }}</NButton>
          </div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </section>
</template>

<style src="../styles/platform-resources.css"></style>
