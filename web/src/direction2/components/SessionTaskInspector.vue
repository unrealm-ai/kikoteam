<script setup lang="ts">
import { computed, ref } from 'vue';
import type { TaskRecord } from '../api/tasks';
import { useI18n } from '../i18n';
import SubSessionActivity from './SubSessionActivity.vue';
import TaskCard from './TaskCard.vue';

const { t } = useI18n();
const props = defineProps<{ workspace: string; task: TaskRecord; canRevise: boolean }>();
const emit = defineEmits<{ changed: []; revise: [file?: string]; details: [id?: string] }>();
const tab = ref<'overview' | 'live'>('overview');
const session = computed(() => props.task.inline ? '' : props.task.session_id);
const latest = ref('');
function openLive() { tab.value = 'live'; }
defineExpose({ openLive });
</script>

<template>
  <section class="inspector" :aria-label="t('chat.inspector.aria')">
    <nav :aria-label="t('chat.inspector.navAria')">
      <button :aria-pressed="tab==='overview'" @click="tab='overview'">{{ t('chat.inspector.tab.overview') }}</button>
      <button :aria-pressed="tab==='live'" :disabled="!session" @click="openLive">{{ t('chat.inspector.tab.live') }}</button>
    </nav>
    <div v-show="tab==='overview'" class="overview">
      <TaskCard :task="task" :workspace="workspace" :can-revise="canRevise" @changed="emit('changed')" @revise="emit('revise',$event)" @details="emit('details',$event)">
        <template #activity><button v-if="session && latest" class="recent" @click="openLive" :title="latest">{{ t('chat.inspector.recentActivity', { latest }) }}</button></template>
      </TaskCard>
    </div>
    <SubSessionActivity v-if="session" v-show="tab==='live'" :key="workspace + session" :visible="tab==='live'" :workspace="workspace" :session="session" @latest="latest=$event" />
  </section>
</template>

<style scoped>
.inspector {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  width: 100%;
  background: var(--gb-bg-pane, var(--id-bg-surface));
}
nav {
  display: flex;
  gap: 4px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  background: var(--gb-bg-drawer, #F8F8F8);
}
button {
  background: transparent;
  border: 0;
  color: var(--gb-text-tertiary, var(--id-text-secondary));
  cursor: pointer;
  font: inherit;
  font-size: 12.5px;
  font-weight: 500;
  transition: background-color 140ms ease, color 140ms ease, box-shadow 140ms ease;
}
nav button {
  padding: 5px 12px;
  border-radius: 9999px;
}
nav button:hover:not(:disabled) {
  color: var(--gb-text-primary, #1C1C1C);
  background: var(--gb-bg-hover, rgba(28, 28, 28, 0.055));
}
nav button[aria-pressed=true] {
  background: var(--gb-bg-elevated, #FFFFFF);
  color: var(--gb-text-primary, #1C1C1C);
  font-weight: 600;
  box-shadow: var(--gb-shadow-active-item, 0 0 0 0.5px rgba(28, 28, 28, 0.08), 0 1px 3px rgba(28, 28, 28, 0.06));
}
button:disabled, time, small, .muted {
  color: var(--gb-text-quaternary, var(--id-text-muted));
  cursor: default;
}
.overview, .timeline {
  overflow: auto;
  overscroll-behavior: contain;
  padding: 16px;
  min-height: 0;
}
.overview :deep(.task-card) {
  border: 0;
  box-shadow: none;
  border-radius: 0;
  padding: 0;
}
.recent {
  display: inline-block;
  max-width: 100%;
  margin: 10px 0 2px;
  padding: 4px 10px;
  border-radius: 9999px;
  background: var(--gb-accent-soft, rgba(30, 134, 252, 0.09));
  text-align: left;
  color: var(--gb-accent-text, #0B6DD3);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.recent:hover {
  background: rgba(30, 134, 252, 0.14);
}
</style>
