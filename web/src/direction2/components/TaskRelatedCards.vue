<script setup lang="ts">
import { onUnmounted, ref } from 'vue';
import { NButton } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { taskApi, type TaskRecord } from '../api/tasks';
import { triggerCardSpace } from '../utils/session-presentation';
import { t } from '../i18n';

const props = defineProps<{ workspace: string; spaceId: string; taskId: string }>();
const items = ref<TaskRecord[]>([]);
const next = ref<string | null>(null);
const loading = ref(false);
const loaded = ref(false);
const error = ref('');
const seenCursors = new Set<string>();
const controller = new AbortController();

async function load(cursor = '') {
  if (loading.value || controller.signal.aborted) return;
  loading.value = true;
  error.value = '';
  try {
    const page = await taskApi.list(props.workspace, { cards_only: 'true', task_space_id: props.spaceId }, cursor, controller.signal);
    if (controller.signal.aborted) return;
    if (page.next_cursor && (page.next_cursor === cursor || seenCursors.has(page.next_cursor))) {
      throw new Error(t('tasks.relatedCards.error.duplicateCursor'));
    }
    if (cursor) seenCursors.add(cursor);
    const existing = new Set(items.value.map(item => item.task_id));
    for (const item of page.items) {
      if (item.task_id === props.taskId || existing.has(item.task_id) || triggerCardSpace(item) !== props.spaceId) continue;
      existing.add(item.task_id);
      items.value.push(item);
    }
    next.value = page.next_cursor;
    loaded.value = true;
  } catch (e) {
    if (controller.signal.aborted) return;
    if (e instanceof D2ApiError && [401, 403, 404].includes(e.status)) {
      items.value = [];
      next.value = null;
      error.value = t('tasks.relatedCards.error.forbidden');
    } else {
      error.value = e instanceof Error ? e.message : t('tasks.relatedCards.error.unavailable');
    }
  } finally {
    if (!controller.signal.aborted) loading.value = false;
  }
}

function onToggle(event: Event) {
  if ((event.currentTarget as HTMLDetailsElement).open && !loaded.value && !error.value) void load();
}

function taskLink(task: string) {
  return '#/?' + new URLSearchParams({ ws: props.workspace, view: 'tasks', task });
}

onUnmounted(() => controller.abort());
</script>

<template>
  <details class="related-cards" @toggle="onToggle">
    <summary>{{ t('tasks.relatedCards.summary') }}</summary>
    <p v-if="loading" role="status">{{ t('tasks.relatedCards.loading') }}</p>
    <div v-if="error" role="alert">
      {{ error }} <NButton size="tiny" :disabled="loading" @click="load(next || '')">{{ t('common.action.retry') }}</NButton>
    </div>
    <ul v-if="items.length">
      <li v-for="item in items" :key="item.task_id">
        <a :href="taskLink(item.task_id)">{{ item.title || t('tasks.relatedCards.untitled') }}</a>
      </li>
    </ul>
    <p v-else-if="loaded && !next && !error && !loading">{{ t('tasks.relatedCards.empty') }}</p>
    <NButton v-if="next && !error" size="tiny" :disabled="loading" @click="load(next)">{{ t('tasks.shared.loadMore') }}</NButton>
  </details>
</template>

<style scoped>
.related-cards {
  padding: 8px 16px;
  border-bottom: 1px solid var(--id-border-subtle);
  color: var(--id-text-secondary);
}
summary {
  cursor: pointer;
  font-size: 13px;
}
ul {
  margin: 6px 0;
  padding-inline-start: 24px;
}
li,
p {
  margin-block: 5px;
}
</style>
