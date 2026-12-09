<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NEmpty, NForm, NFormItem, NInput, NInputNumber, NModal, NSelect, NSkeleton, NTag } from 'naive-ui';
import { scheduleRunReason, scheduleExecutionStatus } from './schedule-run-labels';
import { D2ApiError } from '../api/client';
import { chatSchedulesApi, type ChatScheduleFrequency, type ChatScheduleRule, type ManagedChatSchedule } from '../api/chat-schedules';
import { useI18n, type MessageKey } from '../i18n';

const { formatDateTime, listSeparator, t } = useI18n();
const props = defineProps<{ workspace: string; employeeId: string }>();
const items = ref<ManagedChatSchedule[]>([]);
const loading = ref(false), busy = ref(false);
const errorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const editorErrorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const error = computed(() => !errorState.value ? '' : 'key' in errorState.value ? t(errorState.value.key) : errorState.value.raw);
const editorError = computed(() => !editorErrorState.value ? '' : 'key' in editorErrorState.value ? t(editorErrorState.value.key) : editorErrorState.value.raw);
const editing = ref<ManagedChatSchedule>();
const frequency = ref<ChatScheduleFrequency>('daily');
const timezone = ref('Asia/Shanghai'), at = ref(''), times = ref('09:00'), days = ref('');
const interval = ref(1), minute = ref(0);
let controller = new AbortController();
const typeKeys: Record<ChatScheduleFrequency, MessageKey> = {
  once: 'chat.schedule.frequency.once',
  hourly: 'chat.schedule.frequency.hourly',
  daily: 'chat.schedule.frequency.daily',
  weekly: 'chat.schedule.frequency.weekly',
  monthly: 'chat.schedule.frequency.monthly',
};
const statusKeys: Record<ManagedChatSchedule['status'], MessageKey> = {
  active: 'common.state.enabled',
  paused: 'common.state.disabled',
  completed: 'chat.schedule.status.completed',
  canceled: 'common.state.cancelled',
};
const providerKeys: Record<string, MessageKey> = {
  web: 'common.channel.web',
  feishu: 'common.channel.feishu',
  dingtalk: 'common.channel.dingtalk',
  wecom: 'chat.schedule.channel.wecom',
};
const options = computed(() =>
  (Object.entries(typeKeys) as [ChatScheduleFrequency, MessageKey][]).map(([value, key]) => ({ value, label: t(key) }))
);
const weekdayKeys: readonly MessageKey[] = [
  'chat.schedule.weekday.mon',
  'chat.schedule.weekday.tue',
  'chat.schedule.weekday.wed',
  'chat.schedule.weekday.thu',
  'chat.schedule.weekday.fri',
  'chat.schedule.weekday.sat',
  'chat.schedule.weekday.sun',
];
function source(row: ManagedChatSchedule) {
  const providerKey = providerKeys[row.channel];
  return [
    providerKey ? t(providerKey) : row.channel,
    row.chat_type === 'group' ? t('chat.schedule.chatType.group') : t('chat.schedule.chatType.direct'),
    row.source_label,
  ].filter(Boolean).join(' · ');
}
function timeText(ts: string | undefined, tz = 'Asia/Shanghai') {
  return ts
    ? formatDateTime(ts, { timeZone: tz, dateStyle: 'medium', timeStyle: 'short', hour12: false }, t('common.state.none'))
    : t('common.state.none');
}
function ruleText(rule: ChatScheduleRule) {
  if (rule.frequency === 'once') return t('chat.schedule.rule.once', { time: timeText(rule.at, rule.timezone) });
  if (rule.frequency === 'hourly') {
    const hours = rule.interval || 1;
    return hours > 1
      ? t('chat.schedule.rule.everyHours', { interval: hours })
      : t('chat.schedule.rule.hourlyAtMinute', { minute: rule.minute ?? 0 });
  }
  const sep = listSeparator();
  const marks = rule.frequency === 'weekly'
    ? rule.weekdays?.map(d => { const k = weekdayKeys[d - 1]; return k ? t(k) : ''; }).join(sep)
    : rule.frequency === 'monthly'
      ? rule.month_days?.map(d => d === -1 ? t('chat.schedule.rule.lastDay') : t('chat.schedule.rule.monthDay', { day: d })).join(sep)
      : '';
  return [t(typeKeys[rule.frequency]), marks, rule.times?.join(sep)].filter(Boolean).join(' · ');
}
async function refresh() {
  controller.abort();
  controller = new AbortController();
  const req = controller;
  errorState.value = null; loading.value = true; busy.value = false; editing.value = undefined;
  try {
    const result = await chatSchedulesApi.list(props.workspace, props.employeeId, req.signal);
    if (!req.signal.aborted) items.value = result.items;
  } catch (e) {
    if (!req.signal.aborted) { items.value = []; errorState.value = e instanceof Error ? { raw: e.message } : { key: 'chat.schedule.error.loadFailed' }; }
  } finally {
    if (!req.signal.aborted) loading.value = false;
  }
}
function open(row: ManagedChatSchedule) {
  const r = row.schedule;
  frequency.value = r.frequency; timezone.value = r.timezone || 'Asia/Shanghai';
  at.value = r.at || ''; times.value = r.times?.join(', ') || '09:00';
  days.value = (r.frequency === 'weekly' ? r.weekdays : r.month_days)?.join(', ') || '';
  interval.value = r.interval || 1; minute.value = r.minute || 0;
  editorErrorState.value = null; editing.value = row;
}
function tokens(value: string) {
  return value.split(/[,，、\s]+/).filter(Boolean);
}
function buildRule(): ChatScheduleRule {
  const r: ChatScheduleRule = { frequency: frequency.value, timezone: timezone.value.trim() || 'Asia/Shanghai' };
  if (r.frequency === 'once') r.at = at.value.trim();
  else if (r.frequency === 'hourly') {
    if (interval.value > 1) r.interval = interval.value;
    else r.minute = minute.value;
  } else {
    r.times = tokens(times.value);
    if (r.frequency === 'weekly') r.weekdays = tokens(days.value).map(Number);
    if (r.frequency === 'monthly') r.month_days = tokens(days.value).map(Number);
  }
  return r;
}
async function patch(row: ManagedChatSchedule, change: { schedule?: ChatScheduleRule; enabled?: boolean }) {
  if (busy.value) return;
  busy.value = true; editorErrorState.value = null; errorState.value = null;
  const req = controller;
  try {
    const result = await chatSchedulesApi.patch(props.workspace, props.employeeId, row, change, req.signal);
    if (!req.signal.aborted) {
      items.value = items.value.map(v => v.schedule_id === result.schedule_id ? result : v);
      editing.value = undefined;
    }
  } catch (e) {
    if (!req.signal.aborted) {
      const msg: { key: MessageKey } | { raw: string } = e instanceof Error ? { raw: e.message } : { key: 'chat.schedule.error.saveFailed' };
      if (e instanceof D2ApiError && [401,403,404].includes(e.status)) {
        items.value = []; editing.value = undefined; errorState.value = msg;
      } else if (editing.value) editorErrorState.value = msg;
      else errorState.value = msg;
    }
  } finally {
    if (!req.signal.aborted) busy.value = false;
  }
}
watch(() => [props.workspace, props.employeeId], () => { items.value = []; void refresh(); }, { immediate: true });
onUnmounted(() => controller.abort());
</script>

