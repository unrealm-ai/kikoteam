<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NRadio, NRadioGroup, NTag } from 'naive-ui';
import { platformSettings, type MailSettings, type MailSettingsFields, type MailSettingsWrite } from '../api/platform-settings';
import { D2ApiError } from '../api/client';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

type Profile =
  | { provider: '163'; email: string }
  | { provider: 'custom'; email: string; address: string; username: string }
  | { provider: 'legacy' };
type Draft = Pick<MailSettingsFields, 'enabled' | 'registration_verification_required'> & {
  profile: Profile;
  password: string;
};
const address163 = 'smtp.163.com:465';
const emailPattern = /^[^\s<>()@]+@[^\s<>()@]+\.[^\s<>()@]+$/;
const dnsLabel = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i;
function endpoint(address: string) {
  const match = /^([^:]+):(465|587)$/.exec(address.trim());
  const host = match?.[1];
  if (!host || host.length > 253) return undefined;
  const labels = host.split('.');
  if (labels.length < 2 || labels.some(label => !dnsLabel.test(label)) || /^\d+$/.test(labels.at(-1)!)) return undefined;
  return { address: address.trim(), host, implicit_tls: match[2] === '465' };
}
function noTransport(s: MailSettings) {
  return ![s.address, s.host, s.from, s.username].some(value => value.trim()) && !s.password_configured;
}
function isFirstSetup(s: MailSettings) {
  return s.source === 'unset' && s.version === 0 && !s.enabled &&
    !s.registration_verification_required && noTransport(s);
}
function toProfile(s: MailSettings): Profile {
  if (!s.enabled && noTransport(s)) {
    return { provider: '163', email: '' };
  }
  const server = endpoint(s.address);
  if (!server || server.host.toLowerCase() !== s.host.trim().toLowerCase() ||
      server.implicit_tls !== s.implicit_tls || !s.username.trim() ||
      !emailPattern.test(s.from.trim())) return { provider: 'legacy' };
  const email = s.from.trim();
  const username = s.username.trim();
  if (server.address === address163 && username === email && /@163\.com$/i.test(email)) return { provider: '163', email };
  return { provider: 'custom', email, address: server.address, username: username === email ? '' : username };
}
const toDraft = (s: MailSettings): Draft => ({
  enabled: s.enabled || isFirstSetup(s),
  registration_verification_required: s.registration_verification_required || isFirstSetup(s),
  profile: toProfile(s),
  password: '',
});
function savedTarget(s: MailSettingsFields) {
  return { address: s.address.trim(), host: s.host.trim(), username: s.username.trim(), from: s.from.trim(), implicit_tls: s.implicit_tls };
}
function simpleTarget(profile: Profile) {
  if (profile.provider === 'legacy') return undefined;
  const server = endpoint(profile.provider === '163' ? address163 : profile.address);
  const from = profile.email.trim();
  const username = (profile.provider === 'custom' && profile.username.trim()) || from;
  return server && { ...server, username, from };
}
function sameSmtpTarget(a: ReturnType<typeof simpleTarget>, b: ReturnType<typeof simpleTarget>) {
  return !!a && !!b && a.address === b.address && a.host.toLowerCase() === b.host.toLowerCase() &&
    a.username === b.username && a.from === b.from && a.implicit_tls === b.implicit_tls;
}
const candidate = (d: Draft, s: MailSettings): MailSettingsWrite => ({
  version: s.version,
  enabled: d.enabled,
  registration_verification_required: d.registration_verification_required,
  ...(d.enabled ? simpleTarget(d.profile)! : savedTarget(s)),
  ...(d.enabled && d.password ? { password: d.password } : {}),
});
function keepsStoredCode(d: Draft, s: MailSettings) {
  return s.password_configured && toProfile(s).provider !== 'legacy' && sameSmtpTarget(simpleTarget(d.profile), savedTarget(s));
}
const testReceipt = ref('');
let receiptExpiry: ReturnType<typeof setTimeout> | undefined;
function invalidateTestReceipt() {
  clearTimeout(receiptExpiry);
  testReceipt.value = '';
}
onUnmounted(invalidateTestReceipt);
const editor = useVersionedPlatformSettings<MailSettings, Draft>({
  read: platformSettings.mail,
  write: async (d, s, signal) => {
    try {
      return await platformSettings.saveMail({
        ...candidate(d, s),
        ...(d.enabled ? { test_receipt: testReceipt.value } : {}),
      }, signal);
    } catch (error) {
      if (error instanceof D2ApiError && error.code === 'smtp_test_required') invalidateTestReceipt();
      throw error;
    }
  },
  toDraft,
  validate(d, s, operation) {
    if (!d.enabled) {
      if (operation === 'test') return t('settings.mail.errorEnableBeforeTest');
      return d.registration_verification_required ? t('settings.mail.errorVerifyRequiresEnable') : undefined;
    }
    if (d.profile.provider === 'legacy') return t('settings.mail.errorLegacyUneditable');
    const target = simpleTarget(d.profile);
    if (!target) return t('settings.mail.errorInvalidEndpoint');
    if (!emailPattern.test(target.from)) return t('settings.mail.errorInvalidFrom');
    if (d.profile.provider === '163' && !/@163\.com$/i.test(target.from)) return t('settings.mail.errorInvalid163From');
    if (!d.password && !keepsStoredCode(d, s)) return d.profile.provider === '163'
      ? t('settings.mail.error163PasswordRequired')
      : t('settings.mail.errorCustomPasswordRequired');
    if (operation === 'write' && !testReceipt.value) return t('settings.mail.errorTestRequired');
    return undefined;
  },
  // Rebase the whole connection profile or none of it. An SMTP destination
  // must not be reconstructed from individual local and concurrent fields.
  sameField(key, before, after) {
    return key === 'profile' ? JSON.stringify(before.profile) === JSON.stringify(after.profile) : before[key] === after[key];
  },
  reviewRebase(previous, merged) {
    return previous.password && !sameSmtpTarget(simpleTarget(previous.profile), simpleTarget(merged.profile))
      ? {draft: {...merged, password: ''}, notice: t('settings.mail.noticeRebaseTargetChanged')}
      : {draft: merged};
  },
  errors: () => ({
    invalid_mail_settings: t('settings.mail.errorApiInvalid'),
    smtp_test_required: t('settings.mail.errorApiTestRequired'),
    smtp_test_failed: t('settings.mail.errorApiTestFailed'),
    platform_admin_password_required: t('settings.mail.errorApiAdminPasswordRequired'),
  }),
});
const {snapshot, draft, busy, error, notice, conflict, dirty, edit, load, save, test, discard} = editor;
// A policy checkbox does not change SMTP authentication or delivery. Do
// invalidate immediately on a transport/credential change, even if reverted.
watch([
  () => snapshot.value?.version,
  () => snapshot.value?.source,
  () => draft.value?.profile.provider,
  () => draft.value && simpleTarget(draft.value.profile)?.from,
  () => draft.value && simpleTarget(draft.value.profile)?.address,
  () => draft.value && simpleTarget(draft.value.profile)?.username,
  () => draft.value?.password,
], invalidateTestReceipt, { flush: 'sync' });
const enabledSaveBlocked = computed(() => draft.value?.enabled === true && !testReceipt.value);
const canKeepCode = computed(() => !!draft.value && !!snapshot.value && keepsStoredCode(draft.value, snapshot.value));
const passwordLabel = computed(() => draft.value?.profile.provider === '163' ? t('settings.mail.passwordLabel163') : t('settings.mail.passwordLabelCustom'));
function editProfile(profile: Profile) {
  if (!draft.value) return;
  const previous = draft.value.profile;
  const sameTarget = previous.provider === profile.provider && sameSmtpTarget(simpleTarget(previous), simpleTarget(profile));
  edit({ profile, ...(!sameTarget ? { password: '' } : {}) });
}
function switchProvider(provider: '163' | 'custom') {
  const previous = draft.value?.profile;
  if (!previous || previous.provider === provider) return;
  const email = previous.provider === 'legacy' ? '' : previous.email;
  editProfile(provider === '163' ? { provider, email } : { provider, email, address: '', username: '' });
}
function editEmail(email: string) {
  const profile = draft.value?.profile;
  if (profile && profile.provider !== 'legacy') editProfile({ ...profile, email });
}
function editAddress(address: string) {
  const profile = draft.value?.profile;
  if (profile?.provider === 'custom') editProfile({ ...profile, address });
}
function editUsername(username: string) {
  const profile = draft.value?.profile;
  if (profile?.provider === 'custom') editProfile({ ...profile, username });
}
function sendTest() {
  return test(async (d, s, signal) => {
    invalidateTestReceipt();
    const response = await platformSettings.testMail(candidate(d, s), signal);
    if (response?.ok !== true || typeof response.test_receipt !== 'string' || !response.test_receipt.trim()) {
      throw new Error('Unexpected SMTP test response');
    }
    if (signal.aborted) return;
    testReceipt.value = response.test_receipt;
    receiptExpiry = setTimeout(invalidateTestReceipt, 10 * 60 * 1000);
  },
    t('settings.mail.testAcceptedNotice'));
}
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor mail-settings-editor" :aria-label="t('settings.mail.ariaLabel')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.mail.title') }}</h2>
        <p class="editor-desc">{{ t('settings.mail.desc') }}</p>
      </div>
      <div v-if="snapshot || dirty" class="editor-meta-pills">
        <template v-if="snapshot">
          <NTag size="small">{{ snapshot.source === 'database' ? t('settings.shared.sourceDatabase') : t('settings.mail.sourceUnset') }}</NTag>
          <span class="mono-pill tabular-num">{{ t('settings.shared.versionLabel', { version: snapshot.version }) }}</span>
        </template>
        <span v-if="dirty" class="status-pill status-pill--warning">
          <span class="status-dot dot--warning"></span>
          <span>{{ t('settings.shared.unsaved') }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>

    <div v-if="!draft && busy === 'read'" class="editor-loading-state">
      <span>{{ t('settings.mail.loading') }}</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>{{ t('settings.mail.notLoaded') }}</span>
      <NButton size="small" :loading="busy === 'read'" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <div class="setting-toggle-box">
        <div class="setting-toggle-row">
          <NCheckbox :checked="draft.enabled" @update:checked="v => edit({enabled: v, registration_verification_required: v})">{{ t('settings.mail.enableLabel') }}</NCheckbox>
          <NCheckbox :checked="draft.registration_verification_required" :disabled="!draft.enabled"
            @update:checked="v => edit({registration_verification_required: v})">{{ t('settings.mail.requireVerificationLabel') }}</NCheckbox>
        </div>
        <p v-if="!draft.enabled" class="setting-toggle-help">{{ t('settings.mail.disabledHelp') }}</p>
      </div>

      <NAlert v-if="draft.profile.provider === 'legacy'" type="warning">
        {{ t('settings.mail.legacyWarn') }}
        <p v-if="snapshot?.address">{{ t('settings.mail.legacySummary', { address: snapshot.address, from: snapshot.from || t('settings.shared.unset') }) }}</p>
      </NAlert>

      <div v-if="draft.enabled" class="editor-subpanel">
        <NFormItem :label="t('settings.mail.providerLabel')" :show-feedback="false">
          <NRadioGroup :value="draft.profile.provider" :aria-label="t('settings.mail.providerLabel')" @update:value="v => switchProvider(v as '163' | 'custom')">
            <NRadio value="163">{{ t('settings.mail.provider163') }}</NRadio>
            <NRadio value="custom">{{ t('settings.mail.providerCustom') }}</NRadio>
          </NRadioGroup>
        </NFormItem>
        <div v-if="draft.profile.provider !== 'legacy'" class="mail-fields-grid">
          <NFormItem :label="t('settings.mail.fromLabel')" for="platform-smtp-from" :show-feedback="false">
            <NInput :value="draft.profile.email" :input-props="{id:'platform-smtp-from'}" :placeholder="draft.profile.provider === '163' ? 'name@163.com' : 'notify@example.com'" @update:value="editEmail"/>
          </NFormItem>
          <NFormItem v-if="draft.profile.provider === 'custom'" :label="t('settings.mail.addressLabel')" for="platform-smtp-address" :show-feedback="false">
            <NInput :value="draft.profile.address" :input-props="{id:'platform-smtp-address'}" :placeholder="t('settings.mail.addressPlaceholder')" @update:value="editAddress"/>
          </NFormItem>
          <NFormItem v-if="draft.profile.provider === 'custom'" :label="t('settings.mail.usernameLabel')" for="platform-smtp-username" :show-feedback="false">
            <NInput :value="draft.profile.username" :input-props="{id:'platform-smtp-username', autocomplete:'off', maxlength:320}"
              :placeholder="t('settings.mail.usernamePlaceholder')" @update:value="editUsername"/>
          </NFormItem>
          <NFormItem :label="passwordLabel" for="platform-smtp-password" :show-feedback="false">
            <NInput type="password" show-password-on="click" :value="draft.password" :input-props="{id:'platform-smtp-password', autocomplete:'new-password'}"
              :placeholder="canKeepCode ? t('settings.mail.passwordKeepPlaceholder') : t('settings.mail.passwordEnterPlaceholder', { label: passwordLabel })" @update:value="v => edit({password: v})"/>
          </NFormItem>
        </div>
      </div>

      <p v-if="enabledSaveBlocked && draft.profile.provider !== 'legacy'" class="setting-toggle-help">{{ t('settings.mail.testBeforeSaveHint') }}</p>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" secondary :disabled="!draft.enabled || draft.profile.provider === 'legacy' || conflict" :loading="busy === 'test'" @click="sendTest">{{ t('settings.mail.sendTestButton') }}</NButton>
          <NButton size="small" :disabled="!dirty || conflict || enabledSaveBlocked" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.mail.saveButton') }}</NButton>
        </div>
      </footer>
    </NForm>
  </section>
</template>

<style scoped>
.mail-fields-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.mail-settings-editor.platform-settings-editor {
  width: 100%;
  box-sizing: border-box;
  padding: 16px;
  gap: 12px;
}
.mail-settings-editor .editor-card-head { padding-bottom: 10px; }
.mail-settings-editor .editor-form-stack { gap: 10px; }
.mail-settings-editor .setting-toggle-box { padding: 8px 10px; }
.mail-settings-editor .editor-subpanel { padding: 12px; gap: 10px; }
.mail-settings-editor .editor-footer { margin-top: 0; padding-top: 10px; }
@media (max-width: 760px) {
  .mail-fields-grid {
    grid-template-columns: 1fr;
  }
}
</style>

<style scoped src="../components/workspace-settings-shared.css"></style>
