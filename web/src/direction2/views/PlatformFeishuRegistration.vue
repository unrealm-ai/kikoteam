<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { feishuSetupApi, feishuRegistrationFailure, feishuVerificationURL, type FeishuSetupStatus, type FeishuDiagnostics } from '../api/feishu-setup';
import FeishuRegistrationQr from '../components/FeishuRegistrationQr.vue';
import { t } from '../i18n';

const props = defineProps<{ workspace: string; employeeId: string; disabled: boolean; configured: boolean; autoCreate?: boolean; identity: string }>();
const emit = defineEmits<{ revoked: []; changed: [state: string]; busy: [value: boolean] }>();
const data = ref<FeishuSetupStatus | null>(null), diagnostics = ref<FeishuDiagnostics | null>(null), loading = ref(false), error = ref(''), polling = ref(false), denied = ref(false), now = ref(Date.now());
let generation = 0, controller = new AbortController(), createKey = '', nextStatusRead = 0;
let replaceKey: { id: string; key: string } | undefined;
const registration = computed(() => data.value?.registration);
const terminal = new Set(['connected', 'cancelled', 'expired', 'denied', 'failed']);
const labels = computed<Record<string, string>>(() => ({
  starting: t('channels.shared.preparingAuth'),
  awaiting_confirmation: t('channels.feishuReg.state.awaitingConfirmation'),
  polling: t('channels.feishuReg.state.polling'),
  credentials_saved: t('channels.shared.credentialsSaved'),
  checking: t('channels.feishuReg.state.checking'),
  needs_attention: t('channels.feishuReg.state.needsAttention'),
  connected: t('channels.feishuReg.state.connected'),
  cancelled: t('common.state.cancelled'),
  expired: t('channels.shared.authExpired'),
  denied: t('channels.feishuReg.state.denied'),
  failed: t('channels.shared.registrationFailed'),
  interrupted: t('channels.feishuReg.state.interrupted'),
  unknown: t('channels.feishuReg.state.unknown'),
}));
const resultLabels = computed<Record<string, string>>(() => ({
  pass: t('channels.feishuReg.result.pass'),
  failed: t('common.state.failed'),
  unknown: t('channels.feishuReg.result.unknown'),
  granted: t('channels.feishuReg.result.granted'),
  missing: t('channels.feishuReg.result.missing'),
}));
const expired = computed(() => !!registration.value && Date.parse(registration.value.expires_at) <= now.value);
const verificationURL = computed(() => !expired.value && registration.value?.state === 'awaiting_confirmation' ? feishuVerificationURL(registration.value.verification_url) : null);
const checks = computed(() => diagnostics.value || registration.value?.diagnostics);
const permissions = computed(() => checks.value?.permissions || data.value?.permissions || []);
const active = computed(() => !!registration.value && !terminal.has(registration.value.state));
const failure = computed(() => feishuRegistrationFailure(registration.value));
function reset() { ++generation; controller.abort(); controller = new AbortController(); data.value = null; diagnostics.value = null; error.value = ''; loading.value = false; denied.value = false; polling.value = false; createKey = ''; emit('busy', false); }
watch(() => [props.workspace, props.employeeId, props.identity], reset);
watch(() => props.disabled, value => { if (value) reset(); });
function apply(value: FeishuSetupStatus) { const previous = registration.value; data.value = value; if (value.registration?.credential_saved && (!previous?.credential_saved || (value.registration.state === 'connected' && previous.state !== 'connected'))) emit('changed', value.registration.state); }
async function run(action: 'get' | 'create' | 'replace' | 'retry' | 'diagnose') {
  if (props.disabled || denied.value || loading.value) return;
  const g = generation; loading.value = true; emit('busy', true); error.value = '';
  try {
    if (action === 'diagnose') { const result = await feishuSetupApi.diagnose(props.workspace, props.employeeId, controller.signal); if (g === generation) diagnostics.value = result; }
    else {
      let result: FeishuSetupStatus;
      if (action === 'get') result = await feishuSetupApi.get(props.workspace, props.employeeId, controller.signal);
      else if (action === 'replace') {
        const id = registration.value?.id;
        if (!id || props.configured || !failure.value?.canReauthorize) return;
        if (replaceKey?.id !== id) replaceKey = {id, key:crypto.randomUUID()};
        result = await feishuSetupApi.create(props.workspace, props.employeeId, replaceKey.key, controller.signal, id);
      }
      else if (action === 'create') { createKey ||= crypto.randomUUID(); result = await feishuSetupApi.create(props.workspace, props.employeeId, createKey, controller.signal); }
      else { if (!registration.value) return; result = await feishuSetupApi.action(props.workspace, props.employeeId, registration.value.id, action, controller.signal); }
      if (g !== generation) return;
      diagnostics.value = null;
      apply(result);
      nextStatusRead = Date.now() + 3000;
      polling.value = !!result.registration && ['starting', 'awaiting_confirmation', 'polling'].includes(result.registration.state);
      if (result.registration && (terminal.has(result.registration.state) || ['interrupted', 'unknown'].includes(result.registration.state))) createKey = '';
    }
  } catch (e) {
    if (g !== generation) return;
    polling.value = false;
    error.value = e instanceof Error ? e.message : t('channels.feishuReg.requestFailed');
    if (action !== 'get' && action !== 'diagnose') error.value += t('channels.feishuReg.uncertainSuffix');
    if (e instanceof D2ApiError && [401, 403].includes(e.status)) { denied.value = true; data.value = null; diagnostics.value = null; emit('revoked'); }
  } finally { if (g === generation) { loading.value = false; emit('busy', false); } }
}
// Restore before creating; failed or uncertain attempts require an explicit action.
onMounted(async () => {
  if (props.configured || props.disabled) return;
  const g = generation;
  await run('get');
  if (g === generation && !props.configured && !props.disabled && props.autoCreate !== false && data.value?.registration === null && !error.value) await run('create');
});
const timer = setInterval(() => {
  now.value = Date.now();
  if (!error.value && !props.configured && !props.disabled && !loading.value && now.value >= nextStatusRead
    && (polling.value || registration.value?.state === 'checking' || registration.value?.auto_check?.eligible)) void run('get');
}, 1000);
onUnmounted(() => { reset(); clearInterval(timer); });
</script>

