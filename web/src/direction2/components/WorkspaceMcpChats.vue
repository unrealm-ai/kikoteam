<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue';
import { managerApi, type Conversation } from '../api/manager';
import { useI18n, type MessageKey } from '../i18n';
const { formatDateTime, t } = useI18n();
const props = defineProps<{workspace: string; selected?: string | undefined}>();
const emit = defineEmits<{select: [conversation: Conversation]}>();
const chats = ref<Conversation[]>([]), cursor = ref(''), busy = ref(false);
const errorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const error = computed(() => !errorState.value ? '' : 'key' in errorState.value ? t(errorState.value.key) : errorState.value.raw);
const lifetime = new AbortController();
onUnmounted(() => lifetime.abort());
async function load(more: boolean) {
  if (busy.value) return;
  busy.value = true; errorState.value = null;
  try {
    const page = await managerApi.conversations(props.workspace, more ? cursor.value : '', lifetime.signal, 'workspace_mcp');
    if (lifetime.signal.aborted) return;
    chats.value = more ? [...chats.value, ...page.items] : page.items;
    cursor.value = page.next_cursor || '';
  } catch (e) { if (!lifetime.signal.aborted) errorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.mcp.chats.loadFailed' }; }
  finally { busy.value = false; }
}
</script>
<template>
  <details @toggle="($event.target as HTMLDetailsElement).open && load(false)">
    <summary>{{ t('chat.mcp.chats.summary') }}</summary>
    <p v-if="busy" role="status">{{ t('chat.mcp.chats.loading') }}</p>
    <p v-if="error" role="alert">{{ error }} <button @click="load(!!chats.length)">{{ t('common.action.retry') }}</button></p>
    <p v-if="!busy && !error && !chats.length">{{ t('chat.mcp.chats.empty') }}</p>
    <button v-for="chat in chats" :key="chat.id" class="thread" :aria-current="chat.id === selected ? 'page' : undefined" @click="emit('select',chat)">
      <strong>{{chat.title || t('chat.mcp.chats.defaultTitle')}}</strong><small v-if="chat.created_at">{{formatDateTime(chat.created_at)}}</small>
    </button>
    <button v-if="cursor" :disabled="busy" @click="load(true)">{{ t('chat.mcp.chats.loadMore') }}</button>
  </details>
</template>
<style scoped>
details {
  padding: 6px 8px;
  margin-bottom: 4px;
  border-radius: 12px;
  color: var(--gb-text-primary, var(--id-text-primary));
  font-size: 12.5px;
}
details[open] {
  background: rgba(28, 28, 28, 0.03);
}
summary {
  cursor: pointer;
  font-weight: 500;
  color: var(--gb-text-secondary, rgba(28, 28, 28, 0.68));
  padding: 4px 4px;
  border-radius: 8px;
}
summary:hover {
  color: var(--gb-text-primary, #1C1C1C);
}
.thread {
  display: grid;
  text-align: left;
  gap: 2px;
  border: 0;
  border-radius: 10px;
  background: transparent;
  padding: 7px 9px;
  margin-top: 2px;
  width: 100%;
  cursor: pointer;
  color: inherit;
  transition: background-color 140ms ease, box-shadow 140ms ease;
}
.thread:hover {
  background: var(--gb-bg-hover, rgba(28, 28, 28, 0.055));
}
.thread[aria-current] {
  background: var(--gb-bg-elevated, #FFFFFF);
  box-shadow: var(--gb-shadow-active-item, 0 0 0 0.5px rgba(28, 28, 28, 0.08), 0 1px 3px rgba(28, 28, 28, 0.06));
}
small, p {
  color: var(--gb-text-tertiary, rgba(28, 28, 28, 0.54));
  font-size: 11.5px;
}
</style>
