<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NInput, NSelect, NTag } from 'naive-ui';
import { platformRequest, post } from '../../api/platform';
import { t } from '../../i18n';

const props = defineProps<{ workspace: string; employeeId: string }>();
type Item = { id: string; version: string; provider: string; status: string; error_code?: string; can_retry: boolean; can_reassign: boolean };
type Recipient = { id?: string; name?: string; ref: { provider: string } };
type Recovery = { items: Item[]; recipients: Recipient[] };
const data = ref<Recovery>({ items: [], recipients: [] });
const target = ref<Item>();
const reason = ref('');
const recipientId = ref<string | null>(null);
const action = ref<'retry' | 'reassign'>('retry');
const busy = ref(false);
const opened = ref(false);
const error = ref('');
const status = ref('');
let controller = new AbortController();
const endpoint = computed(() =>
  '/workspaces/' + encodeURIComponent(props.workspace) + '/agents/' + encodeURIComponent(props.employeeId) + '/human-recovery');
const names = computed<Record<string, string>>(() => ({
  web: t('common.channel.web'),
  feishu: t('common.channel.feishu'),
  dingtalk: t('common.channel.dingtalk'),
  wecom: t('workforce.utils.platformWecomShort'),
}));
const states = computed<Record<string, string>>(() => ({
  unknown: t('workforce.human.recovery.stateUnknown'),
  failed: t('workforce.human.recovery.stateFailed'),
  sent: t('workforce.human.recovery.stateSent'),
  sending: t('workforce.human.recovery.stateSending'),
  accepted: t('workforce.human.recovery.stateAccepted'),
  cancelled: t('workforce.human.recovery.stateCancelled'),
  leased: t('workforce.human.recovery.stateWaiting'),
  pending: t('workforce.human.recovery.stateWaiting'),
  not_sent: t('workforce.human.recovery.stateNotSent'),
  web_inbox: t('workforce.human.recovery.stateWebInbox'),
  blocked: t('workforce.human.recovery.stateBlocked'),
}));
const options = computed(() => data.value.recipients.flatMap(r =>
  r.id ? [{ value: r.id, label: (r.name || t('workforce.human.defaultRecipientLabel')) + ' · ' + (names.value[r.ref.provider] || r.ref.provider) }] : []));
async function load() {
  const { signal } = controller;
  busy.value = true;
  error.value = '';
  try {
    const result = await platformRequest<Recovery>(endpoint.value, { signal });
    if (!signal.aborted) data.value = result;
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : t('workforce.human.recovery.loadFailed');
  } finally {
    if (!signal.aborted) busy.value = false;
  }
}
function begin(item: Item, operation: 'retry' | 'reassign') {
  target.value = item;
  action.value = operation;
  reason.value = '';
  recipientId.value = null;
  status.value = '';
}
async function submit() {
  const item = target.value;
  if (busy.value || !item || !reason.value.trim() || action.value === 'reassign' && !recipientId.value) return;
  const { signal } = controller;
  busy.value = true;
  try {
    await platformRequest(endpoint.value + '/' + encodeURIComponent(item.id), {
      ...post({ version: item.version, action: action.value, reason: reason.value.trim(),
        ...(action.value === 'reassign' ? { recipient_id: recipientId.value } : {}) }), signal,
    });
    if (signal.aborted) return;
    target.value = undefined;
    status.value = t('workforce.human.recovery.submitted');
    await load();
  } catch (cause) {
    if (signal.aborted) return;
    target.value = undefined;
    await load();
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : t('workforce.human.recovery.submitFailed');
  } finally {
    if (!signal.aborted) busy.value = false;
  }
}
watch(() => [props.workspace, props.employeeId], () => {
  controller.abort();
  controller = new AbortController();
  data.value = { items: [], recipients: [] };
  busy.value = false;
  opened.value = false;
  target.value = undefined;
  error.value = '';
  status.value = '';
});
onUnmounted(() => controller.abort());
</script>

<template>
  <section class="recovery">
    <h5>{{ t('workforce.human.recovery.title') }}</h5>
    <p>{{ t('workforce.human.recovery.desc') }}</p>
    <NButton size="small" :loading="busy" @click="opened = true; load()">{{ opened ? t('workforce.human.recovery.refreshStatus') : t('workforce.human.recovery.viewStatus') }}</NButton>
    <NAlert v-if="status" type="success" role="status">{{ status }}</NAlert>
    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <p v-if="opened && !busy && !data.items.length && !error">{{ t('workforce.human.recovery.empty') }}</p>
    <article v-for="item in data.items" :key="item.id" class="recovery-row">
      <span>{{ names[item.provider] || item.provider }} · {{ item.id }} · v{{ item.version }}</span>
      <NTag size="small" :title="item.error_code">{{ states[item.status] || item.status }}</NTag>
      <NButton v-if="item.can_retry" size="small" :disabled="busy" @click="begin(item, 'retry')">{{ t('workforce.human.recovery.retryNotify') }}</NButton>
      <NButton v-if="item.can_reassign" size="small" :disabled="busy" @click="begin(item, 'reassign')">{{ t('workforce.human.recovery.reassign') }}</NButton>
    </article>
    <div v-if="target" class="recovery-form-card">
      <h6>{{ action === 'retry' ? t('workforce.human.recovery.retryNotify') : t('workforce.human.recovery.reassignTitle') }}</h6>
      <NSelect v-if="action === 'reassign'" v-model:value="recipientId" :options="options" :placeholder="t('workforce.human.recovery.selectRecipientPlaceholder')" />
      <NInput v-model:value="reason" type="textarea" maxlength="1000" :placeholder="t('workforce.human.recovery.reasonPlaceholder')" :aria-label="t('workforce.human.recovery.reasonAria')" />
      <div class="recovery-row">
        <NButton :disabled="busy" @click="target = undefined">{{ t('common.action.cancel') }}</NButton>
        <NButton type="primary" :disabled="busy || !reason.trim() || action === 'reassign' && !recipientId" @click="submit">{{ t('workforce.human.recovery.confirmSubmit') }}</NButton>
      </div>
    </div>
  </section>
</template>

<style scoped>
.recovery { display: grid; justify-items: start; gap: 10px; padding: 12px 0; }
.recovery :deep(.n-alert) { width: 100%; box-sizing: border-box; }
.recovery-form-card { width: 100%; box-sizing: border-box; display: grid; gap: 10px; padding: 12px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); }
h5, h6, p { margin: 0; }
.recovery > p { color: var(--id-text-muted); }
.recovery-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; overflow-wrap: anywhere; }
</style>
