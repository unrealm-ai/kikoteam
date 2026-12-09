<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NDrawer, NDrawerContent, NInput, NModal, NSelect } from 'naive-ui';
import { employeeDebugApi, type EmployeeDebugTask } from '../../api/employee-debug';
import { allPages, packagesApi, type CapabilityPackage } from '../../api/capabilities';
import { formatDateTime, listSeparator, t } from '../../i18n';
import TaskDetailPanel from '../TaskDetailPanel.vue';
import PlatformTraceReplay from '../../views/PlatformTraceReplay.vue';

const props = defineProps<{ workspace: string; employee: string; enabled: boolean }>();
const items = ref<EmployeeDebugTask[]>([]);
const next = ref('');
const packages = ref<CapabilityPackage[]>([]);
const packageOptions = computed(() => packages.value.filter(p => p.enabled).map(p => ({ value:p.id, label:p.name })));
const packageNames = computed(() => new Map(packages.value.map(p => [p.id,p.name])));
const form = ref(false);
const prompt = ref('');
const selection = ref<string[]>([]);
const loading = ref(false);
const packagesLoading = ref(false);
const packageError = ref('');
const saving = ref(false);
const error = ref('');
const submitError = ref('');
const panel = ref<{ mode: 'detail' | 'trace'; id: string }>();
const fullscreen = ref(false);
let alive = true;
let request: AbortController | undefined;
let packageRequest: AbortController | undefined;
const statusLabels = computed<Record<string, string>>(() => ({
  started: t('common.state.running'),
  running: t('common.state.running'),
  queued: t('workforce.debug.statusQueued'),
  pending: t('workforce.debug.statusPending'),
  stopping: t('workforce.debug.statusStopping'),
  completed: t('common.state.completed'),
  processed: t('common.state.completed'),
  failed: t('common.state.failed'),
  rejected: t('workforce.debug.statusRejected'),
  canceled: t('common.state.cancelled'),
  interrupted: t('workforce.debug.statusInterrupted'),
  awaiting_confirmation: t('workforce.debug.statusAwaitingConfirmation'),
}));

async function list(more = false) {
  const cursor = more ? next.value : '';
  request?.abort();
  const controller = new AbortController();
  request = controller;
  loading.value = true;
  error.value = '';
  try {
    const page = await employeeDebugApi.list(props.workspace, props.employee, cursor, controller.signal);
    if (request !== controller) return;
    items.value = more ? [...items.value, ...page.items] : page.items;
    next.value = page.next_cursor || '';
  } catch (e) {
    if (request !== controller) return;
    items.value = [];
    next.value = '';
    panel.value = undefined;
    error.value = e instanceof Error ? e.message : t('workforce.debug.loadTasksFailed');
  } finally {
    if (request === controller) loading.value = false;
  }
}
async function loadPackages() {
  packageRequest?.abort();
  const controller = new AbortController();
  packageRequest = controller;
  packagesLoading.value = true;
  packageError.value = '';
  const { workspace, employee } = props;
  try {
    const result = await allPages(page => packagesApi.list(workspace, employee, page, controller.signal));
    if (controller === packageRequest) packages.value = result;
  } catch (e) {
    if (controller === packageRequest) {
      packages.value = [];
      packageError.value = e instanceof Error ? e.message : t('workforce.debug.loadPackagesFailed');
    }
  } finally {
    if (controller === packageRequest) packagesLoading.value = false;
  }
}
function openForm() {
  form.value = true;
  submitError.value = '';
  void loadPackages();
}
async function create() {
  if (saving.value || packagesLoading.value || packageError.value || !prompt.value.trim() || !props.enabled) return;
  saving.value = true;
  submitError.value = '';
  try {
    await employeeDebugApi.create(props.workspace, props.employee, prompt.value, selection.value);
    if (!alive) return;
    form.value = false;
    prompt.value = '';
    selection.value = [];
    await list();
  } catch (e) {
    if (alive) submitError.value = e instanceof Error ? e.message : t('workforce.debug.createFailed');
  } finally {
    saving.value = false;
  }
}
function closePanel() { panel.value = undefined; fullscreen.value = false; }
watch(() => [props.workspace, props.employee], () => { void list(); void loadPackages(); }, { immediate: true });
onBeforeUnmount(() => { alive = false; request?.abort(); packageRequest?.abort(); request = undefined; packageRequest = undefined; });
</script>

