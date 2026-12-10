<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue';
import { NButton, NSelect } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { platformRequest, post } from '../api/platform';
import { xiaohongshuPath, type XiaohongshuAccountSelection, type XiaohongshuBinding } from '../api/capabilities';
import { t } from '../i18n';

const props = defineProps<{ workspaceId: string; employeeId: string; disabled?: boolean; accounts: XiaohongshuBinding[] }>();
const selected = defineModel<XiaohongshuAccountSelection[]>({ required: true });
const drafts = ref<XiaohongshuBinding[]>([]);
const emit = defineEmits<{ 'scan-pending': [pending: boolean] }>();
type Phase = 'idle' | 'preparing' | 'waiting_scan' | 'verifying_account' | 'ready' | 'verification_timeout' | 'expired';
type ScanStatus = XiaohongshuBinding & {phase: Exclude<Phase, 'idle' | 'preparing' | 'expired'>};
const phase = ref<Phase>('idle');
const draftId = ref('');
const pending = computed(() => ['preparing', 'waiting_scan', 'verifying_account', 'verification_timeout'].includes(phase.value));
const secondsLeft = ref(0);
let countdownEnd = 0;
let countdownTimer: ReturnType<typeof setInterval> | undefined;
function tickCountdown() {
  secondsLeft.value = Math.max(0, Math.ceil((countdownEnd - Date.now()) / 1000));
  if (!secondsLeft.value) clearInterval(countdownTimer);
}
function setPhase(value: Phase) {
  const timed = value === 'preparing' || value === 'verifying_account';
  const changed = phase.value !== value;
  if (changed) {
    clearInterval(countdownTimer);
    countdownEnd = timed ? Date.now() + 30_000 : 0;
  }
  tickCountdown();
  if (changed && timed && secondsLeft.value > 0) countdownTimer = setInterval(tickCountdown, 250);
  phase.value = value;
  emit('scan-pending', pending.value);
}
const error = ref('');
const maxAccounts = 10;
const qr = ref('');
let deadline = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
let attempt: AbortController | undefined;
const url = () => xiaohongshuPath(props.workspaceId, props.employeeId);
const key = (pick: XiaohongshuAccountSelection) => pick.binding_id || pick.draft_id || '';
const options = computed(() => [...props.accounts, ...drafts.value].map(a => ({
  value: a.id, label: a.account_name ? `${a.account_name} · ${a.account_id}` : a.account_id
})));
const setSelected = (values: string[]) => {
  if (values.length > maxAccounts) { error.value = t('channels.xhs.maxAccountsError'); return; }
  error.value = '';
  selected.value = values.map(value => {
    const draft = drafts.value.find(a => a.id === value);
    return draft ? {draft_id: draft.id, account_id: draft.account_id} : {binding_id: value};
  });
};

function stop() {
  attempt?.abort();
  clearTimeout(timer);
  draftId.value = '';
  qr.value = '';
  error.value = '';
  setPhase('idle');
}

async function poll(signal: AbortSignal, retry = false) {
  if (signal.aborted) return;
  const path = url() + '/scan' + (retry ? '/retry' : '') + '?draft_id=' + encodeURIComponent(draftId.value);
  try {
    const a = await platformRequest<ScanStatus>(path, {
      ...(retry ? post({}) : {}), signal: AbortSignal.any([signal, AbortSignal.timeout(8000)])
    });
    if (signal.aborted) return;
    if (a.phase === 'ready' && a.account_id) {
      qr.value = '';
      const existing = [...props.accounts, ...drafts.value].find(b => b.account_id === a.account_id);
      if (!existing) drafts.value = [...drafts.value, a];
      setSelected([...new Set([...selected.value.map(key), existing?.id || a.id])]);
      setPhase('ready');
      return;
    }
    if (a.phase === 'verifying_account' || a.phase === 'verification_timeout') {
      qr.value = '';
      setPhase(a.phase);
      if (a.phase === 'verification_timeout') return;
    } else if (phase.value === 'waiting_scan' && Date.now() >= deadline) {
      qr.value = '';
      setPhase('expired');
      return;
    }
  } catch (e) {
    if (signal.aborted) return;
    if (e instanceof D2ApiError && (e.code === 'xhs_scan_invalid' || e.status === 403)) {
      qr.value = '';
      setPhase(e.status === 403 ? 'idle' : 'expired');
      if (e.status === 403) error.value = e.message;
      return;
    }
    if (retry) {
      setPhase('verification_timeout');
      return;
    }
    if (phase.value === 'waiting_scan' && Date.now() >= deadline) {
      qr.value = '';
      setPhase('expired');
      return;
    }
  }
  timer = setTimeout(() => void poll(signal), 1500);
}

