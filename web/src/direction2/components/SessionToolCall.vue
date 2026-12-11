<script setup lang="ts">
import { computed, ref } from 'vue';
import type { SessionEvent } from '../api/manager';
import type { TaskRecord } from '../api/tasks';
import TaskStepProgress from './TaskStepProgress.vue';
import PublishedTaskVideos from './PublishedTaskVideos.vue';
import PublishedArtifacts from './PublishedArtifacts.vue';
import PublishedTaskImages from './PublishedTaskImages.vue';
import { useI18n } from '../i18n';
import { taskCardState, clockTime, type SessionTaskReport } from '../utils/session-presentation';
import { isTaskDetailLinkTool, availability, duration, jsonText, outputText, record, taskAction, toolTaskTarget, text, toolFailed, toolName, toolOutput, toolStatus, toolStatusKind, toolTarget, type TaskNavigationTarget } from '../utils/session-presentation';
const { t } = useI18n();
const props = defineProps<{ event: SessionEvent; reports?: Map<string, SessionTaskReport>; workspace?: string | undefined; task?: TaskRecord | undefined; taskTitle?: string | undefined; canOpenTask?: boolean | undefined }>();
const emit = defineEmits<{ openTask: [target: TaskNavigationTarget] }>();
const tab = ref<'input' | 'output'>('output');
const action = computed(() => taskAction(props.event));
const output = computed(() => record(toolOutput(props.event)));
const input = computed(() => props.event.input_state === 'available' ? record(props.event.input) : {});
const target = computed(() => toolTaskTarget(props.event));
const statusKind = computed(() => toolStatusKind(props.event));
const status = computed(() => toolStatus(props.event));
const failed = computed(() => toolFailed(props.event));
const live = computed(() => statusKind.value === 'triggered' && props.task ? taskCardState(props.task) : undefined);
const isBash = computed(() => !action.value && ['bash_start', 'bash_poll', 'bash_write', 'bash_stop', 'bash_terminate'].includes(props.event.name || ''));
const progress = computed(() => live.value?.showProgress ? props.task?.reported_progress : null);
const report = computed(() => {
  const task = props.task;
  if (live.value?.state !== 'completed' || !task?.latest_turn) return null;
  const result = props.reports?.get(task.latest_turn.id);
  if (result?.task.kind !== 'task' || result.task.id !== task.task_id) return null;
  return result;
});
const showImages = computed(() => !!props.workspace && !!report.value?.images.length);
const showVideos = computed(() => !!props.workspace && !!report.value?.videos.length);
const updatedAt = computed(() => live.value?.state === 'completed'
  ? props.task?.latest_turn?.finished_at || progress.value?.occurred_at
  : progress.value?.occurred_at);
