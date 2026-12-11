<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import type { SessionEvent } from '../api/manager';
import { useSubSessionActivity } from '../composables/useSubSessionActivity';
import { listSeparator, useI18n } from '../i18n';
import { clockTime, eventText, sessionStatus, toolName, toolStatus, toolTarget } from '../utils/session-presentation';

const { t } = useI18n();
const props = defineProps<{ workspace: string; session: string; compact?: boolean; visible?: boolean }>();
const emit = defineEmits<{ latest: [text: string] }>();
const flow = useSubSessionActivity(props.workspace, props.session);
const expanded = ref(false), following = ref(true), unread = ref(false);
const viewport = ref<HTMLElement>();
const full = computed(() => !props.compact || expanded.value);
function activity(event: SessionEvent) {
  switch (event.type) {
    case 'task.progress_updated': return { label: t('chat.subSession.label.progressUpdated'), text: event.summary || '' };
    case 'agent.tool_use':
    case 'agent.tool_result':
      if (event.name?.split('__').at(-1) === 'update_task_progress' && event.status !== 'failed') return;
      {
        const target = toolTarget(event);
        const command = event.name?.split('__').at(-1) === 'bash_start';
        const preview = command ? '' : target.startsWith('/') ? target.split('/').filter(Boolean).slice(-2).join('/') : target;
        return { label: toolName(event), text: [toolStatus(event), preview].filter(Boolean).join(' · '), target };
      }
    case 'agent.message': return { label: t('chat.subSession.label.reply'), text: eventText(event) };
    case 'user.message': return { label: t('chat.subSession.label.userInput'), text: eventText(event), input: true };
    case 'input.updated': return { label: t('chat.subSession.label.inputUpdated'), text: sessionStatus(event.status) };
    case 'turn.updated': return { label: t('chat.subSession.label.turnUpdated'), text: event.error?.message || sessionStatus(event.status) };
    case 'session.requires_action': return { label: t('chat.subSession.label.requiresAction'), text: event.required_actions?.map(action => action.title).join(listSeparator()) || '' };
    case 'session.error': return { label: t('chat.subSession.label.error'), text: event.error?.message || event.message || '' };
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
const latestSummary = computed(() => {
  const last = rows.value.at(-1);
  return last ? last.label + (last.input || !last.text ? '' : ' · ' + last.text) : '';
});
const isStreaming = computed(() =>
  !flow.error.value &&
  !flow.loading.value &&
  (!flow.connection.value || flow.connection.value === t('common.state.connected')) &&
  flow.session.value?.execution.state === 'running'
);
const state = computed(() => {
  if (flow.error.value) return t('chat.subSession.state.connectionError');
  if (flow.loading.value) return t('chat.subSession.state.loading');
  if (flow.connection.value && flow.connection.value !== t('common.state.connected')) return flow.connection.value;
  return flow.session.value?.execution.state === 'running' ? t('chat.subSession.state.live') : sessionStatus(flow.session.value?.execution.state);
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
watch(latestSummary, text => { emit('latest', text); }, { immediate: true });
watch(latest, async () => {
  const el = viewport.value;
  const pinned = following.value && (!el || el.scrollHeight - el.clientHeight - el.scrollTop < 5);
  await nextTick();
  if (pinned && following.value) bottom();
  else unread.value = true;
}, { immediate: true });
watch(() => props.visible, async visible => { if (visible && following.value) { await nextTick(); bottom(); } });
</script>

<template>
  <section class="activity-stream" :class="{compact, expanded}" :aria-label="compact ? t('chat.subSession.aria.compact') : t('chat.subSession.aria.full')">
    <header><strong>{{ t('chat.subSession.heading') }}</strong><span role="status" :class="{ streaming: isStreaming }">{{ state }}</span></header>
    <div ref="viewport" class="activity-viewport" @scroll="onScroll">
      <button v-if="full && flow.olderCursor.value" type="button" :disabled="flow.loadingOlder.value" @click="earlier">{{ t('chat.subSession.loadEarlier') }}</button>
      <p v-if="flow.error.value" role="alert">{{ flow.error.value }} <button @click="flow.reload()">{{ t('chat.subSession.reconnect') }}</button></p>
      <p v-else-if="!rows.length">{{ flow.loading.value ? t('chat.subSession.loadingRecords') : t('chat.subSession.waiting') }}</p>
      <article v-for="row in rows" :key="row.key" :data-seq="row.seq">
        <time :datetime="row.at">{{ clockTime(row.at, true) }}</time>
        <details v-if="row.input && full && row.text"><summary>{{ t('chat.subSession.viewInput') }}</summary><p>{{ row.text }}</p></details>
        <div v-else>
          <strong>{{ row.label }}</strong><span v-if="row.text">{{ row.text }}</span>
          <details v-if="full && row.target && !row.text.includes(row.target)"><summary>{{ t('chat.subSession.viewCall') }}</summary><p>{{ row.target }}</p></details>
        </div>
      </article>
    </div>
    <footer v-if="compact || !following">
      <button v-if="compact" type="button" :aria-expanded="expanded" @click="toggle">{{ expanded ? t('chat.subSession.collapse') : t('chat.subSession.expand') }}</button>
      <button v-if="!following" type="button" @click="bottom">{{ unread ? t('chat.subSession.unread') : t('chat.subSession.jumpLatest') }}</button>
      <small v-else>{{ t('chat.subSession.following') }}</small>
    </footer>
  </section>
</template>

<style scoped>
.activity-stream {
  min-width: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
  color: var(--gb-text-primary, var(--id-text-primary));
}
.compact {
  border: 0;
  border-radius: 16px;
  background: var(--gb-bg-elevated, var(--id-bg-surface));
  box-shadow: var(--gb-shadow-card, 0 0 0 0.5px rgba(28, 28, 28, 0.09), 0 2px 8px rgba(28, 28, 28, 0.04));
  overflow: hidden;
}
header, footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 13px;
  font-size: 12px;
  background: var(--gb-bg-chrome, #FCFCFC);
}
header {
  border-bottom: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
}
header span, time, small {
  color: var(--gb-text-tertiary, var(--id-text-secondary));
  font-size: 11px;
}
.streaming {
  color: var(--gb-success-text, var(--id-status-success));
  font-weight: 500;
}
.streaming:before {
  content: '';
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 5px;
  border-radius: 50%;
  background: var(--gb-success, currentColor);
  animation: gb-pulse-ring 1.6s ease-in-out infinite;
}
summary {
  cursor: pointer;
  color: var(--gb-text-tertiary, var(--id-text-secondary));
}
details p { white-space: pre-wrap; }
.activity-viewport {
  overflow: auto;
  overscroll-behavior: contain;
  overflow-anchor: none;
  scrollbar-gutter: stable;
  min-height: 0;
  padding: 4px 12px;
  background: var(--gb-bg-pane, var(--id-bg-surface));
}
.compact .activity-viewport { height: 96px; flex: none; }
.compact.expanded .activity-viewport { height: clamp(180px, 34vh, 350px); }
article {
  display: flex;
  gap: 10px;
  align-items: baseline;
  font-size: 12.5px;
  line-height: 18px;
  padding: 7px 6px;
  border-radius: 8px;
}
article div {
  min-width: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
article strong {
  font-weight: 600;
  margin-right: 7px;
  color: var(--gb-text-primary, var(--id-text-primary));
}
.compact:not(.expanded) article div {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
time {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
  font-family: var(--gb-font-mono, var(--id-font-mono));
}
article span { color: var(--gb-text-secondary, var(--id-text-secondary)); }
article:last-child strong,
button {
  color: var(--gb-accent-text, var(--id-accent-primary));
}
.compact article:last-child {
  background: var(--gb-accent-soft, rgba(30, 134, 252, 0.08));
}
button {
  border: 0;
  background: transparent;
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 9999px;
  transition: background-color 140ms ease;
}
button:hover {
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
}
footer {
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
}
p {
  font-size: 12px;
  color: var(--gb-text-tertiary, var(--id-text-secondary));
}
</style>
