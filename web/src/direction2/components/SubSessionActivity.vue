<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import type { SessionEvent } from '../api/manager';
import { useSubSessionActivity } from '../composables/useSubSessionActivity';
import { clockTime, eventText, sessionStatus, toolName, toolStatus, toolTarget } from '../utils/session-presentation';

const props = defineProps<{ workspace: string; session: string; compact?: boolean; visible?: boolean }>();
const emit = defineEmits<{ latest: [text: string] }>();
const flow = useSubSessionActivity(props.workspace, props.session);
const expanded = ref(false), following = ref(true), unread = ref(false);
const viewport = ref<HTMLElement>();
const full = computed(() => !props.compact || expanded.value);
function activity(event: SessionEvent) {
  switch (event.type) {
    case 'task.progress_updated': return { label: '步骤更新', text: event.summary || '' };
    case 'agent.tool_use':
    case 'agent.tool_result':
      if (event.name?.split('__').at(-1) === 'update_task_progress' && event.status !== 'failed') return;
      {
        const target = toolTarget(event);
        const command = event.name?.split('__').at(-1) === 'bash_start';
        const preview = command ? '' : target.startsWith('/') ? target.split('/').filter(Boolean).slice(-2).join('/') : target;
        return { label: toolName(event), text: [toolStatus(event), preview].filter(Boolean).join(' · '), target };
      }
    case 'agent.message': return { label: '子会话回复', text: eventText(event) };
    case 'user.message': return { label: '收到输入', text: eventText(event), input: true };
    case 'input.updated': return { label: '输入状态', text: sessionStatus(event.status) };
    case 'turn.updated': return { label: '执行轮次', text: event.error?.message || sessionStatus(event.status) };
    case 'session.requires_action': return { label: '等待处理', text: event.required_actions?.map(action => action.title).join('、') || '' };
    case 'session.error': return { label: '执行异常', text: event.error?.message || event.message || '' };
  }
}
const rows = computed(() => {
  const result = new Map<string, { key: string; seq: string; at: string; label: string; text: string; input?: boolean; target?: string }>();
  for (const event of flow.events.value) {
    const row = activity(event);
    if (!row) continue;
    // Message snapshots replace their own text. Tool start and finish remain separate facts.
    const key = event.message_id && ['agent.message', 'user.message'].includes(event.type) ? event.message_id : event.seq;
    result.set(key, { ...row, key, seq: event.seq, at: event.occurred_at });
  }
  return Array.from(result.values());
});
const latest = computed(() => rows.value.reduce((last, row) => BigInt(row.seq) > BigInt(last) ? row.seq : last, '0'));
const state = computed(() => {
  if (flow.error.value) return '连接异常';
  if (flow.loading.value) return '加载中';
  if (flow.connection.value && flow.connection.value !== '已连接') return flow.connection.value;
  return flow.session.value?.execution.state === 'running' ? '实时更新' : sessionStatus(flow.session.value?.execution.state);
});
function bottom() {
  following.value = true;
  unread.value = false;
  if (viewport.value) viewport.value.scrollTop = viewport.value.scrollHeight;
}
function onScroll() {
  const el = viewport.value;
  if (!el || paging) return;
  following.value = el.scrollHeight - el.clientHeight - el.scrollTop < 5;
  if (following.value) unread.value = false;
}
let paging = false;
async function earlier() {
  const el = viewport.value;
  if (!el || paging) return;
  const first = el.querySelector<HTMLElement>('[data-seq]');
  const top = first?.getBoundingClientRect().top;
  following.value = false; paging = true;
  try {
    await flow.older(); await nextTick();
    if (first?.isConnected && top !== undefined) el.scrollTop += first.getBoundingClientRect().top - top;
  } finally { paging = false; }
}
async function toggle() {
  expanded.value = !expanded.value;
  await nextTick();
  if (expanded.value && viewport.value) { following.value = false; viewport.value.scrollTop = 0; }
  else bottom();
}
watch(latest, async () => {
  const el = viewport.value;
  const pinned = following.value && (!el || el.scrollHeight - el.clientHeight - el.scrollTop < 5);
  const last = rows.value.at(-1);
  emit('latest', last ? last.label + (last.input || !last.text ? '' : ' · ' + last.text) : '');
  await nextTick();
  if (pinned && following.value) bottom();
  else unread.value = true;
}, { immediate: true });
watch(() => props.visible, async visible => { if (visible && following.value) { await nextTick(); bottom(); } });
</script>