<template>
  <div class="chat-schedule-list">
    <div class="schedule-heading">
      <span>{{ t('chat.schedule.intro') }}</span>
      <NButton size="small" secondary :disabled="busy || loading" @click="refresh">{{ t('common.action.refresh') }}</NButton>
    </div>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NSkeleton v-if="loading" text :repeat="3" />
    <NEmpty v-else-if="!items.length && !error" :description="t('chat.schedule.empty')" />
    <NCard v-for="row in items" v-else :key="row.schedule_id" size="small" :title="row.title || row.instruction.slice(0, 38)">
      <template #header-extra><NTag size="small" :type="row.status === 'active' ? 'success' : 'default'">{{ t(statusKeys[row.status]) }}</NTag></template>
      <div class="schedule-heading">
        <div class="schedule-meta">
          <strong>{{ source(row) }}</strong>
          <span>{{ ruleText(row.schedule) }} · {{ row.schedule.timezone || 'Asia/Shanghai' }}</span>
          <span>{{ t('chat.schedule.nextRun', { time: timeText(row.next_due, row.schedule.timezone) }) }}</span>
        </div>
        <div v-if="row.status === 'active' || row.status === 'paused'" class="schedule-actions">
          <NButton size="small" secondary :disabled="busy" @click="open(row)">{{ t('chat.schedule.action.editTime') }}</NButton>
          <NButton size="small" secondary :disabled="busy" @click="patch(row, { enabled: row.status === 'paused' })">{{ row.status === 'paused' ? t('common.action.enable') : t('common.action.disable') }}</NButton>
        </div>
      </div>
      <details class="schedule-instruction"><summary>{{ t('chat.schedule.instruction.summary') }}</summary><p>{{ row.instruction }}</p></details>
      <details class="schedule-instruction">
        <summary>{{ t('chat.schedule.recentRuns.summary') }}</summary>
        <p v-if="!row.recent_runs?.length">{{ t('chat.schedule.recentRuns.empty') }}</p>
        <ol v-else>
          <li v-for="run in row.recent_runs" :key="run.due">
            {{ timeText(run.due, row.schedule.timezone) }} · {{ run.status === 'accepted' ? t('chat.schedule.recentRuns.accepted') : t('chat.schedule.recentRuns.skipped') }}
            <template v-if="run.reason"> · {{ scheduleRunReason(run.reason) }}</template>
            <template v-if="run.execution_status"> · {{ scheduleExecutionStatus(run.execution_status) }}</template>
            <small v-if="run.task_id"> · {{ t('chat.schedule.recentRuns.taskId', { id: run.task_id }) }}</small>
          </li>
        </ol>
      </details>
    </NCard>
    <NModal :show="!!editing" preset="card" :title="t('chat.schedule.modal.title')" style="width: min(480px, 92vw)" :mask-closable="!busy" :closable="!busy" @update:show="v => { if (!v && !busy) editing = undefined }">
      <NAlert v-if="editorError" type="error">{{ editorError }}</NAlert>
      <NForm label-placement="top" :disabled="busy">
        <NFormItem :label="t('chat.schedule.modal.frequency')"><NSelect v-model:value="frequency" :options="options" /></NFormItem>
        <NFormItem :label="t('chat.schedule.modal.timezone')"><NInput v-model:value="timezone" placeholder="Asia/Shanghai" /></NFormItem>
        <NFormItem v-if="frequency === 'once'" :label="t('chat.schedule.modal.onceAt')"><NInput v-model:value="at" placeholder="2026-12-01T09:00:00+08:00" /></NFormItem>
        <template v-else-if="frequency === 'hourly'">
          <NFormItem :label="t('chat.schedule.modal.intervalHours')"><NInputNumber v-model:value="interval" :min="1" :max="168" /></NFormItem>
          <NFormItem v-if="interval <= 1" :label="t('chat.schedule.modal.hourlyMinute')"><NInputNumber v-model:value="minute" :min="0" :max="59" /></NFormItem>
        </template>
        <template v-else>
          <NFormItem :label="t('chat.schedule.modal.times')"><NInput v-model:value="times" placeholder="09:00, 18:00" /></NFormItem>
          <NFormItem v-if="frequency === 'weekly'" :label="t('chat.schedule.modal.weekdays')"><NInput v-model:value="days" placeholder="1, 3, 5" /></NFormItem>
          <NFormItem v-if="frequency === 'monthly'" :label="t('chat.schedule.modal.monthDays')"><NInput v-model:value="days" placeholder="1, 15, -1" /></NFormItem>
        </template>
      </NForm>
      <template #footer>
        <div class="schedule-actions">
          <NButton :disabled="busy" @click="editing = undefined">{{ t('common.action.cancel') }}</NButton>
          <NButton type="primary" :loading="busy" @click="editing && patch(editing, { schedule: buildRule() })">{{ t('common.action.save') }}</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.chat-schedule-list, .schedule-meta { display: grid; gap: 8px; }
.schedule-heading { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.schedule-meta, .schedule-heading > span { color: var(--id-text-secondary); }
.schedule-actions { display: flex; gap: 8px; justify-content: flex-end; flex-wrap: wrap; }
.schedule-instruction { margin-top: 10px; }
.schedule-instruction p { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
