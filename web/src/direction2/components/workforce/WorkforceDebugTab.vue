<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NDrawer, NDrawerContent, NInput, NModal, NSelect } from 'naive-ui';
import { employeeDebugApi, type EmployeeDebugTask } from '../../api/employee-debug';
import { allPages, packagesApi, type CapabilityPackage } from '../../api/capabilities';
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
const statusLabels: Record<string, string> = {
  started: '运行中', running: '运行中', queued: '排队中', pending: '待运行', stopping: '停止中',
  completed: '已完成', processed: '已完成', failed: '失败', rejected: '未受理', canceled: '已取消',
  interrupted: '已中断', awaiting_confirmation: '待人工确认',
};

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
    error.value = e instanceof Error ? e.message : '暂时无法读取测试任务';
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
      packageError.value = e instanceof Error ? e.message : '暂时无法读取能力包';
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
    if (alive) submitError.value = e instanceof Error ? e.message : '测试任务未创建或结果未知，请先刷新列表核对。';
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
        <h3>测试任务</h3>
        <p>直接运行执行 Agent，不经过主对话。每次测试使用独立沙箱。</p>
      </div>
      <div class="actions">
        <NButton size="small" :loading="loading" @click="list()">刷新</NButton>
        <NButton size="small" type="primary" :disabled="!enabled" @click="openForm">新建测试任务</NButton>
      </div>
    </header>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <p v-else-if="loading" role="status">正在读取测试任务…</p>
    <p v-else-if="!items.length">暂无测试任务。</p>
    <article v-for="item in items" :key="item.task_id">
      <div>
        <strong>{{ statusLabels[item.status] || item.status }}</strong>
        <p>{{ item.submitter_name || item.submitted_by }} · {{ new Date(item.created_at).toLocaleString() }}</p>
        <p>{{ item.package_ids.length ? item.package_ids.map(id => packageNames.get(id) || id).join('、') : '未选择能力包' }}</p>
      </div>
      <div class="actions">
        <NButton size="tiny" @click="panel = { mode: 'detail', id: item.task_id }">任务详情</NButton>
        <NButton size="tiny" @click="panel = { mode: 'trace', id: item.task_id }">Trace</NButton>
      </div>
    </article>
    <NButton v-if="next" :loading="loading" @click="list(true)">加载更多</NButton>

    <NModal v-model:show="form" :mask-closable="!saving" :close-on-esc="!saving">
      <NCard class="debug-modal" title="新建测试任务" role="dialog" aria-modal="true">
        <form class="debug-form" @submit.prevent="create">
          <label>测试提示词<NInput v-model:value="prompt" type="textarea" aria-label="测试提示词" :maxlength="32000" :rows="5" :disabled="saving" /></label>
          <label>能力包（可不选）
            <NSelect v-model:value="selection" multiple :options="packageOptions" :loading="packagesLoading" :disabled="saving" aria-label="能力包" placeholder="仅加载选中的能力包" />
          </label>
          <NAlert type="warning">这是实跑，按原规则计费和审批。连接生产账号的能力包可能真的发送消息或修改业务数据。</NAlert>
          <NAlert v-if="packageError" type="error">{{ packageError }} <NButton size="tiny" @click="loadPackages">重试</NButton></NAlert>
          <NAlert v-if="submitError" type="error">{{ submitError }}</NAlert>
          <div class="actions">
            <NButton :disabled="saving" @click="form = false">取消</NButton>
            <NButton attr-type="submit" type="primary" :loading="saving" :disabled="!enabled || !prompt.trim() || packagesLoading || !!packageError">提交测试</NButton>
          </div>
        </form>
      </NCard>
    </NModal>

    <NDrawer :show="!!panel" :width="fullscreen ? '100vw' : 'min(920px, 95vw)'" @update:show="v => { if (!v) closePanel(); }">
      <NDrawerContent :title="panel?.mode === 'trace' ? '测试 Trace' : '测试任务详情'" closable>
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