function retryVerification() {
  if (!attempt || phase.value !== 'verification_timeout') return;
  setPhase('verifying_account');
  void poll(attempt.signal, true);
}

function scan() {
  if (pending.value || props.disabled || selected.value.length >= maxAccounts) return;
  stop();
  attempt = new AbortController();
  setPhase('preparing');
  void requestScan(attempt.signal, Date.now() + 300_000);
}

async function requestScan(signal: AbortSignal, readyDeadline: number) {
  if (signal.aborted) return;
  try {
    const value = await platformRequest<{img?: string; is_logged_in?: boolean; expires_in_seconds: number; draft_id: string}>(url() + '/scan', {
      ...post({}), signal: AbortSignal.any([signal, AbortSignal.timeout(72000)])
    });
    if (signal.aborted) return;
    draftId.value = value.draft_id;
    qr.value = value.img || '';
    deadline = Date.now() + (value.expires_in_seconds || 20) * 1000;
    setPhase(value.is_logged_in ? 'verifying_account' : 'waiting_scan');
    void poll(signal);
  } catch (e) {
    if (signal.aborted) return;
    if (e instanceof D2ApiError && e.code === 'xhs_starting') {
      // Backend has not allocated a scan draft while the broker is cold.
      if (Date.now() < readyDeadline) {
        timer = setTimeout(() => void requestScan(signal, readyDeadline), 1500);
        return;
      }
      setPhase('idle');
      error.value = t('channels.xhs.startTimeout');
      return;
    }
    setPhase('idle');
    error.value = e instanceof Error ? e.message : t('channels.xhs.qrFetchFailed');
  }
}

onUnmounted(stop);
</script>

<template>
  <div class="resource-fieldset">
    <label>{{ t('channels.xhs.label') }}</label>
    <NSelect v-if="options.length" multiple filterable :virtual-scroll="false" :value="modelValue.map(key)" :options="options" :disabled="disabled || pending"
      :max-tag-count="4" :placeholder="t('channels.shared.selectExistingAccountPlaceholder')" @update:value="setSelected" />
    <NButton v-if="!pending" size="small" secondary :disabled="disabled || modelValue.length >= maxAccounts" @click="scan">
      {{ phase === 'expired' ? t('channels.xhs.refreshQr') : t('channels.xhs.scanAddAccount') }}
    </NButton>
    <div v-if="phase === 'preparing'" role="status">
      <p v-if="secondsLeft > 0">{{ t('channels.xhs.preparingCountdown', { seconds: secondsLeft }) }}</p>
      <p v-else>{{ t('channels.xhs.preparingWait') }}</p>
    </div>
    <div v-if="phase === 'waiting_scan' && qr">
      <p>{{ t('channels.xhs.scanPrompt') }}</p>
      <img :src="qr" width="168" height="168" :alt="t('channels.xhs.qrAlt')" />
    </div>
    <p v-if="phase === 'verifying_account'" role="status">{{ secondsLeft > 0 ? t('channels.xhs.verifyingCountdown', { seconds: secondsLeft }) : t('channels.xhs.verifying') }}</p>
    <p v-if="phase === 'verification_timeout'" role="status">{{ t('channels.xhs.verifyTimeout') }}</p>
    <p v-if="phase === 'expired'" role="status">{{ t('channels.xhs.expired') }}</p>
    <NButton v-if="phase === 'verification_timeout'" size="small" secondary :disabled="disabled" @click="retryVerification">{{ t('channels.xhs.retryVerify') }}</NButton>
    <NButton v-if="pending" size="small" quaternary :disabled="disabled" @click="stop">{{ t('channels.xhs.cancelBinding') }}</NButton>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="modelValue.some(a => a.draft_id)" class="resource-hint-sm">{{ t('channels.xhs.draftHint') }}</p>
  </div>
</template>
