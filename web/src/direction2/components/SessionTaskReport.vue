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

.report-card{border:1px solid var(--id-border-subtle);border-radius:12px;overflow:hidden;background:var(--id-bg-surface);min-width:0}.report-card>header{display:flex;align-items:center;gap:10px;padding:17px 18px 12px}.report-symbol{width:34px;height:34px;display:grid;place-items:center;border-radius:10px;font-size:17px;background:var(--id-status-warning-soft);color:var(--id-status-warning);flex-shrink:0}.successful .report-symbol{background:var(--id-status-success-soft);color:var(--id-status-success)}.failed .report-symbol,.failed .report-outcome{background:var(--id-status-danger-soft);color:var(--id-status-danger)}.report-label{color:var(--id-text-muted);font-size:11px}.report-card h3{margin:1px 0 0;font-size:14px;font-weight:600;overflow-wrap:anywhere}.report-outcome{margin-left:auto;flex-shrink:0;font-size:11px;color:var(--id-text-secondary);padding:3px 7px;border-radius:5px;background:var(--id-bg-muted)}.successful .report-outcome{color:var(--id-status-success);background:var(--id-status-success-soft)}.report-facts{display:flex;gap:12px;flex-wrap:wrap;padding:0 18px 12px;color:var(--id-text-muted);font-size:11px}.report-warning{margin:0;padding:8px 18px;color:var(--id-status-warning);font-size:12px}.report-answer{padding:2px 18px 16px;display:flex;flex-direction:column;gap:14px}.report-original{border-top:1px solid var(--id-border-subtle);padding:11px 18px}.report-original summary{color:var(--id-text-muted);font-size:11px;cursor:pointer}.report-original[open] summary{margin-bottom:14px}.report-card footer{display:flex;justify-content:space-between;gap:10px;flex-wrap:wrap;padding:12px 18px;background:var(--id-bg-subtle);border-top:1px solid var(--id-border-subtle);font-size:11px;color:var(--id-text-muted)}.report-card footer button{border:0;background:transparent;color:var(--id-accent-primary);font:inherit;padding:0;cursor:pointer}button:focus-visible,summary:focus-visible{outline:2px solid var(--id-accent-primary);outline-offset:3px}
</style>
