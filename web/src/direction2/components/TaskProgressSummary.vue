<script setup lang="ts">
import { computed } from 'vue';
import type { TaskProgress } from '../api/tasks';
import { t } from '../i18n';
import { taskPhaseLabel } from '../utils/session-presentation';

defineProps<{ progress: TaskProgress }>();

const delivery = computed<Record<string, string>>(() => ({
  confirmed: t('tasks.progressSummary.delivery.confirmed'),
  pending: t('tasks.progressSummary.delivery.pending'),
  unconfirmed: t('tasks.progressSummary.delivery.unconfirmed'),
  partial: t('tasks.progressSummary.delivery.partial'),
  failed: t('tasks.progressSummary.delivery.failed'),
}));
const channels = computed<Record<string, string>>(() => ({
  web: t('common.channel.web'),
  feishu: t('common.channel.feishu'),
  dingtalk: t('common.channel.dingtalk'),
  wecom: t('tasks.progressSummary.channel.wecomShort'),
}));
const label = (phase: string) => taskPhaseLabel(phase);
</script>

<template>
  <dl class="task-progress" :aria-label="t('tasks.shared.taskStatusSummary')">
    <div><dt>{{ t('tasks.shared.taskStatus') }}</dt><dd>{{ label(progress.phase) }}</dd></div>
    <div v-if="progress.assignee"><dt>{{ t('tasks.progressSummary.label.assignee') }}</dt><dd>{{ progress.assignee }}</dd></div>
    <div v-if="progress.confirmation?.recipient"><dt>{{ t('tasks.progressSummary.label.recipient') }}</dt><dd>{{ progress.confirmation.recipient }}</dd></div>
    <div v-if="progress.confirmation?.question"><dt>{{ t('tasks.progressSummary.label.question') }}</dt><dd>{{ progress.confirmation.question }}</dd></div>
    <div v-for="(item, index) in progress.handoffs" :key="index"><dt>{{ t('tasks.progressSummary.label.handoff') }}</dt><dd>{{ item.assignee }} · {{ label(item.phase) }}</dd></div>
    <div v-for="item in progress.delivery" :key="item.channel"><dt>{{ t('tasks.progressSummary.label.delivery') }}</dt><dd>{{ channels[item.channel] }} · {{ delivery[item.phase] || t('tasks.progressSummary.delivery.unconfirmed') }}</dd></div>
  </dl>
</template>

<style scoped>
.task-progress{margin:8px 0;font-size:12px}
.task-progress div{display:grid;grid-template-columns:5em minmax(0,1fr);gap:8px;margin:4px 0}
.task-progress dt{color:var(--id-text-muted)}
.task-progress dd{margin:0;overflow-wrap:anywhere}
</style>
