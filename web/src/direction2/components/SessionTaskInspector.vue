<script setup lang="ts">
import { computed, nextTick, ref, toRef, watch } from 'vue';
import type { TaskRecord } from '../api/tasks';
import { useSessionEvents } from '../composables/useSessionEvents';
import { clockTime, eventText, toolName, toolStatus, toolTarget, sessionStatus } from '../utils/session-presentation';
import TaskCard from './TaskCard.vue';

const props = defineProps<{ workspace: string; task: TaskRecord; canRevise: boolean }>();
const emit = defineEmits<{ changed: []; revise: [file?: string]; details: [id?: string] }>();
const tab = ref<'overview' | 'live'>('overview');
const session = computed(() => props.task.inline ? '' : props.task.session_id);
const flow = useSessionEvents(toRef(props, 'workspace'), session);
const activity = computed(() => flow.rows.value.filter(row =>
  !!row.tool_use_id || row.type === 'agent.message' || row.type === 'turn.updated' || row.type === 'input.updated' || row.type === 'user.message' ||
  row.type === 'session.error' || !!row.action));
const latest = computed(() => activity.value.reduce<(typeof activity.value)[number] | undefined>((last, row) =>
  !last || BigInt(row.seq) > BigInt(last.seq) ? row : last, undefined));
const viewport = ref<HTMLElement>();
const following = ref(true);
const unread = ref(false);
async function bottom() {
  await nextTick();
  if (viewport.value) viewport.value.scrollTop = viewport.value.scrollHeight;
  following.value = true;
  unread.value = false;
}
function onScroll() {
  const el = viewport.value;
  if (el) following.value = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
  if (following.value) unread.value = false;
}
watch(() => latest.value?.seq, () => {
  if (tab.value !== 'live') return;
  if (following.value) void bottom();
  else unread.value = true;
});
function openLive() {
  tab.value = 'live';
  if (following.value) void bottom();
}
async function earlier() {
  const el = viewport.value;
  if (!el) return;
  const height = el.scrollHeight, top = el.scrollTop;
  following.value = false;
  await flow.older();
  await nextTick();
  el.scrollTop = top + el.scrollHeight - height;
}
</script>

<template>
  <section class="inspector" aria-label="当前任务">
    <nav aria-label="当前任务视图">
      <button :aria-pressed="tab==='overview'" @click="tab='overview'">任务概览</button>
      <button :aria-pressed="tab==='live'" :disabled="!session" @click="openLive">执行实况</button>
    </nav>
    <div v-show="tab==='overview'" class="overview">
      <TaskCard :task="task" :workspace="workspace" :can-revise="canRevise" @changed="emit('changed')" @revise="emit('revise',$event)" @details="emit('details',$event)" />
      <button v-if="session && latest" class="recent" @click="openLive">最近活动 · {{ latest.tool_use_id ? toolName(latest) : latest.action?.title || (latest.type==='agent.message' ? '子会话回复' : sessionStatus(latest.status)) }} ›</button>
    </div>
    <div v-show="tab==='live'" ref="viewport" class="timeline" aria-label="子会话执行实况" @scroll="onScroll">
      <p class="muted">{{ flow.connection.value }} · {{ task.title }}</p>
      <button v-if="flow.olderCursor.value" :disabled="flow.loadingOlder.value" @click="earlier">加载更早活动</button>
      <p v-if="flow.error.value" role="alert">{{ flow.error.value }} <button @click="flow.reload">重新连接</button></p>
      <p v-if="!activity.length && !flow.loading.value">等待执行活动</p>
      <article v-for="row in activity" :key="row.tool_use_id || row.message_id || row.seq">
        <time>{{ clockTime(row.occurred_at) }}</time>
        <div>
          <strong>{{ row.tool_use_id ? toolName(row) : row.action?.title || (row.type==='turn.updated' ? '执行轮次' : row.type==='input.updated' || row.type==='user.message' ? '收到输入' : '子会话') }}</strong>
          <small v-if="row.status"> · {{ row.tool_use_id ? toolStatus(row) : sessionStatus(row.status) }}</small>
          <code v-if="row.tool_use_id && toolTarget(row)" :title="toolTarget(row)">{{ toolTarget(row) }}</code>
          <p v-if="!row.tool_use_id">{{ row.error?.message || row.action?.message || row.message || eventText(row) }}</p>
        </div>
      </article>
    </div>
    <button v-if="tab==='live' && unread" class="recent" @click="bottom">查看新活动 ↓</button>
  </section>
</template>

<style scoped>
.inspector{display:flex;flex-direction:column;min-width:0;min-height:0;width:100%;background:var(--id-bg-surface)}
nav{display:flex;gap:18px;padding:0 18px;border-bottom:1px solid var(--id-border-subtle)}
button{background:transparent;border:0;color:var(--id-text-secondary);cursor:pointer;font:inherit;font-size:13px}
nav button{padding:12px 0;border-bottom:2px solid transparent}
button[aria-pressed=true]{color:var(--id-text-primary);border-color:var(--id-accent-primary);font-weight:600}
button:disabled,time,small,.muted{color:var(--id-text-muted)}
.overview,.timeline{overflow:auto;overscroll-behavior:contain;padding:16px;min-height:0}
.overview :deep(.task-card){border:0;padding:0}
.recent{margin:10px 0;text-align:left;color:var(--id-accent-primary)}
article{display:flex;gap:14px;padding:12px 0;border-bottom:1px solid var(--id-border-subtle);font-size:13px}
time{white-space:nowrap;font-variant-numeric:tabular-nums}
article p{white-space:pre-wrap;overflow-wrap:anywhere;margin:4px 0;line-height:1.5}
article div{min-width:0}article code{display:block;margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--id-text-secondary);font-size:11px}
</style>
