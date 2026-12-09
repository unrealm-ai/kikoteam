<script setup lang="ts">
import { copyText } from '../utils/clipboard';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NQrCode } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { dingTalkSetupApi, dingTalkVerificationURL, type DingTalkSetupStatus } from '../api/dingtalk-setup';
import { t } from '../i18n';

const props = defineProps<{ workspace: string; employeeId: string; identity: string; employeeName?: string; configured: boolean; autoCreate?: boolean; disabled: boolean }>();
const emit = defineEmits<{ revoked: []; changed: [state: string]; busy: [value: boolean] }>();
const data = ref<DingTalkSetupStatus | null>(null), loading = ref(false), polling = ref(false), error = ref(''), denied = ref(false), now = ref(Date.now());
const uncertain = ref(false), copyNotice = ref('');
let generation = 0, controller = new AbortController(), createKey = '';
const registration = computed(() => data.value?.registration);
const expired = computed(() => !!registration.value && Date.parse(registration.value.expires_at) <= now.value);
const active = computed(() => !!registration.value && !['consumed', 'cancelled', 'expired', 'failed'].includes(registration.value.state));
const url = computed(() => !expired.value && registration.value?.state === 'awaiting_confirmation' ? dingTalkVerificationURL(registration.value.verification_url) : null);
const labels = computed<Record<string, string>>(() => ({
  starting: t('channels.shared.preparingAuth'),
  awaiting_confirmation: t('channels.dingtalkReg.state.awaitingConfirmation'),
  polling: t('channels.dingtalkReg.state.polling'),
  ready: t('channels.dingtalkReg.state.ready'),
  consumed: t('channels.shared.credentialsSaved'),
  failed: t('channels.shared.registrationFailed'),
  expired: t('channels.shared.authExpired'),
  cancelled: t('common.state.cancelled'),
  interrupted: t('channels.dingtalkReg.state.interrupted'),
}));
function reset() { uncertain.value = false; copyNotice.value = ''; ++generation; controller.abort(); controller = new AbortController(); data.value = null; loading.value = false; polling.value = false; error.value = ''; denied.value = false; createKey = ''; emit('busy', false); }
watch(() => [props.workspace, props.employeeId, props.identity], reset);
watch(() => props.disabled, v => { if (v) reset(); });
async function copyName() {
  const current = generation;
  try { await copyText(props.employeeName || ''); if (current === generation) copyNotice.value = t('channels.dingtalkReg.nameCopied'); }
  catch { if (current === generation) copyNotice.value = t('channels.dingtalkReg.nameCopyFailed'); }
}
// Persist only an attempt marker, never credentials. A lost confirm response must
// not cause another automatic write after switching tabs or reloading the page.
function claimAutomaticConfirmation(id: string): boolean {
  try {
    const key = `kiko:dingtalk-confirm:${props.workspace}:${props.employeeId}:${id}`;
    if (window.sessionStorage.getItem(key)) return false;
    window.sessionStorage.setItem(key, 'attempted');
    return true;
  } catch { return false; } // Storage unavailable: keep the explicit save fallback.
}
async function recoverConfirm() {
  const current = generation, id = registration.value?.id;
  await run('get');
  if (current === generation && id && registration.value?.id === id && registration.value.state === 'ready' && !error.value && !expired.value && !props.configured) await run('confirm');
}
async function run(action: 'get' | 'create' | 'poll' | 'confirm' | 'cancel') {
  if (props.disabled || loading.value || denied.value || (action === 'create' && props.configured)) return;
  const g = generation; loading.value = true; emit('busy', true); error.value = ''; polling.value = false;
  try {
    let result: DingTalkSetupStatus;
    if (action === 'get') result = await dingTalkSetupApi.get(props.workspace, props.employeeId, controller.signal);
    else if (action === 'create') { createKey ||= crypto.randomUUID(); result = await dingTalkSetupApi.create(props.workspace, props.employeeId, createKey, controller.signal); }
    else { if (!registration.value) return; result = await dingTalkSetupApi.action(props.workspace, props.employeeId, registration.value.id, action, controller.signal); }
    if (g !== generation) return;
    const wasSaved = registration.value?.credential_saved;
    data.value = result;
    if (result.registration?.credential_saved && !wasSaved) emit('changed', result.registration.state);
    if (action === 'confirm') uncertain.value = false;
    polling.value = result.registration?.state === 'awaiting_confirmation' && !expired.value;
    if (result.registration && ['consumed', 'cancelled', 'expired', 'failed'].includes(result.registration.state)) createKey = '';
  } catch (e) {
    if (g !== generation) return;
    error.value = e instanceof Error ? e.message : t('channels.dingtalkReg.requestFailed');
    if (action !== 'get') uncertain.value = true;
    if (action !== 'get') error.value += t('channels.dingtalkReg.uncertainSuffix');
    if (e instanceof D2ApiError && [401, 403].includes(e.status)) { denied.value = true; data.value = null; emit('revoked'); }
  } finally { if (g === generation) { loading.value = false; emit('busy', false); } }
  if (g === generation && action !== 'confirm' && action !== 'cancel' && !props.disabled && !props.configured && !denied.value && !error.value && !uncertain.value && !expired.value && registration.value?.state === 'ready' && claimAutomaticConfirmation(registration.value.id)) await run('confirm');
}
// Restore before creating; failed or uncertain attempts require an explicit action.
onMounted(async () => {
  if (props.configured || props.disabled) return;
  const g = generation;
  await run('get');
  if (g === generation && !props.configured && !props.disabled && props.autoCreate !== false && data.value?.registration === null && !error.value) await run('create');
});
const timer = setInterval(() => { now.value = Date.now(); if (polling.value && !expired.value && !loading.value && !props.disabled && registration.value && Date.parse(registration.value.next_poll_at) <= now.value) void run('poll'); }, 1000);
onUnmounted(() => { reset(); clearInterval(timer); });
</script>

