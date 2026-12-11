<script setup lang="ts">
import { computed } from 'vue';
import type { ReportedProgress } from '../api/tasks';
import { t } from '../i18n';
import { clockTime } from '../utils/session-presentation';

const props = defineProps<{ progress: ReportedProgress; previous?: boolean; inCard?: boolean; hasResultPreview?: boolean; submitted?: boolean }>();
const labels = computed(() => ({
  pending: t('tasks.steps.status.pending'),
  in_progress: t('tasks.steps.status.inProgress'),
  done: t('common.state.completed'),
  skipped: t('tasks.steps.status.skipped'),
}));
const completed = computed(() => props.progress.steps.filter(step => step.status === 'done').length);
const activeSteps = computed(() => props.progress.steps.filter(step => step.status === 'in_progress'));
const summaryStep = computed(() => activeSteps.value.length === 1 ? activeSteps.value[0]?.id : null);
</script>

<template>
  <section class="step-progress" :class="{submitted}" :aria-label="submitted ? t('tasks.steps.heading.submitted') : previous ? t('tasks.steps.heading.previous') : t('tasks.shared.currentProgress')">
    <header class="step-heading">
      <strong>{{ submitted ? t('tasks.steps.heading.submitted') : progress.steps.length ? t('tasks.steps.heading.steps') : previous ? t('tasks.steps.heading.previous') : t('tasks.shared.currentProgress') }}</strong>
      <span v-if="progress.steps.length">{{ t(submitted ? 'tasks.steps.count.submitted' : 'tasks.steps.count.default', { completed, total: progress.steps.length }) }}</span>
    </header>
    <p v-if="progress.summary && (!submitted || completed === progress.steps.length) && !summaryStep && !(hasResultPreview && progress.steps.length)" class="summary">{{ progress.summary }}</p>
    <ol v-if="progress.steps.length" class="timeline">
      <li v-for="step in progress.steps" :key="step.id" :class="step.status">
        <span class="marker" aria-hidden="true">{{ step.status === 'done' ? '✓' : step.status === 'skipped' ? '−' : '' }}</span>
        <div class="step-copy">
          <span class="step-label">{{ step.label }}</span>
          <small :class="{ 'visually-hidden': step.status !== 'skipped' && !(submitted && step.status !== 'done') }">{{ submitted && (step.status === 'pending' || step.status === 'in_progress') ? t('tasks.steps.status.unreported') : labels[step.status] }}</small>
          <p v-if="!submitted && summaryStep === step.id && progress.summary && progress.summary !== step.label">{{ progress.summary }}</p>
          <div v-if="progress.metric?.step_id === step.id" class="metric">
            <progress :value="progress.metric.done" :max="progress.metric.total" :aria-label="t('tasks.steps.metricAria', { label: step.label })" />
            <span>{{ progress.metric.done }} / {{ progress.metric.total }} {{ progress.metric.unit }}</span>
          </div>
        </div>
      </li>
    </ol>
    <time v-if="!inCard" :datetime="progress.occurred_at">{{ t('tasks.steps.updatedAt', { time: clockTime(progress.occurred_at) }) }}</time>
  </section>
</template>

<style scoped>
.step-progress { min-width: 0; padding: 12px 16px; color: var(--gb-text-primary, var(--id-text-primary)); }
.step-heading, .metric { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.step-heading strong { font-size: 13px; font-weight: 600; }
.step-heading span, time, small, .metric span { color: var(--gb-text-tertiary, var(--id-text-muted)); font-size: 11.5px; font-variant-numeric: tabular-nums; }
p { margin: 3px 0 0; color: var(--gb-text-secondary, var(--id-text-secondary)); font-size: 12.5px; line-height: 1.55; overflow-wrap: anywhere; }
.summary { margin-top: 6px; }
.timeline { margin: 8px 0 0; padding: 0; list-style: none; }
.timeline li { position: relative; display: grid; grid-template-columns: 16px minmax(0,1fr); gap: 9px; padding: 7px 9px; border-radius: 10px; }
.timeline li:not(:last-child)::after { content: ''; position: absolute; left: 16px; top: 24px; bottom: -8px; width: 1px; background: var(--gb-border-tertiary, rgba(28, 28, 28, 0.08)); }
.marker { z-index: 1; box-sizing: border-box; width: 15px; height: 15px; margin-top: 2px; display: grid; place-items: center; border: 1.5px solid var(--gb-border-primary, rgba(28, 28, 28, 0.22)); border-radius: 50%; background: var(--gb-bg-elevated, #FFFFFF); font: bold 10px/1 sans-serif; }
.done .marker { color: white; border-color: var(--gb-success, #10AB61); background: var(--gb-success, #10AB61); }
.in_progress { background: var(--gb-accent-soft, rgba(30, 134, 252, 0.09)); }
.in_progress .marker { border: 3px solid var(--gb-accent, #1680F3); }
.in_progress .step-label { color: var(--gb-accent-text, #0B6DD3); font-weight: 600; }
.pending, .skipped { color: var(--gb-text-tertiary, var(--id-text-muted)); }
.submitted .in_progress { background: transparent; }
.submitted .in_progress .marker { border: 1px solid var(--gb-border-primary, rgba(28, 28, 28, 0.22)); }
.submitted .in_progress .step-label { color: var(--gb-text-secondary, var(--id-text-secondary)); }
.step-label { font-size: 13px; line-height: 19px; overflow-wrap: anywhere; }
small { margin-left: 6px; }
.visually-hidden { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.metric { margin-top: 5px; flex-wrap: wrap; }
.metric progress { flex: 1; min-width: 24px; height: 5px; accent-color: var(--gb-accent, #1680F3); }
time { display: block; margin-top: 8px; }
</style>