<template>
  <section class="activity-stream" :class="{compact, expanded}" :aria-label="compact ? '子会话实时执行过程' : '子会话执行实况'">
    <header><strong>执行过程</strong><span role="status" :class="{ streaming: state === '实时更新' }">{{ state }}</span></header>
    <div ref="viewport" class="activity-viewport" @scroll="onScroll">
      <button v-if="full && flow.olderCursor.value" type="button" :disabled="flow.loadingOlder.value" @click="earlier">加载更早活动</button>
      <p v-if="flow.error.value" role="alert">{{ flow.error.value }} <button @click="flow.reload()">重新连接</button></p>
      <p v-else-if="!rows.length">{{ flow.loading.value ? '正在加载执行记录…' : '等待执行活动' }}</p>
      <article v-for="row in rows" :key="row.key" :data-seq="row.seq">
        <time :datetime="row.at">{{ clockTime(row.at, true) }}</time>
        <details v-if="row.input && full && row.text"><summary>收到输入 · 查看要求</summary><p>{{ row.text }}</p></details>
        <div v-else>
          <strong>{{ row.label }}</strong><span v-if="row.text">{{ row.text }}</span>
          <details v-if="full && row.target && !row.text.includes(row.target)"><summary>查看调用内容</summary><p>{{ row.target }}</p></details>
        </div>
      </article>
    </div>
    <footer v-if="compact || !following">
      <button v-if="compact" type="button" :aria-expanded="expanded" @click="toggle">{{ expanded ? '收起过程 ▴' : '展开完整过程 ▾' }}</button>
      <button v-if="!following" type="button" @click="bottom">{{ unread ? '有新动态 ↓' : '回到最新 ↓' }}</button>
      <small v-else>↓ 跟随最新</small>
    </footer>
  </section>
</template>

<style scoped>
.activity-stream{min-width:0;display:flex;flex-direction:column;min-height:0;color:var(--id-text-primary)}
.compact{border:1px solid var(--id-border-subtle);border-radius:8px;background:var(--id-bg-sunken,var(--id-bg-surface));overflow:hidden}
header,footer{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:7px 12px;font-size:12px}
header span,time,small{color:var(--id-text-secondary);font-size:11px}
.streaming{color:var(--id-status-success)}.streaming:before{content:'';display:inline-block;width:6px;height:6px;margin-right:5px;border-radius:50%;background:currentColor}
summary{cursor:pointer;color:var(--id-text-secondary)}details p{white-space:pre-wrap}
.activity-viewport{overflow:auto;overscroll-behavior:contain;overflow-anchor:none;scrollbar-gutter:stable;min-height:0;padding:0 10px;background:var(--id-bg-surface)}
.compact .activity-viewport{height:96px;flex:none}
.compact.expanded .activity-viewport{height:clamp(180px,34vh,350px)}
article{display:flex;gap:10px;align-items:baseline;font-size:12px;line-height:18px;padding:7px 0}
article div{min-width:0;overflow-wrap:anywhere;white-space:pre-wrap}
article strong{font-weight:600;margin-right:7px}
.compact:not(.expanded) article div{overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
time{white-space:nowrap;font-variant-numeric:tabular-nums}
article span{color:var(--id-text-secondary)}
article:last-child strong,button{color:var(--id-accent-primary)}
.compact article:last-child{background:var(--id-accent-primary-soft)}
button{border:0;background:transparent;font:inherit;font-size:12px;cursor:pointer}
footer{border-top:1px solid var(--id-border-subtle)}
p{font-size:12px;color:var(--id-text-secondary)}
</style>
