<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue';
import { NCard, NButton, NAlert, NSpin } from 'naive-ui';
import AuthView from './AuthView.vue';
import LanguageSwitcher from '../components/LanguageSwitcher.vue';
import { useI18n } from '../i18n';
import { platformRequest, post } from '../api/platform';
import { D2ApiError } from '../api/client';
import type { UserProfile, AuthSessionResponse } from '../types';
const { t } = useI18n();
const props = defineProps<{ token: string; user: UserProfile | null }>();
const emit = defineEmits<{ (event: 'authenticated', value: AuthSessionResponse): void; (event: 'completed', workspaceId?: string): void; (event: 'signout'): void; (event: 'session-invalidated'): void }>();
interface Invitation { kind?: 'link' | 'email'; status: string; workspace_name?: string; email_masked?: string; contact_email?: string }
const invitation = ref<Invitation | null>(null);
const loading = ref(true);
const accepting = ref(false);
const showLogin = ref(false);
const error = ref('');
const verificationRequired = ref(false);
const verifying = ref(false);
const verificationEmail = ref('');
const requireFreshLogin = ref(false);
const authenticatedUser = ref<UserProfile | null>(null);
const activeUser = computed(() => requireFreshLogin.value ? null : authenticatedUser.value || props.user);
let autoAttempt = '';
function maybeAccept() {
  const key = `${props.token}:${activeUser.value?.id || ''}`;
  if (verifying.value || !activeUser.value || loading.value || !['valid','pending'].includes(invitation.value?.status || '') || autoAttempt === key) return;
  autoAttempt = key; void accept();
}
let generation = 0;
async function load() {
  const current = ++generation; loading.value = true; error.value = '';
  try { const result = await platformRequest<Invitation>(`/invitations/${encodeURIComponent(props.token)}`); if (current === generation) invitation.value = result; }
  catch (e) { if (current === generation) error.value = e instanceof Error ? e.message : t('shell.invite.error.loadFailed'); }
  finally { if (current === generation) { loading.value = false; maybeAccept(); } }
}
async function accept() {
  if (accepting.value) return; accepting.value = true; error.value = '';
  try { const result = await platformRequest<{workspace_id:string}>(`/invitations/${encodeURIComponent(props.token)}/accept`, post({})); emit('completed', result.workspace_id); }
  catch (e) { verificationRequired.value = e instanceof D2ApiError && e.code === 'email_verification_required'; error.value = e instanceof D2ApiError && e.code === 'email_verification_required' ? t('shell.invite.error.emailVerificationRequired') : e instanceof Error ? e.message : t('shell.invite.error.joinFailed'); }
  finally { accepting.value = false; }
}
function beginVerification() { verificationEmail.value = activeUser.value?.email || ''; verifying.value = true; }
function sessionInvalidated() { requireFreshLogin.value = true; authenticatedUser.value = null; emit('session-invalidated'); }
function authenticated(session: AuthSessionResponse) { requireFreshLogin.value = false; verifying.value = false; verificationRequired.value = false; autoAttempt = ''; showLogin.value = false; authenticatedUser.value = session.user; emit('authenticated', session); void load(); }
onMounted(load);
watch(() => props.token, () => { autoAttempt = ''; void load(); });
watch(() => props.user?.id, () => { if (!props.user) authenticatedUser.value = null; maybeAccept(); });
</script>
<template>
  <AuthView v-if="verifying || (showLogin && !activeUser)" :initial-method="verifying ? 'forgot' : 'password'" :initial-email="verificationEmail" :prefer-code-registration="invitation?.kind === 'email'" @session-invalidated="sessionInvalidated" @authenticated="authenticated" />
  <main v-else class="invitation-page">
    <NCard style="max-width: 500px; width: 100%" :title="t('shell.invite.cardTitle')">
      <template #header-extra>
        <LanguageSwitcher variant="pill" compact />
      </template>
      <NSpin v-if="loading" />
      <template v-else-if="invitation">
        <template v-if="invitation.status === 'valid' || invitation.status === 'pending'">
          <h2>{{ t('shell.invite.joinHeading', { workspace: invitation.workspace_name || t('shell.invite.defaultWorkspace') }) }}</h2>
          <p v-if="invitation.kind === 'link'">{{ t('shell.invite.linkDesc') }}</p>
          <p v-if="invitation.email_masked">{{ t('shell.invite.emailMaskedDesc', { email: invitation.email_masked }) }}</p>
          <p v-else-if="invitation.kind === 'email'">{{ t('shell.invite.emailKindDesc') }}</p>
          <p v-if="activeUser">{{ t('shell.invite.currentAccount', { email: activeUser.email }) }} <NButton text @click="emit('signout')">{{ t('shell.invite.switchAccount') }}</NButton></p>
          <NButton v-if="!activeUser" type="primary" @click="showLogin = true">{{ t('shell.invite.signInToJoin') }}</NButton>
          <NButton v-else-if="verificationRequired" type="primary" @click="beginVerification">{{ t('shell.invite.verifyEmail') }}</NButton>
          <NButton v-else type="primary" :loading="accepting" @click="accept">{{ accepting ? t('shell.invite.joining') : t('shell.invite.retryJoin') }}</NButton>
        </template>
        <template v-else>
          <h2>{{ invitation.status === 'accepted' ? t('shell.invite.acceptedTitle') : t('shell.invite.invalidTitle') }}</h2>
          <p v-if="invitation.status === 'accepted'">{{ t('shell.invite.acceptedDesc') }}</p>
          <p v-else-if="invitation.contact_email">{{ t('shell.invite.contactEmailDesc', { email: invitation.contact_email }) }}</p>
          <p v-else>{{ t('shell.invite.contactInviterDesc') }}</p>
          <NButton @click="emit('completed')">{{ t('shell.invite.backToPlatform') }}</NButton>
        </template>
      </template>
      <p v-if="activeUser && (error || !['valid','pending'].includes(invitation?.status || ''))">{{ t('shell.invite.signedInHint') }}<NButton text @click="emit('completed')">{{ t('shell.invite.openOwnWorkspace') }}</NButton></p>
      <p class="invite-privacy">{{ t('shell.invite.privacyNote') }}</p>
      <NAlert v-if="error" type="error" style="margin-top: 16px">{{ error }}<br><NButton text @click="load">{{ t('shell.invite.reload') }}</NButton></NAlert>
    </NCard>
  </main>
</template>
<style scoped>
.invitation-page { min-height: 100vh; display:flex; align-items:center; justify-content:center; padding:24px; background:#f4f7fb; }
</style>