const instruction = computed(() => text(input.value.instruction) || text(input.value.text));
const error = computed(() => props.event.error?.message || text(record(output.value.error).message));
const outputID = computed(() => `tool-output-${props.event.tool_use_id || props.event.seq}`);
const inputID = computed(() => `tool-input-${props.event.tool_use_id || props.event.seq}`);
function moveTab(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
  event.preventDefault();
  tab.value = event.key === 'Home' ? 'input' : event.key === 'End' ? 'output' : tab.value === 'input' ? 'output' : 'input';
  (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]')[tab.value === 'input' ? 0 : 1]?.focus();
}
</script>
<template>
  <section :class="['tool-card', { 'task-action': action, 'is-bash': isBash, failed, pending: event.status !== 'completed' || statusKind === 'background_running' || statusKind === 'ended' || statusKind === 'queued_delivery' || statusKind === 'delivery_unconfirmed' }]">
    <header v-if="action" class="task-action-header">
      <span class="tool-symbol" aria-hidden="true">↗</span>
      <div class="action-title"><span>{{ action }}</span><strong>{{ taskTitle || text(input.title) || t('chat.tool.defaultTaskTitle') }}</strong></div>
      <span class="tool-status" :data-task-state="live?.state">{{ live?.label || status }}</span>
    </header>
    <div v-if="action" class="task-action-body">
      <p v-if="error" class="tool-error">{{ error }}</p>
      <p v-else-if="failed" class="tool-error">{{ t('chat.tool.actionFailedFallback') }}</p>
      <template v-else-if="live">
        <p v-if="live.message">{{ live.message }}</p>
        <PublishedTaskImages v-if="showImages && report && workspace && task" compact :workspace="workspace" :task="task.task_id" :images="report.images" />
        <PublishedTaskVideos v-if="showVideos && report && workspace && task" :workspace="workspace" :task="task.task_id" :videos="report.videos" />
        <PublishedArtifacts v-if="workspace && task && report?.files.length" :workspace="workspace" :task-id="task.task_id" :files="report.files" />
        <TaskStepProgress v-if="progress" :progress="progress" :previous="!task?.execution.active_turn_id" in-card :has-result-preview="showImages || showVideos" />
        <p v-else-if="live.state === 'completed' && !showImages && !showVideos">{{ t('chat.tool.turnCompletedHint') }}</p>
      </template>
      <p v-else-if="event.name === 'task_delegation_create_session'">{{ statusKind === 'triggered' ? t('chat.tool.create.triggered') : event.status === 'completed' ? t('chat.tool.create.unconfirmed') : t('chat.tool.create.pending') }}</p>
      <p v-else-if="event.name === 'task_delegation_stop_session'">{{ t('chat.tool.stopHint') }}</p>
      <p v-else-if="isTaskDetailLinkTool(event.name) && statusKind === 'queued_delivery'">{{ t('chat.tool.link.queued') }}</p>
      <p v-else-if="isTaskDetailLinkTool(event.name) && statusKind === 'delivery_unconfirmed'">{{ t('chat.tool.link.unconfirmed') }}</p>
      <p v-else-if="isTaskDetailLinkTool(event.name) && statusKind === 'not_sent'" class="tool-error">{{ t('chat.tool.link.notSent') }}</p>
      <p v-else>{{ event.summary || t('chat.tool.defaultSummary') }}</p>
    </div>
    <div :class="{ 'task-disclosures': action }">
    <details v-if="action && instruction" class="task-instruction"><summary>{{ t('chat.tool.instructionSummary') }}</summary><p>{{ instruction }}</p></details>
    <details class="tool-details">
      <summary>
        <template v-if="!action"><span class="tool-symbol" aria-hidden="true">{{ failed ? '!' : event.status === 'completed' ? '✓' : '⋯' }}</span><span class="tool-heading"><strong>{{ toolName(event) }}</strong><span v-if="toolTarget(event)" class="tool-target" :class="{ 'bash-cmd': isBash }">{{ toolTarget(event) }}</span></span><span class="tool-status">{{ status }}</span></template>
        <span v-else>{{ t('chat.tool.detailsSummary') }}</span><span v-if="duration(event)" class="tool-duration">{{ duration(event) }}</span><span class="chevron" aria-hidden="true">⌄</span>
      </summary>
      <div class="tool-content">
        <p v-if="error && !action" class="tool-error" role="status">{{ error }}</p>
        <div class="io-tabs" role="tablist" :aria-label="t('chat.tool.ioTabsAria')" @keydown="moveTab"><button :id="`${inputID}-tab`" type="button" role="tab" :tabindex="tab === 'input' ? 0 : -1" :aria-selected="tab === 'input'" :aria-controls="inputID" @click="tab = 'input'">{{ t('chat.tool.tab.input') }}</button><button :id="`${outputID}-tab`" type="button" role="tab" :tabindex="tab === 'output' ? 0 : -1" :aria-selected="tab === 'output'" :aria-controls="outputID" @click="tab = 'output'">{{ t('chat.tool.tab.output') }}</button></div>
        <div v-if="tab === 'input'" :id="inputID" role="tabpanel" :aria-labelledby="`${inputID}-tab`">
          <template v-if="event.input_state === 'available'"><template v-if="typeof input.command === 'string'"><div class="field-label">{{ t('chat.tool.field.command') }}</div><pre :class="{ 'terminal-pre': isBash }">{{ input.command }}</pre><dl v-if="input.cwd"><dt>{{ t('chat.tool.field.cwd') }}</dt><dd>{{ input.cwd }}</dd></dl></template><template v-else><div class="field-label">{{ t('chat.tool.field.params') }}</div><pre>{{ jsonText(event.input) }}</pre></template></template>
          <p v-else class="unavailable">{{ t('chat.tool.inputUnavailable', { state: availability(event.input_state) }) }}</p>
        </div>
        <div v-else :id="outputID" role="tabpanel" :aria-labelledby="`${outputID}-tab`">
          <template v-if="event.output_state === 'available'"><div class="output-meta"><span>{{ status }}</span><span v-if="typeof output.exit_code === 'number'">{{ t('chat.tool.exitCode', { code: output.exit_code }) }}</span></div><p v-if="output.output_truncated || output.has_more || output.output_complete === false" class="unavailable">{{ t('chat.tool.outputTruncated') }}</p><pre v-if="outputText(event)" :class="{ 'terminal-pre': isBash }">{{ outputText(event) }}</pre><p v-else class="unavailable">{{ t('chat.tool.outputEmpty') }}</p><details class="raw-output"><summary>{{ t('chat.tool.rawOutputSummary') }}</summary><pre>{{ jsonText(event.output) }}</pre></details></template>
          <p v-else class="unavailable">{{ t('chat.tool.outputUnavailable', { state: availability(event.output_state) }) }}</p>
        </div>
        <div class="tool-technical-name">{{ event.name || t('chat.tool.technicalFallback') }}</div>
      </div>
    </details>
    </div>
    <footer v-if="action && (updatedAt || (canOpenTask && target))" class="task-footer">
      <time v-if="updatedAt" :datetime="updatedAt">{{ live?.state === 'background_active' && !task?.execution.active_turn_id ? t('chat.tool.previousUpdatedAt', { time: clockTime(updatedAt) }) : t('chat.tool.updatedAt', { time: clockTime(updatedAt) }) }}</time>
      <button v-if="canOpenTask && target" type="button" class="task-link" @click="emit('openTask', target)">{{ t('chat.tool.viewTask') }} <span aria-hidden="true">↗</span></button>
    </footer>
  </section>
