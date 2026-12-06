<script setup lang="ts">
import { onUnmounted, ref } from 'vue';
import { managerApi, type Conversation } from '../api/manager';
const props = defineProps<{workspace: string; selected?: string | undefined}>();
const emit = defineEmits<{select: [conversation: Conversation]}>();
const chats = ref<Conversation[]>([]), cursor = ref(''), busy = ref(false), error = ref('');
const lifetime = new AbortController();
onUnmounted(() => lifetime.abort());
async function load(more: boolean) {
  if (busy.value) return;
  busy.value = true; error.value = '';
  try {
    const page = await managerApi.conversations(props.workspace, more ? cursor.value : '', lifetime.signal, 'workspace_mcp');
    if (lifetime.signal.aborted) return;
    chats.value = more ? [...chats.value, ...page.items] : page.items;
    cursor.value = page.next_cursor || '';
  } catch (e) { if (!lifetime.signal.aborted) error.value = e instanceof Error ? e.message : '加载失败'; }
  finally { busy.value = false; }
}
</script>
<template>
  <details @toggle="($event.target as HTMLDetailsElement).open && load(false)">
    <summary>工作区 MCP 对话</summary>
    <p v-if="busy" role="status">正在加载…</p>
    <p v-if="error" role="alert">{{ error }} <button @click="load(!!chats.length)">重试</button></p>
    <p v-if="!busy && !error && !chats.length">暂无工作区 MCP 对话</p>
    <button v-for="chat in chats" :key="chat.id" class="thread" :aria-current="chat.id === selected ? 'page' : undefined" @click="emit('select',chat)">
      <strong>{{chat.title || 'MCP 对话'}}</strong><small v-if="chat.created_at">{{new Date(chat.created_at).toLocaleString()}}</small>
    </button>
    <button v-if="cursor" :disabled="busy" @click="load(true)">加载更多</button>
  </details>
</template>
<style scoped>
details{padding:8px 10px;color:var(--id-text-primary);font-size:13px}summary{cursor:pointer;font-weight:600}
.thread{display:grid;text-align:left;gap:3px;border:0;border-radius:6px;background:transparent;padding:8px;width:100%;cursor:pointer;color:inherit}
.thread:hover,.thread[aria-current]{background:var(--id-bg-canvas,#f3f4f6)}small,p{color:#69717b}
</style>
