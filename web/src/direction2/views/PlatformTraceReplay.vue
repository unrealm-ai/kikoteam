<script setup lang="ts">
import { NAlert, NButton, NInput, NSelect } from 'naive-ui';
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { loadTrace, type TraceKind, type TraceReplay } from '../api/trace-replay';
import { formatDateTime, t } from '../i18n';

const props = defineProps<{ workspace: string; locked?: boolean; target?: string | undefined }>();
const types = computed(() => [
  { label: t('tasks.trace.kind.conversation'), value: 'conversation' },
  { label: t('tasks.trace.kind.trigger'), value: 'trigger' },
  { label: t('tasks.trace.kind.task'), value: 'task' },
]);
const roleNames = computed<Record<string, string>>(() => ({
  user: t('tasks.trace.role.user'),
  assistant: t('tasks.trace.role.assistant'),
  toolResult: t('tasks.trace.role.toolResult'),
  system: t('tasks.trace.role.system'),
  summary: t('tasks.trace.role.summary'),
}));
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
      error.value = e instanceof Error ? e.message : t('tasks.trace.error.loadFailed');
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
      <NSelect v-model:value="kind" :aria-label="t('tasks.trace.aria.kind')" :options="types" class="trace-kind" />
      <NInput v-model:value="id" :aria-label="t('tasks.trace.aria.queryId')" :placeholder="t('tasks.trace.placeholder.pasteId')" maxlength="36" clearable />
      <NButton attr-type="submit" type="primary" :loading="loading" :disabled="!id.trim()">{{ t('tasks.trace.action.query') }}</NButton>
    </form>
    <p class="trace-hint">{{ t('tasks.trace.hint') }}</p>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <p v-if="loading" role="status">{{ t('tasks.trace.loading') }}</p>
    <template v-if="result">
      <div v-if="result.sessions.length > 1" class="trace-sessions">
        <NButton v-for="s in result.sessions" :key="s.id" size="small"
          :type="result.session?.id === s.id ? 'primary' : 'default'" :disabled="loading" @click="query(s.id)">
          {{ s.mode === 'chat' ? t('tasks.shared.mainChat') : s.title || t('tasks.trace.session.taskWithId', { id: s.task_id?.slice(0, 8) ?? '' }) }}
        </NButton>
      </div>
      <p v-if="result.more_sessions">{{ t('tasks.trace.moreSessions') }}</p>
      <p v-if="result.session && !loading">{{ result.session.mode === 'chat' ? t('tasks.shared.mainChat') : t('tasks.trace.session.task') }} · {{ result.session.title || result.session.task_id || t('tasks.trace.session.fallbackTitle') }}</p>
      <p v-if="result.history.state === 'ambiguous'">{{ t('tasks.trace.state.ambiguous') }}</p>
      <p v-else-if="result.history.state === 'missing' || (!loading && !result.history.entries?.length && !result.history.next_offset)">{{ t('tasks.trace.state.missing') }}</p>
      <article v-for="entry in result.history.entries || []" :key="entry.id">
        <header><strong>{{ roleNames[entry.role] || entry.role }}</strong><small>{{ formatDateTime(entry.at) }}</small></header>
        <template v-for="(part, i) in entry.parts" :key="i">
          <details v-if="part.kind === 'tool' || entry.role === 'toolResult'">
            <summary>{{ part.tool || t('tasks.trace.tool.defaultName') }}{{ part.error ? t('tasks.trace.tool.failedSuffix') : '' }}</summary>
            <small v-if="part.call_id">{{ t('tasks.trace.tool.callId', { id: part.call_id }) }}</small>
            <pre>{{ part.arguments || part.text || t('tasks.trace.tool.empty') }}</pre>
          </details>
          <pre v-else>{{ part.text }}</pre>
        </template>
      </article>
      <NButton v-if="result.history.next_offset && result.session" :loading="loading" @click="query(result.session.id, result.history.next_offset)">{{ t('tasks.shared.loadMore') }}</NButton>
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