</template>
<style scoped>
.tool-status[data-task-state] {
  color: var(--gb-text-secondary, var(--id-text-secondary));
  background: var(--gb-bg-secondary, var(--id-bg-muted));
}
.tool-status[data-task-state="running"] {
  color: var(--gb-accent-text, var(--id-accent-primary));
  background: var(--gb-accent-soft, var(--id-accent-primary-soft));
}
.tool-status[data-task-state="failed"],
.tool-status[data-task-state="blocked"] {
  color: var(--gb-danger-text, var(--id-status-danger));
  background: var(--gb-danger-soft, var(--id-status-danger-soft));
}
.tool-status[data-task-state="completed"] {
  color: var(--gb-success-text, var(--id-status-success));
  background: var(--gb-success-soft, var(--id-status-success-soft));
}
.tool-card {
  border: 0;
  border-radius: 14px;
  background: var(--gb-bg-elevated, var(--id-bg-surface));
  box-shadow: var(--gb-shadow-card, 0 0 0 0.5px rgba(28, 28, 28, 0.10), 0 1px 3px rgba(28, 28, 28, 0.04));
  overflow: hidden;
  font-size: 12.5px;
  min-width: 0;
  transition: box-shadow 160ms var(--gb-ease-out, ease), background-color 140ms ease;
}
.tool-card:not(.task-action):hover {
  box-shadow: var(--gb-shadow-island, 0 0 0 0.5px rgba(28, 28, 28, 0.14), 0 2px 6px rgba(28, 28, 28, 0.06));
}
.tool-details > summary {
  list-style: none;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  min-height: 36px;
  cursor: pointer;
  transition: background-color 140ms ease;
}
.tool-details > summary:hover {
  background: var(--gb-bg-quaternary, rgba(28, 28, 28, 0.035));
}
.tool-details > summary::-webkit-details-marker { display: none; }
.tool-symbol {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 22px;
  height: 22px;
  border-radius: 9999px;
  background: var(--gb-success-soft, var(--id-status-success-soft));
  color: var(--gb-success-text, var(--id-status-success));
  font-size: 11.5px;
  font-weight: 700;
}
.tool-heading {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: row;
  align-items: center;
  gap: 8px;
}
.tool-heading strong {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--gb-text-primary, var(--id-text-primary));
  white-space: nowrap;
  flex-shrink: 0;
}
.tool-target {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-family: var(--gb-font-mono, var(--id-font-mono));
  font-size: 11.5px;
  padding: 1.5px 7px;
  border-radius: 6px;
  background: var(--gb-bg-quaternary, rgba(28, 28, 28, 0.04));
}
.tool-target.bash-cmd {
  background: #1C1C1C;
  color: #F4F4F5;
}
.tool-target.bash-cmd::before { content: "$ "; opacity: 0.6; }
.tool-status {
  font-size: 11px;
  font-weight: 500;
  color: var(--gb-success-text, var(--id-status-success));
  background: var(--gb-success-soft, var(--id-status-success-soft));
  padding: 2px 8px;
  border-radius: 9999px;
  flex-shrink: 0;
}
.tool-duration {
  font-size: 11px;
  font-family: var(--gb-font-mono, var(--id-font-mono));
  font-variant-numeric: tabular-nums;
  color: var(--gb-text-quaternary, var(--id-text-muted));
  white-space: nowrap;
  flex-shrink: 0;
}
.chevron {
  color: var(--gb-text-quaternary, var(--id-text-muted));
  transition: transform 160ms var(--gb-ease-out, ease);
  flex-shrink: 0;
}
.tool-details[open] > summary .chevron { transform: rotate(180deg); }
.pending:not(.failed) .tool-status {
  color: var(--gb-text-secondary, var(--id-text-secondary));
  background: var(--gb-bg-secondary, var(--id-bg-muted));
}
.pending:not(.failed) .tool-symbol {
  background: var(--gb-accent-soft, rgba(30, 134, 252, 0.09));
  color: var(--gb-accent-text, #0B6DD3);
}
.failed .tool-status {
  color: var(--gb-danger-text, var(--id-status-danger));
  background: var(--gb-danger-soft, var(--id-status-danger-soft));
}
.tool-error { color: var(--gb-danger-text, var(--id-status-danger)); }
.failed .tool-symbol {
  background: var(--gb-danger-soft, var(--id-status-danger-soft));
  color: var(--gb-danger-text, var(--id-status-danger));
}
.tool-content {
  padding: 6px 14px 12px;
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  min-width: 0;
}
.io-tabs {
  display: inline-flex;
  gap: 2px;
  padding: 2px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  margin: 4px 0 10px;
}
.io-tabs button {
  padding: 4px 12px;
  border: 0;
  border-radius: 9999px;
  color: var(--gb-text-secondary, var(--id-text-secondary));
  background: transparent;
  cursor: pointer;
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  transition: background-color 140ms ease, color 140ms ease, box-shadow 140ms ease;
}
.io-tabs button[aria-selected=true] {
  background: var(--gb-bg-elevated, #FFFFFF);
  color: var(--gb-text-primary, #1C1C1C);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(28, 28, 28, 0.08);
}
pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 320px;
  overflow: auto;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--gb-bg-quaternary, rgba(28, 28, 28, 0.04));
  border: 0;
  box-shadow: inset 0 0 0 0.5px var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  font: 12px/1.62 var(--gb-font-mono, var(--id-font-mono));
  margin: 8px 0;
}
pre.terminal-pre {
  background: #141416;
  color: #E4E4E7;
  box-shadow: inset 0 0 0 0.5px rgba(255, 255, 255, 0.08);
}
.output-meta {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  color: var(--gb-text-tertiary, var(--id-text-secondary));
  font-size: 11px;
  font-family: var(--gb-font-mono, var(--id-font-mono));
}
.field-label,
.unavailable,
.raw-output,
.tool-technical-name {
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-size: 11.5px;
}
.unavailable { margin: 8px 0; }
.raw-output { margin-top: 10px; }
.raw-output summary,
.task-instruction summary { cursor: pointer; }
.tool-technical-name {
  margin-top: 10px;
  overflow-wrap: anywhere;
  font-family: var(--gb-font-mono, var(--id-font-mono));
  color: var(--gb-text-quaternary, var(--id-text-muted));
}
dl { display: flex; gap: 12px; overflow-wrap: anywhere; font-size: 11.5px; }
dt { color: var(--gb-text-tertiary, var(--id-text-muted)); }
dd { margin: 0; font-family: var(--gb-font-mono, var(--id-font-mono)); }

/* Grok Bot Rich Elevated Task Card (20px radius, ambient shadow) */
.task-action {
  padding: 0 18px;
  border-radius: 20px;
  box-shadow: var(--gb-shadow-island, 0 0 0 0.5px rgba(28, 28, 28, 0.10), 0 2px 10px rgba(28, 28, 28, 0.05));
}
.task-action-header {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 14px 0 12px;
}
.task-action-header .tool-symbol {
  flex: none;
  width: 32px;
  height: 32px;
  border-radius: 10px;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-primary, #1C1C1C);
  font-size: 15px;
}
.action-title { flex: 1; min-width: 0; }
.action-title > span {
  color: var(--gb-text-tertiary, var(--id-text-muted));
  font-size: 11.5px;
}
.action-title strong {
  display: block;
  color: var(--gb-text-primary, var(--id-text-primary));
  font-size: 14.5px;
  font-weight: 600;
  letter-spacing: -0.01em;
  overflow-wrap: anywhere;
}
.tool-status[data-task-state]::before {
  content: '';
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 5px;
  border-radius: 50%;
  background: currentColor;
  vertical-align: 1px;
}
.task-action-body {
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
}
.task-action-body > p {
  margin: 10px 0;
  color: var(--gb-text-secondary, var(--id-text-secondary));
  font-size: 13.5px;
  line-height: 1.55;
}
.task-action-body > .tool-error { color: var(--gb-danger-text, var(--id-status-danger)); }
.task-action-body .step-progress { padding: 10px 0; }
.task-disclosures {
  display: flex;
  align-items: start;
  flex-wrap: wrap;
  column-gap: 18px;
  padding: 4px 0;
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-tertiary, var(--id-text-secondary));
}
.task-disclosures details { min-width: 0; }
.task-disclosures details[open] { flex-basis: 100%; }
.task-disclosures .tool-details > summary,
.task-instruction > summary {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 32px;
  padding: 0;
  cursor: pointer;
  list-style: none;
  font-size: 12px;
  font-weight: 500;
}
.task-disclosures .tool-details > summary:hover,
.task-instruction > summary:hover {
  background: transparent;
  color: var(--gb-text-primary, #1C1C1C);
}
.task-instruction > summary::-webkit-details-marker { display: none; }
.task-disclosures details > summary::before {
  content: '';
  width: 5px;
  height: 5px;
  border: solid currentColor;
  border-width: 1.5px 1.5px 0 0;
  transform: rotate(45deg);
  margin: 0 3px;
  transition: transform 140ms ease;
}
.task-disclosures details[open] > summary::before { transform: rotate(135deg); }
.task-disclosures .chevron { display: none; }
.task-instruction p {
  max-height: 300px;
  overflow: auto;
  padding: 9px 12px;
  margin: 0 0 6px;
  border-radius: 10px;
  background: var(--gb-bg-quaternary, rgba(28, 28, 28, 0.04));
  color: var(--gb-text-primary, var(--id-text-primary));
  font-size: 13px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.task-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 9px 0 11px;
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-quaternary, var(--id-text-muted));
  font-size: 11.5px;
}
.task-link {
  margin-left: auto;
  height: 30px;
  padding: 0 12px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  border: 0;
  color: var(--gb-text-primary, #1C1C1C);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  transition: background-color 140ms ease;
}
.task-link:hover {
  background: var(--gb-bg-secondary-hover, rgba(28, 28, 28, 0.11));
}
@media (max-width: 480px) {
  .task-action { padding: 0 12px; border-radius: 16px; }
  .task-action-header { gap: 8px; }
}
button:focus-visible,
summary:focus-visible {
  outline: 2px solid var(--gb-focus-ring, var(--id-accent-primary));
  outline-offset: -2px;
}
</style>
