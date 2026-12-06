<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NPopconfirm } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { platformSettings, type MarketOnboardingSettings } from '../api/platform-settings';

const snapshot = ref<MarketOnboardingSettings>();
const busy = ref<'read' | 'write'>();
const error = ref('');
const notice = ref('');
const conflict = ref(false);
const controller = new AbortController();
const { signal } = controller;

const formattedResetAt = computed(() => {
  const raw = snapshot.value?.reset_at;
  if (!raw) return '';
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;
  return date.toLocaleString('zh-CN', { hour12: false });
});

function formatError(e: unknown, fallback: string): string {
  if (!(e instanceof D2ApiError)) return fallback;
  if (e.status === 401 || e.status === 403) {
    return '当前账号没有管理平台设置的权限，请重新登录或联系管理员。';
  }
  if (e.status === 409) {
    conflict.value = true;
    return '首页体验引导状态已被其他管理员更新。请先读取最新版本，再决定是否再次重置。';
  }
  return e.message || fallback;
}

async function load() {
  if (busy.value) return;
  busy.value = 'read';
  error.value = '';
  notice.value = '';
  try {
    const latest = await platformSettings.marketOnboarding(signal);
    if (signal.aborted) return;
    snapshot.value = latest;
    conflict.value = false;
  } catch (e) {
    if (!signal.aborted) error.value = formatError(e, '读取失败，请稍后重试。');
  } finally {
    if (!signal.aborted) busy.value = undefined;
  }
}

async function resetAll() {
  const current = snapshot.value;
  if (!current || busy.value || conflict.value) return;
  busy.value = 'write';
  error.value = '';
  notice.value = '';
  try {
    const updated = await platformSettings.resetMarketOnboarding({ expected_version: current.reset_version }, signal);
    if (signal.aborted) return;
    snapshot.value = updated;
    conflict.value = false;
    notice.value = `已全局重置首页体验引导（版本 v${updated.reset_version}）。已收起引导的用户下次进入 AI 员工市场时将重新默认展开。`;
  } catch (e) {
    if (!signal.aborted) {
      error.value = formatError(e, '未确认重置结果。请先读取最新版本，再决定是否重试。');
    }
  } finally {
    if (!signal.aborted) busy.value = undefined;
  }
}

onMounted(() => void load());
onUnmounted(() => controller.abort());
</script>

<template>
  <section class="platform-settings-editor onboarding-settings-editor" aria-label="首页体验引导设置">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>首页体验引导</h2>
        <p class="editor-desc">
          用户手动收起 AI 员工市场顶部的「体验 AI 员工」引导后，不会再主动展开。平台更新体验场景或需要重新触达全员时，可执行一次全局重置。
        </p>
      </div>
      <div v-if="snapshot" class="editor-meta-pills">
        <span class="mono-pill tabular-num">版本 v{{ snapshot.reset_version }}</span>
        <span class="status-pill" :class="snapshot.reset_version > 0 ? 'status-pill--info' : 'status-pill--muted'">
          <span class="status-dot" :class="snapshot.reset_version > 0 ? 'dot--info' : 'dot--muted'"></span>
          <span>{{ snapshot.reset_version > 0 ? '已执行过重置' : '初始状态' }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>

    <div v-if="!snapshot && busy === 'read'" class="editor-loading-state">
      <span>正在读取体验引导状态…</span>
    </div>
    <div v-else-if="!snapshot" class="editor-loading-state">
      <span>尚未加载体验引导状态</span>
      <NButton size="small" @click="load()">重新读取</NButton>
    </div>

    <div v-else class="editor-form-stack">
      <div class="setting-toggle-box">
        <p class="onboarding-reset-status">
          <template v-if="snapshot.reset_version > 0 && formattedResetAt">
            最近一次全局重置时间：<span class="tabular-num">{{ formattedResetAt }}</span>
          </template>
          <template v-else>
            尚未执行过全局重置。当前已收起引导的账号将保持收起状态，直到触发全局重置。
          </template>
        </p>
        <p class="setting-toggle-help">
          全局重置仅影响「体验 AI 员工」的默认展开状态，不会修改任何 AI 员工配置、对话历史或任务记录；重置后用户仍可随时再次手动收起。
        </p>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" :disabled="busy === 'write'" @click="load()">读取最新版本</NButton>
        <div class="editor-footer-primary">
          <NPopconfirm @positive-click="resetAll">
            <template #trigger>
              <NButton size="small" type="warning" secondary :disabled="Boolean(busy) || conflict" :loading="busy === 'write'">
                全局重置引导状态
              </NButton>
            </template>
            确定全局重置所有用户的首页体验引导吗？已收起「体验 AI 员工」的用户下次进入 AI 员工市场时将重新默认展开。
          </NPopconfirm>
        </div>
      </footer>
    </div>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
<style scoped>
.onboarding-settings-editor {
  max-width: 780px;
}
.onboarding-reset-status {
  margin: 0;
  font-size: 13px;
  font-weight: 500;
  color: var(--id-text-primary);
}
</style>
