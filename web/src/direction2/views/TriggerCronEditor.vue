<script setup lang="ts">
import { computed } from 'vue';
import { NInput, NInputNumber, NSelect } from 'naive-ui';
import { t } from '../i18n';
import { cronClock, describeCron, readBasicCron, writeBasicCron, type BasicCron, type CronMode } from './trigger-cron';

const props = defineProps<{ value: string; disabled?: boolean }>();
const emit = defineEmits<{ 'update:value': [string] }>();
const parsed = computed(() => readBasicCron(props.value));
const choices = computed(() => [
  { value: 'hourly', label: t('triggers.cron.mode.hourly') },
  { value: 'daily', label: t('triggers.cron.mode.daily') },
  { value: 'weekly', label: t('triggers.cron.mode.weekly') },
  { value: 'monthly', label: t('triggers.cron.mode.monthly') },
]);
const WEEKDAY_ORDER = [
  { value: 1, key: 'triggers.cron.weekday.1' },
  { value: 2, key: 'triggers.cron.weekday.2' },
  { value: 3, key: 'triggers.cron.weekday.3' },
  { value: 4, key: 'triggers.cron.weekday.4' },
  { value: 5, key: 'triggers.cron.weekday.5' },
  { value: 6, key: 'triggers.cron.weekday.6' },
  { value: 0, key: 'triggers.cron.weekday.0' },
] as const;
const weekdays = computed(() => WEEKDAY_ORDER.map(({ value, key }) => ({ value, label: t(key) })));
const dates = computed(() => Array.from({ length: 31 }, (_, i) => ({ value: i + 1, label: t('triggers.cron.dayOfMonth', { day: i + 1 }) })));
function setMode(mode: CronMode) {
  const current = parsed.value ?? {mode:'daily',hour:9,minute:0,days:[]};
  emit('update:value', writeBasicCron({...current, mode, days: mode === current.mode ? current.days : [1]}));
}
function update(patch: Partial<BasicCron>) {
  if (parsed.value) emit('update:value', writeBasicCron({...parsed.value, ...patch}));
}
function setDays(value: unknown) {
  if (Array.isArray(value) && value.length && value.every(v => typeof v === 'number')) update({days:value});
}
function setTime(event: Event) {
  const value = (event.target as HTMLInputElement).value;
  const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(value);
  if (match) update({hour:Number(match[1]),minute:Number(match[2])});
}
</script>

<template>
  <div class="cron-fields">
    <div class="cron-field">
      <span>{{ t('triggers.cron.repeatLabel') }}</span>
      <NSelect :aria-label="t('triggers.cron.repeatLabel')" :value="parsed?.mode ?? null" :disabled="disabled" :options="choices" :virtual-scroll="false"
        :placeholder="value ? t('triggers.cron.placeholderAdvanced') : t('triggers.cron.placeholderSelect')" @update:value="setMode" />
    </div>
    <div v-if="parsed?.mode === 'hourly'" class="cron-field">
      <span>{{ t('triggers.cron.minuteOfHour') }}</span>
      <NInputNumber :input-props="{ 'aria-label': t('triggers.cron.minuteOfHour') }" :value="parsed.minute" :disabled="disabled" :min="0" :max="59" :precision="0"
        @update:value="v => { if (v !== null) update({minute:v}) }" />
    </div>
    <div v-else-if="parsed" class="cron-field">
      <label for="trigger-cron-time">{{ t('triggers.cron.runTime') }}</label>
      <input id="trigger-cron-time" class="cron-time-input" type="time" step="60" :disabled="disabled"
        :value="cronClock(parsed)" @change="setTime" />
    </div>
    <div v-if="parsed?.mode === 'weekly'" class="cron-field">
      <span>{{ t('triggers.cron.selectWeekdays') }}</span>
      <NSelect multiple :aria-label="t('triggers.cron.selectWeekdays')" :value="parsed.days" :options="weekdays" :disabled="disabled" :virtual-scroll="false"
        @update:value="setDays" />
    </div>
    <div v-if="parsed?.mode === 'monthly'" class="cron-field">
      <span>{{ t('triggers.cron.selectDates') }}</span>
      <NSelect multiple :aria-label="t('triggers.cron.selectDates')" :value="parsed.days" :options="dates" :disabled="disabled" :virtual-scroll="false"
        @update:value="setDays" />
    </div>
    <p class="cron-meaning" aria-live="polite">{{ describeCron(value) }}</p>
    <details class="cron-advanced">
      <summary>{{ t('triggers.cron.advancedSummary') }}</summary>
      <div class="cron-field">
        <label for="trigger-cron-expression">{{ t('triggers.cron.expressionLabel') }}</label>
        <NInput :value="value" :disabled="disabled" :input-props="{ id: 'trigger-cron-expression' }" maxlength="200" placeholder="0 9 * * *" @update:value="v => emit('update:value',v)" />
      </div>
      <p>{{ t('triggers.cron.advancedNote') }}</p>
    </details>
  </div>
</template>

<style scoped>
.cron-fields, .cron-field { display: grid; gap: 6px; }
.cron-field { margin-bottom: 8px; }
.cron-time-input { width: 100%; min-height: 34px; padding: 4px 12px; border: 1px solid var(--id-border, #d9d9df); border-radius: 6px; background: transparent; color: inherit; }
.cron-meaning, .cron-advanced p { margin: 0; color: var(--id-text-secondary); }
.cron-advanced { padding: 8px 0; }
.cron-advanced summary { cursor: pointer; margin-bottom: 8px; }
</style>