<template>
  <section class="registration ch-section" :aria-label="t('channels.dingtalkReg.title')">
    <div>
      <h3 class="cs-title">{{ t('channels.dingtalkReg.title') }}</h3>
      <p class="cs-sub">{{ t('channels.dingtalkReg.subtitle') }}</p>
    </div>

    <p v-if="employeeName" class="field-note">{{ t('channels.dingtalkReg.employeeNameLabel', { name: employeeName }) }} <NButton size="tiny" text @click="copyName">{{ t('channels.shared.copyName') }}</NButton>{{ t('channels.dingtalkReg.employeeNameSuffix') }}<span role="status">{{ copyNotice }}</span></p>
    <div class="actions">
      <NButton size="small" secondary :disabled="disabled || loading || denied" @click="run('get')">{{ t('channels.dingtalkReg.readStatus') }}</NButton>
      <NButton v-if="!configured" size="small" type="primary" :disabled="disabled || loading || denied || active || !!registration?.credential_saved" @click="run('create')">{{ t('channels.dingtalkReg.createApp') }}</NButton>
    </div>

    <p v-if="disabled" class="field-note text-warning">{{ t('channels.dingtalkReg.saveOrDiscardFirst') }}</p>
    <p v-if="loading" role="status" class="field-note">{{ t('channels.dingtalkReg.loading') }}</p>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <p v-if="data && !registration" class="field-note">{{ t('channels.dingtalkReg.noRecord') }}</p>

    <template v-if="registration">
      <div class="reg-state-bar">
        <span class="wf-status-pill" :class="registration.state === 'consumed' ? 'is-success' : ['failed', 'expired', 'interrupted'].includes(registration.state) ? 'is-danger' : 'is-info'">
          <span class="wf-status-dot" />
          <strong>{{ labels[registration.state] || registration.state }}</strong>
        </span>
        <span v-if="registration.app_id" class="app-id-pill">{{ t('channels.shared.appIdPill', { id: registration.app_id }) }}</span>
      </div>

      <div v-if="url" class="qr">
        <NQrCode :value="url" type="svg" :size="180" />
        <a :href="url" target="_blank" rel="noopener noreferrer" class="qr-auth-link">{{ t('channels.dingtalkReg.openAuthPage') }}</a>
        <small class="field-note">{{ t('channels.shared.expiresAt', { time: registration.expires_at }) }}</small>
      </div>
      <NAlert v-else-if="registration.state === 'awaiting_confirmation'" type="warning">{{ t('channels.dingtalkReg.linkBlocked') }}</NAlert>
      <NAlert v-if="registration.state === 'interrupted'" type="warning">{{ t('channels.dingtalkReg.interruptedNote') }}</NAlert>
      <p v-if="registration.retry_status && registration.state === 'awaiting_confirmation'" class="field-note">
        {{ t('channels.dingtalkReg.retryStatus', { status: registration.retry_status }) }}
      </p>
      <p v-if="registration.error_code" class="field-note" style="color: var(--id-status-danger);">{{ t('channels.shared.registrationError', { code: registration.error_code }) }}</p>
      <NAlert v-if="registration.credential_saved" type="info">
        {{ t('channels.dingtalkReg.savedNotice') }}
      </NAlert>

      <div class="actions">
        <NButton v-if="registration.state === 'ready' && !expired" size="small" type="primary" :disabled="disabled || loading || denied || configured" @click="recoverConfirm">{{ t('channels.dingtalkReg.recoverConfirm') }}</NButton>
        <NButton v-if="active" size="small" :disabled="disabled || loading || denied" @click="run('cancel')">{{ t('channels.dingtalkReg.cancel') }}</NButton>
      </div>
    </template>
  </section>
</template>

<style scoped>
@import '../components/workforce/workforce-shared.css';

.actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.reg-state-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.app-id-pill {
  font-family: var(--id-font-mono);
  font-size: 12px;
  color: var(--id-text-secondary);
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  padding: 2px 8px;
  border-radius: var(--id-radius-sm);
}

.qr {
  display: flex;
  align-items: center;
  flex-direction: column;
  gap: 10px;
  padding: 16px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
}

.qr-auth-link {
  color: var(--id-accent-primary);
  font-size: 13px;
  font-weight: 500;
  text-decoration: none;
}

.qr-auth-link:hover {
  text-decoration: underline;
}
</style>
