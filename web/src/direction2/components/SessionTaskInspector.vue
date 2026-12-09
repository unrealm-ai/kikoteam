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
.inspector{display:flex;flex-direction:column;min-width:0;min-height:0;width:100%;background:var(--id-bg-surface)}
nav{display:flex;gap:18px;padding:0 18px;border-bottom:1px solid var(--id-border-subtle)}
button{background:transparent;border:0;color:var(--id-text-secondary);cursor:pointer;font:inherit;font-size:13px}
nav button{padding:12px 0;border-bottom:2px solid transparent}
button[aria-pressed=true]{color:var(--id-text-primary);border-color:var(--id-accent-primary);font-weight:600}
button:disabled,time,small,.muted{color:var(--id-text-muted)}
.overview,.timeline{overflow:auto;overscroll-behavior:contain;padding:16px;min-height:0}
.overview :deep(.task-card){border:0;padding:0}
.recent{display:block;max-width:100%;margin:10px 0;text-align:left;color:var(--id-accent-primary);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
</style>