<template>
  <section class="employee-debug">
    <header>
      <div>
        <h3>{{ t('workforce.debug.title') }}</h3>
        <p>{{ t('workforce.debug.subtitle') }}</p>
      </div>
      <div class="actions">
        <NButton size="small" :loading="loading" @click="list()">{{ t('common.action.refresh') }}</NButton>
        <NButton size="small" type="primary" :disabled="!enabled" @click="openForm">{{ t('workforce.debug.createAction') }}</NButton>
      </div>
    </header>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <p v-else-if="loading" role="status">{{ t('workforce.debug.loading') }}</p>
    <p v-else-if="!items.length">{{ t('workforce.debug.empty') }}</p>
    <article v-for="item in items" :key="item.task_id">
      <div>
        <strong>{{ statusLabels[item.status] || item.status }}</strong>
        <p>{{ item.submitter_name || item.submitted_by }} · {{ formatDateTime(item.created_at) }}</p>
        <p>{{ item.package_ids.length ? item.package_ids.map(id => packageNames.get(id) || id).join(listSeparator()) : t('workforce.debug.noPackagesSelected') }}</p>
      </div>
      <div class="actions">
        <NButton size="tiny" @click="panel = { mode: 'detail', id: item.task_id }">{{ t('workforce.debug.taskDetail') }}</NButton>
        <NButton size="tiny" @click="panel = { mode: 'trace', id: item.task_id }">{{ t('workforce.debug.trace') }}</NButton>
      </div>
    </article>
    <NButton v-if="next" :loading="loading" @click="list(true)">{{ t('workforce.debug.loadMore') }}</NButton>

    <NModal v-model:show="form" :mask-closable="!saving" :close-on-esc="!saving">
      <NCard class="debug-modal" :title="t('workforce.debug.createAction')" role="dialog" aria-modal="true">
        <form class="debug-form" @submit.prevent="create">
          <label>{{ t('workforce.debug.promptLabel') }}<NInput v-model:value="prompt" type="textarea" :aria-label="t('workforce.debug.promptLabel')" :maxlength="32000" :rows="5" :disabled="saving" /></label>
          <label>{{ t('workforce.debug.packagesOptionalLabel') }}
            <NSelect v-model:value="selection" multiple :options="packageOptions" :loading="packagesLoading" :disabled="saving" :aria-label="t('workforce.debug.packagesAria')" :placeholder="t('workforce.debug.packagesPlaceholder')" />
          </label>
          <NAlert type="warning">{{ t('workforce.debug.liveRunWarning') }}</NAlert>
          <NAlert v-if="packageError" type="error">{{ packageError }} <NButton size="tiny" @click="loadPackages">{{ t('common.action.retry') }}</NButton></NAlert>
          <NAlert v-if="submitError" type="error">{{ submitError }}</NAlert>
          <div class="actions">
            <NButton :disabled="saving" @click="form = false">{{ t('common.action.cancel') }}</NButton>
            <NButton attr-type="submit" type="primary" :loading="saving" :disabled="!enabled || !prompt.trim() || packagesLoading || !!packageError">{{ t('workforce.debug.submitTest') }}</NButton>
          </div>
        </form>
      </NCard>
    </NModal>

    <NDrawer :show="!!panel" :width="fullscreen ? '100vw' : 'min(920px, 95vw)'" @update:show="v => { if (!v) closePanel(); }">
      <NDrawerContent :title="panel?.mode === 'trace' ? t('workforce.debug.drawerTraceTitle') : t('workforce.debug.drawerDetailTitle')" closable>
        <TaskDetailPanel v-if="panel?.mode === 'detail'" :key="panel.id" v-model:fullscreen="fullscreen" :workspace-id="workspace" :task-id="panel.id" task-center task-record-actions presentation="drawer" @close="closePanel" @task-changed="list()" />
        <PlatformTraceReplay v-if="panel?.mode === 'trace'" :workspace="workspace" :target="'task:' + panel.id" locked />
      </NDrawerContent>
    </NDrawer>
  </section>
</template>

<style scoped>
.employee-debug, .debug-form {display:grid;gap:12px}
.employee-debug header, .employee-debug article {display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap}
.employee-debug article {border:1px solid var(--id-border-subtle);border-radius:var(--id-radius-md);padding:12px}
.employee-debug h3,.employee-debug p {margin:0}
.actions {display:flex;gap:8px;flex-wrap:wrap}
.debug-modal {width:min(560px, calc(100vw - 32px))}
.debug-form label {display:grid;gap:6px}
</style>
