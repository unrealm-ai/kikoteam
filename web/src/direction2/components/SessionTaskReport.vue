<script setup lang="ts">
import { computed } from 'vue';
import type { SessionEvent } from '../api/manager';
import { useI18n } from '../i18n';
import { eventText, sessionStatus, taskReport, type TaskNavigationTarget } from '../utils/session-presentation';
import PublishedTaskVideos from './PublishedTaskVideos.vue';
import PublishedArtifacts from './PublishedArtifacts.vue';
import PublishedTaskImages from './PublishedTaskImages.vue';
import SessionMarkdown from './SessionMarkdown.vue';
const { isZh, t } = useI18n();
const props = defineProps<{ event: SessionEvent; workspace?: string | undefined; title?: string | undefined; canOpenTask?: boolean | undefined; reply?: SessionEvent[] | undefined }>();
const emit = defineEmits<{ openTask: [target: TaskNavigationTarget] }>();
const report = computed(() => taskReport(props.event));
const successful = computed(() => report.value?.outcome === 'completed' && !report.value.unknown);
const pendingWarning = computed(() => {
  const current = report.value;
  if (!current) return '';
  const parts: string[] = [];
  if (current.background === null) parts.push(t('chat.report.backgroundUnknown'));
  else if (current.background > 0) parts.push(t('chat.report.backgroundRemaining', { count: current.background }));
  if (current.queued > 0) parts.push(t('chat.report.queuedRemaining', { count: current.queued }));
  return parts.join(isZh.value ? '' : ' ');
});
</script>
<template>
  <section :class="['report-card', { successful, failed: report?.outcome === 'failed' || report?.outcome === 'rejected' }]">
    <header><span class="report-symbol" aria-hidden="true">{{ successful ? '✓' : '↳' }}</span><div><span class="report-label">{{ t('chat.report.label') }}</span><h3>{{ title || t('chat.report.defaultTitle') }}</h3></div><span class="report-outcome">{{ report ? sessionStatus(report.outcome) : t('chat.report.outcomePending') }}</span></header>
    <p v-if="!report" class="report-warning">{{ t('chat.report.invalidFormat') }}</p>
    <template v-else>
      <div class="report-facts"><span>{{ t('chat.report.factReturned') }}</span><span v-if="event.status === 'queued'">{{ t('chat.report.factQueued') }}</span><span v-else-if="event.status === 'started'">{{ t('chat.report.factStarted') }}</span><span v-else>{{ sessionStatus(event.status) }}</span></div>
      <p v-if="report.unknown" class="report-warning">{{ t('chat.report.unknownWarning') }}</p>
      <p v-if="pendingWarning" class="report-warning">{{ pendingWarning }}</p>
      <PublishedTaskImages v-if="workspace && report.task.kind === 'task' && report.images.length" :workspace="workspace" :task="report.task.id" :images="report.images" />
      <PublishedTaskVideos v-if="workspace && report.task.kind === 'task' && report.videos.length" :workspace="workspace" :task="report.task.id" :videos="report.videos" />
      <PublishedArtifacts v-if="workspace && report.files.length" :workspace="workspace" :task-id="report.task.id" :files="report.files" />
      <div v-if="reply?.length" class="report-answer"><SessionMarkdown v-for="message in reply" :key="message.message_id || message.seq" :text="eventText(message)" /></div>
      <details class="report-original" :open="!reply?.length"><summary>{{ reply?.length ? t('chat.report.viewOriginal') : t('chat.report.viewTurnResult') }}</summary><SessionMarkdown :text="report.result || t('chat.report.emptyResult')" /></details>
      <footer><span>{{ t('chat.report.footerNote') }}</span><button v-if="canOpenTask" type="button" @click="emit('openTask', report.task)">{{ t('chat.report.openTaskButton') }}</button></footer>
    </template>
  </section>
</template>
<style scoped>
.report-card {
  border: 0;
  border-radius: 20px;
  overflow: hidden;
  background: var(--gb-bg-elevated, var(--id-bg-surface));
  box-shadow: var(--gb-shadow-island, 0 0 0 0.5px rgba(28, 28, 28, 0.10), 0 2px 10px rgba(28, 28, 28, 0.05));
  min-width: 0;
}
.report-card > header {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 16px 18px 10px;
}
.report-symbol {
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  font-size: 16px;
  background: var(--gb-warn-soft, var(--id-status-warning-soft));
  color: var(--gb-warn-text, var(--id-status-warning));
  flex-shrink: 0;
}
.successful .report-symbol {
  background: var(--gb-success-soft, var(--id-status-success-soft));
  color: var(--gb-success-text, var(--id-status-success));
}
.failed .report-symbol,
.failed .report-outcome {
  background: var(--gb-danger-soft, var(--id-status-danger-soft));
  color: var(--gb-danger-text, var(--id-status-danger));
}
.report-label {
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-size: 11.5px;
}
.report-card h3 {
  margin: 1px 0 0;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--gb-text-primary, var(--id-text-primary));
  overflow-wrap: anywhere;
}
.report-outcome {
  margin-left: auto;
  flex-shrink: 0;
  font-size: 11.5px;
  font-weight: 500;
  color: var(--gb-text-secondary, var(--id-text-secondary));
  padding: 3px 9px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary, var(--id-bg-muted));
}
.successful .report-outcome {
  color: var(--gb-success-text, var(--id-status-success));
  background: var(--gb-success-soft, var(--id-status-success-soft));
}
.report-facts {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  padding: 0 18px 10px;
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-size: 11.5px;
}
.report-warning {
  margin: 0;
  padding: 8px 18px;
  color: var(--gb-warn-text, var(--id-status-warning));
  font-size: 12.5px;
}
.report-answer {
  padding: 4px 18px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.report-original {
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  padding: 11px 18px;
}
.report-original summary {
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}
.report-original summary:hover {
  color: var(--gb-text-primary, var(--id-text-primary));
}
.report-original[open] summary { margin-bottom: 12px; }
.report-card footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 10px 18px 12px;
  background: var(--gb-bg-chrome, #FCFCFC);
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  font-size: 11.5px;
  color: var(--gb-text-tertiary, var(--id-text-muted));
}
.report-card footer button {
  height: 30px;
  padding: 0 12px;
  border: 0;
  border-radius: 9999px;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-primary, #1C1C1C);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease;
}
.report-card footer button:hover {
  background: var(--gb-bg-secondary-hover, rgba(28, 28, 28, 0.11));
}
button:focus-visible,
summary:focus-visible {
  outline: 2px solid var(--gb-focus-ring, var(--id-accent-primary));
  outline-offset: 2px;
}
</style>