<template>
  <section class="feishu-registration ch-section" :aria-label="t('channels.feishuReg.ariaLabel')">
    <div class="cs-header-flex">
      <div>
        <h3 class="cs-title">{{ t('channels.feishuReg.title') }}</h3>
        <p class="cs-sub">{{ t('channels.feishuReg.subtitle') }}</p>
      </div>
    </div>

    <div class="setup-actions">
      <NButton size="small" secondary :disabled="disabled || loading || denied" @click="run('get')">{{ t('channels.feishuReg.readStatus') }}</NButton>
      <NButton v-if="!configured" size="small" type="primary" :disabled="disabled || loading || denied || active" @click="run('create')">{{ t('channels.feishuReg.createApp') }}</NButton>
      <NButton v-if="configured" size="small" secondary :disabled="disabled || loading || denied" @click="run('diagnose')">{{ t('channels.feishuReg.diagnose') }}</NButton>
    </div>

    <p v-if="disabled" class="field-note text-warning">{{ t('channels.feishuReg.saveOrDiscardFirst') }}</p>
    <p v-if="loading" role="status" class="field-note">{{ t('channels.feishuReg.loading') }}</p>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NAlert v-if="denied" type="warning">{{ t('channels.feishuReg.denied') }}</NAlert>
    <p v-if="data && !registration" class="field-note">{{ t('channels.feishuReg.noRecord') }}</p>

    <template v-if="registration">
      <div class="reg-state-bar">
        <span class="wf-status-pill" :class="registration.state === 'connected' ? 'is-success' : ['failed', 'denied', 'expired', 'interrupted'].includes(registration.state) ? 'is-danger' : 'is-info'">
          <span class="wf-status-dot" />
          <strong>{{ labels[registration.state] || registration.state }}</strong>
        </span>
        <span v-if="registration.app_id" class="app-id-pill">{{ t('channels.shared.appIdPill', { id: registration.app_id }) }}</span>
      </div>

      <NAlert v-if="failure" type="warning" :title="failure.reason">
        <p>{{ failure.detail }}</p>
        <p>{{ failure.automaticRetry ? t('channels.feishuReg.autoRetry') : t('channels.feishuReg.autoCheckStopped') }}</p>
        <p v-if="!configured && failure.canReauthorize">{{ t('channels.feishuReg.reauthorizeNote') }}</p>
      </NAlert>
      <NAlert v-else-if="registration.credential_saved" type="info">{{ t('channels.feishuReg.savedCheckScope') }}</NAlert>

      <div v-if="verificationURL" class="setup-qr">
        <FeishuRegistrationQr :value="verificationURL" :compact-size="180" />
        <a :href="verificationURL" target="_blank" rel="noopener noreferrer" class="qr-auth-link">{{ t('channels.feishuReg.openAuthPage') }}</a>
        <small class="field-note">{{ t('channels.shared.expiresAt', { time: registration.expires_at }) }}</small>
      </div>
      <NAlert v-else-if="registration.state === 'awaiting_confirmation'" type="warning">
        {{ expired ? t('channels.feishuReg.linkExpired') : t('channels.feishuReg.linkUnavailable') }}
      </NAlert>
      <NAlert v-if="['interrupted', 'unknown'].includes(registration.state)" type="warning">
        {{ t('channels.feishuReg.interruptedNote') }}
      </NAlert>
      <p v-if="registration.state === 'connected'" class="field-note">{{ t('channels.feishuReg.connectedNote') }}</p>
      <p v-if="registration.error_code" class="field-note" style="color: var(--id-status-danger);">{{ t('channels.shared.registrationError', { code: registration.error_code }) }}</p>

      <div class="setup-actions">
        <NButton v-if="!configured && expired && !registration.credential_saved && ['interrupted', 'unknown'].includes(registration.state)" size="small" type="primary" :disabled="disabled || loading || denied" @click="run('create')">{{ t('channels.feishuReg.rescanAfterCheck') }}</NButton>
        <NButton
          v-if="registration.state === 'credentials_saved' || registration.state === 'needs_attention' || registration.state === 'interrupted'"
          size="small"
          type="primary"
          secondary
          :disabled="disabled || loading || denied"
          @click="run('retry')"
        >
          {{ registration.state === 'credentials_saved' ? t('channels.feishuReg.checkAndConnect') : t('channels.feishuReg.recheckAndContinue') }}
        </NButton>
        <NButton v-if="!configured && failure?.canReauthorize && expired" size="small" type="primary" :disabled="disabled || loading || denied" @click="run('replace')">{{ t('channels.feishuReg.reauthorize') }}</NButton>
      </div>
    </template>

    <section v-if="checks" class="setup-checks">
      <div class="setup-checks-head">
        <strong>{{ checks.ready ? t('channels.feishuReg.checksPassed') : t('channels.feishuReg.checksFailed') }}</strong>
        <span class="field-note">{{ t('channels.feishuReg.checkedAtNote', { time: checks.checked_at }) }}</span>
      </div>
      <ul class="checks-grid">
        <li><span>{{ t('channels.feishuReg.check.credential') }}</span><strong>{{ resultLabels[checks.credential_status] || checks.credential_status }}</strong></li>
        <li><span>{{ t('channels.feishuReg.check.bot') }}</span><strong>{{ resultLabels[checks.bot_status] || checks.bot_status }}</strong></li>
        <li><span>{{ t('channels.feishuReg.check.directory') }}</span><strong>{{ resultLabels[checks.directory_status] || checks.directory_status }}</strong></li>
        <li><span>{{ t('channels.feishuReg.check.scope') }}</span><strong>{{ resultLabels[checks.scope_status] || checks.scope_status }}</strong></li>
      </ul>
      <p v-if="checks.error_code && !failure" class="field-note" style="color: var(--id-status-danger);">{{ t('channels.feishuReg.diagError', { detail: checks.error_detail || checks.error_code }) }}</p>
    </section>

    <details v-if="permissions.length" class="perm-details">
      <summary>{{ t('channels.feishuReg.permissionsSummary', { count: permissions.length }) }}</summary>
      <p class="field-note" style="margin: 8px 0;">{{ t('channels.feishuReg.permissionsNote') }}</p>
      <ul class="perm-list">
        <li v-for="permission in permissions" :key="permission.scope">
          <code>{{ permission.scope }}</code>
          <span>{{ permission.required ? t('channels.feishuReg.permRequired') : t('channels.feishuReg.permOptional') }} · {{ resultLabels[permission.status] || permission.status }}</span>
        </li>
      </ul>
    </details>
  </section>
</template>

<style scoped>
@import '../components/workforce/workforce-shared.css';

.setup-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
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

.setup-qr {
  display: flex;
  flex-direction: column;
  align-items: center;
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

.setup-checks {
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.setup-checks-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.setup-checks-head strong {
  font-size: 13px;
  color: var(--id-text-primary);
}

.checks-grid {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.checks-grid li {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-hairline);
  border-radius: var(--id-radius-sm);
  padding: 8px 10px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  color: var(--id-text-secondary);
}

.checks-grid li strong {
  color: var(--id-text-primary);
}

.perm-details {
  font-size: 12px;
  color: var(--id-text-secondary);
}

.perm-details summary {
  cursor: pointer;
  font-weight: 500;
  color: var(--id-text-primary);
}

.perm-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.perm-list li {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 10px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-hairline);
  border-radius: var(--id-radius-sm);
}

.perm-list code {
  font-family: var(--id-font-mono);
  color: var(--id-text-primary);
}
</style>
