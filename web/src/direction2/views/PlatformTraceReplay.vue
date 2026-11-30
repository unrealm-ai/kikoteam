<script setup lang="ts">
import { NAlert, NButton, NInput, NSelect } from 'naive-ui';
import { onBeforeUnmount, ref, watch } from 'vue';
import { loadTrace, type TraceKind, type TraceReplay } from '../api/trace-replay';

const props = defineProps<{ workspace: string; locked?: boolean; target?: string | undefined }>();
const types = [
  { label: '对话 ID', value: 'conversation' },
  { label: '触发执行 ID', value: 'trigger' },
  { label: '任务 ID', value: 'task' },
];
const roleNames: Record<string, string> = { user: '输入', assistant: '模型回复', toolResult: '工具结果', system: '系统记录', summary: '历史摘要' };
const kind = ref<TraceKind>('conversation');
const id = ref('');
const result = ref<TraceReplay>();
const loading = ref(false);
const error = ref('');
let request: AbortController | undefined;
let selectedQuery: { kind: TraceKind; id: string } | undefined;

async function query(session = '', offset = 0) {
  if (!session) {
    if (!id.value.trim()) return;
    selectedQuery = { kind: kind.value, id: id.value.trim() };
    result.value = undefined;
  }
  if (!selectedQuery) return;
  const snapshot = selectedQuery;
  request?.abort();
  const current = new AbortController();
  request = current;
  error.value = '';
  loading.value = true;
  if (!offset && session && result.value) {
    result.value = { ...result.value, history: { state: 'ready', entries: [] } };
  }
  try {
    const data = await loadTrace(props.workspace, snapshot.kind, snapshot.id, session, offset, current.signal);
    if (request !== current) return;
    const previous = result.value;
    result.value = previous && session ? {
      ...previous,
      ...(data.session ? { session: data.session } : {}),
      history: { ...data.history, entries: [...(offset ? previous.history.entries ?? [] : []), ...(data.history.entries ?? [])] },
    } : data;
  } catch (e) {
    if (request === current) {
      result.value = undefined;
      error.value = e instanceof Error ? e.message : '暂时无法读取 Trace';
    }
  } finally {
    if (request === current) loading.value = false;
  }
}

watch(() => props.target, target => {
  request?.abort();
  request = undefined;
  selectedQuery = undefined;
  result.value = undefined;
  loading.value = false;
  error.value = '';
  const [key, value] = (target || '').split(':', 2);
  if (value && (key === 'conversation' || key === 'trigger' || key === 'task')) {
    kind.value = key;
    id.value = value;
    void query();
  }
}, { immediate: true });
onBeforeUnmount(() => { request?.abort(); request = undefined; });
defineExpose({ refresh: () => selectedQuery && query(result.value?.session?.id) });
</script>

<template>
  <section class="trace-replay">
    <form v-if="!locked" class="trace-query" @submit.prevent="query()">
      <NSelect v-model:value="kind" aria-label="ID 类型" :options="types" class="trace-kind" />
      <NInput v-model:value="id" aria-label="查询 ID" placeholder="粘贴完整 ID" maxlength="36" clearable />
      <NButton attr-type="submit" type="primary" :loading="loading" :disabled="!id.trim()">查询</NButton>
    </form>
    <p class="trace-hint">只读回放 Pi 已保存的会话，不代表每次模型请求的完整内容。</p>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <p v-if="loading" role="status">正在读取回放…</p>
    <template v-if="result">
      <div v-if="result.sessions.length > 1" class="trace-sessions">
        <NButton v-for="s in result.sessions" :key="s.id" size="small"
          :type="result.session?.id === s.id ? 'primary' : 'default'" :disabled="loading" @click="query(s.id)">
          {{ s.mode === 'chat' ? '主对话' : s.title || '执行任务 · ' + s.task_id?.slice(0, 8) }}
        </NButton>
      </div>
      <p v-if="result.more_sessions">只列出最近 100 个会话，其他任务可用任务 ID 查询。</p>
      <p v-if="result.session && !loading">{{ result.session.mode === 'chat' ? '主对话' : '执行任务' }} · {{ result.session.title || result.session.task_id || '会话级回放' }}</p>
      <p v-if="result.history.state === 'ambiguous'">这次触发没有独立的会话回放，不能与其他运行安全分开。</p>
      <p v-else-if="result.history.state === 'missing' || (!loading && !result.history.entries?.length && !result.history.next_offset)">没有已落盘的可用回放。</p>
      <article v-for="entry in result.history.entries || []" :key="entry.id">
        <header><strong>{{ roleNames[entry.role] || entry.role }}</strong><small>{{ entry.at ? new Date(entry.at).toLocaleString() : '' }}</small></header>
        <template v-for="(part, i) in entry.parts" :key="i">
          <details v-if="part.kind === 'tool' || entry.role === 'toolResult'">
            <summary>{{ part.tool || '工具' }}{{ part.error ? ' · 失败' : '' }}</summary>
            <small v-if="part.call_id">调用 ID：{{ part.call_id }}</small>
            <pre>{{ part.arguments || part.text || '无可展示内容' }}</pre>
          </details>
          <pre v-else>{{ part.text }}</pre>
        </template>
      </article>
      <NButton v-if="result.history.next_offset && result.session" :loading="loading" @click="query(result.session.id, result.history.next_offset)">加载更多</NButton>
    </template>
  </section>
</template>

<style scoped>
.trace-replay { display: grid; gap: 12px; min-width: 0; }
.trace-query, .trace-sessions, article header { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.trace-query > :nth-child(2) { flex: 1 1 220px; }
.trace-kind { width: 140px; }
.trace-hint, article small { color: var(--id-text-secondary); }
article { border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 12px; }
article pre { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; }
summary { cursor: pointer; }
</style>
