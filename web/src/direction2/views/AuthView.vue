<script setup lang="ts">
import { ref, reactive, computed, nextTick, onMounted, onUnmounted } from 'vue';
import {
  NTabs, NTabPane, NForm, NFormItem, NInput, NButton, NAlert, NModal, NDivider,
  useMessage, type FormInst, type FormItemInst, type FormRules
} from 'naive-ui';
import { authApi } from '../api';
import { realPlatform, validPlatformPassword, platformAuth, type AuthConfig, type PasswordVerificationReceipt } from '../api/platform';
import { D2ApiError, setAuthToken } from '../api/client';
import type { AuthSessionResponse } from '../types';
import LanguageSwitcher from '../components/LanguageSwitcher.vue';
import { storePasswordCredential } from '../utils/password-credential';
import { useI18n } from '../i18n';

const { t, isZh, docsUrl, blogUrl } = useI18n();

const props = defineProps<{
  initialTab?: 'login' | 'register' | undefined;
  initialMethod?: 'password' | 'forgot';
  initialEmail?: string;
  preferCodeRegistration?: boolean;
  referralCode?: string;
}>();

const emit = defineEmits<{
  (e: 'authenticated', session: AuthSessionResponse, entry?: 'registration'): void;
  (e: 'session-invalidated'): void;
}>();

const message = useMessage();
const isDevMode = import.meta.env.DEV && !realPlatform;

const activeTab = ref<'login' | 'register'>(props.initialTab === 'register' ? 'register' : 'login');
let userChangedTab = false;
const loginMethod = ref<'password' | 'code' | 'forgot'>(props.initialMethod || 'password');

const authConfig = ref<AuthConfig | null>(null);
const configLoading = ref(realPlatform);
const registrationNeedsCode = computed(() => !realPlatform || (authConfig.value?.registration_verification_required === true || (props.preferCodeRegistration === true && authConfig.value?.email_code_enabled === true)));
const registrationAvailable = computed(() => !realPlatform || (registrationNeedsCode.value ? authConfig.value?.email_code_enabled === true : authConfig.value?.password_registration_enabled === true));
const initialAdminSetup = computed(() => realPlatform && authConfig.value?.initial_admin_setup === true);
const codeEnabled = computed(() => !realPlatform || authConfig.value?.email_code_enabled === true);
async function loadAuthConfig() {
  if (!realPlatform) return;
  configLoading.value = true;
  try {
    authConfig.value = await platformAuth.getConfig();
    if (authConfig.value.initial_admin_setup === true && !props.initialTab && !props.initialMethod && !userChangedTab && registrationAvailable.value) {
      activeTab.value = 'register';
    }
    if (loginMethod.value === 'forgot' && !authConfig.value.email_code_enabled) {
      loginMethod.value = 'password'; authError.value = t('shell.auth.error.emailCodeDisabled');
    }
  }
  catch (e) { authError.value = e instanceof Error ? e.message : t('shell.auth.error.configLoadFailed'); }
  finally { configLoading.value = false; }
}
const authError = ref('');
const authSuccess = ref('');
const isSubmitting = ref(false);
const isStartingGoogleOAuth = ref(false);
const isProcessingOAuthCallback = ref(false);

// Login forms
const loginPasswordFormRef = ref<FormInst | null>(null);
const loginPasswordModel = reactive({
  email: props.initialEmail || '',
  password: ''
});

let passwordLoginAbort: AbortController | undefined;
const passwordVerification = ref<PasswordVerificationReceipt | null>(null);
const passwordVerificationCode = ref('');
const passwordVerificationCountdown = ref(0);
function clearPasswordVerification() {
  passwordVerification.value = null;
  passwordVerificationCode.value = '';
  passwordVerificationCountdown.value = 0;
}
const loginCodeFormRef = ref<FormInst | null>(null);
const loginCodeModel = reactive({
  email: '',
  code: ''
});

// Forgot / Reset Password form
const forgotFormRef = ref<FormInst | null>(null);
const forgotModel = reactive({
  email: props.initialEmail || '',
  code: '',
  newPassword: '',
  confirmPassword: ''
});

// Register form
const registerFormRef = ref<FormInst | null>(null);
const registerCodeField = ref<FormItemInst | null>(null);
const registerModel = reactive({
  name: '',
  email: '',
  code: '',
  password: ''
});

// Verification code countdown, resend tracking & local debug hint
const sendingPurpose = ref<'register' | 'login' | 'reset_password' | null>(null);
const registerCountdown = ref(0);
const loginCountdown = ref(0);
const forgotCountdown = ref(0);
const hasSentRegisterCode = ref(false);
const hasSentLoginCode = ref(false);
const hasSentForgotCode = ref(false);
const registerDebugCode = ref('');
const loginDebugCode = ref('');
const forgotDebugCode = ref('');
let countdownTimer: ReturnType<typeof setInterval> | null = null;

// Google OAuth interactive account picker (when local mock server returns isMock: true)
const showMockGoogleModal = ref(false);
const isConfirmingMockGoogle = ref(false);
const pendingGoogleState = ref('');
const pendingGoogleRedirectUri = ref('');
const mockGoogleFormRef = ref<FormInst | null>(null);
const mockGoogleModel = reactive({
  email: '',
  name: ''
});

const EMAIL_REGEX = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

function isValidEmail(val: string): boolean {
  return val.trim().length <= 254 && EMAIL_REGEX.test(val.trim());
}

function startCountdown(purpose: 'register' | 'login' | 'reset_password' | 'verify_login', seconds = 1, markSent = true) {
  if (purpose === 'register') {
    registerCountdown.value = seconds;
    if (markSent) hasSentRegisterCode.value = true;
  } else if (purpose === 'login') {
    loginCountdown.value = seconds;
    if (markSent) hasSentLoginCode.value = true;
  } else if (purpose === 'verify_login') {
    passwordVerificationCountdown.value = seconds;
  } else {
    forgotCountdown.value = seconds;
    if (markSent) hasSentForgotCode.value = true;
  }
  if (!countdownTimer) {
    countdownTimer = setInterval(() => {
      if (registerCountdown.value > 0) registerCountdown.value -= 1;
      if (loginCountdown.value > 0) loginCountdown.value -= 1;
      if (passwordVerificationCountdown.value > 0) passwordVerificationCountdown.value -= 1;
      if (forgotCountdown.value > 0) forgotCountdown.value -= 1;
      if (
        registerCountdown.value <= 0 &&
        loginCountdown.value <= 0 &&
        forgotCountdown.value <= 0 &&
        passwordVerificationCountdown.value <= 0 &&
        countdownTimer
      ) {
        clearInterval(countdownTimer);
        countdownTimer = null;
      }
    }, 1000);
  }
}

function codeRetryDelay(err: unknown): number {
  if (!(err instanceof D2ApiError)) return 1; // No response: the server will check the previous send on retry.
  if (['resend_too_soon', 'email_delivery_failed'].includes(err.code)) return err.retryAfterSeconds ?? 1;
  return err.code === 'INVALID_JSON_RESPONSE' || err.status >= 500 ? 1 : 0;
}

function sendButtonLabel(countdown: number, hasSent: boolean): string {
  if (countdown > 0) return t('shell.auth.code.resendIn', { seconds: countdown });
  return hasSent ? t('shell.auth.code.resend') : t('shell.auth.code.send');
}

const loginPasswordRules = computed<FormRules>(() => ({
  email: [
    { required: true, message: t('shell.auth.validation.emailRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => isValidEmail(val || ''),
      message: t('shell.auth.validation.emailInvalid'),
      trigger: 'blur'
    }
  ],
  password: [
    { required: true, message: t('shell.auth.validation.passwordRequired'), trigger: ['blur', 'input'] }
  ]
}));

const loginCodeRules = computed<FormRules>(() => ({
  email: [
    { required: true, message: t('shell.auth.validation.emailRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => isValidEmail(val || ''),
      message: t('shell.auth.validation.emailInvalid'),
      trigger: 'blur'
    }
  ],
  code: [
    { required: true, message: t('shell.auth.validation.codeRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => /^\d{6}$/.test((val || '').trim()),
      message: t('shell.auth.validation.codeDigits'),
      trigger: 'blur'
    }
  ]
}));

const forgotRules = computed<FormRules>(() => ({
  email: [
    { required: true, message: t('shell.auth.validation.registeredEmailRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => isValidEmail(val || ''),
      message: t('shell.auth.validation.emailInvalid'),
      trigger: 'blur'
    }
  ],
  code: [
    { required: true, message: t('shell.auth.validation.codeRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => /^\d{6}$/.test((val || '').trim()),
      message: t('shell.auth.validation.codeSixDigits'),
      trigger: 'blur'
    }
  ],
  newPassword: [
    { required: true, message: t('shell.auth.validation.newPasswordRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => realPlatform ? validPlatformPassword(val || '') : (val || '').length >= 8,
      message: realPlatform ? t('shell.auth.validation.passwordBytes') : t('shell.auth.validation.newPasswordMin'),
      trigger: ['blur', 'input']
    }
  ],
  confirmPassword: [
    { required: true, message: t('shell.auth.validation.confirmPasswordRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => val === forgotModel.newPassword,
      message: t('shell.auth.validation.passwordMismatch'),
      trigger: ['blur', 'input']
    }
  ]
}));

const registerRules = computed<FormRules>(() => ({
  name: [
    { required: true, message: t('shell.auth.validation.nameRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => {
        const len = (val || '').trim().length;
        return len >= 1 && len <= 40;
      },
      message: t('shell.auth.validation.nameLength'),
      trigger: 'blur'
    }
  ],
  email: [
    { required: true, message: t('shell.auth.validation.emailRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => isValidEmail(val || ''),
      message: t('shell.auth.validation.emailInvalid'),
      trigger: 'blur'
    }
  ],
  code: [
    { required: true, whitespace: true, message: t('shell.auth.validation.registerCodeRequired'), trigger: 'submit' },
    {
      validator: (_rule, val: string) => !val?.trim() || /^\d{6}$/.test(val.trim()),
      message: t('shell.auth.validation.codeSixDigits'),
      trigger: 'submit'
    }
  ],
  password: [
    { required: !realPlatform || !registrationNeedsCode.value, message: t('shell.auth.validation.setPasswordRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => realPlatform ? ((!val && registrationNeedsCode.value) || validPlatformPassword(val || '')) : (val || '').length >= 8,
      message: realPlatform ? t('shell.auth.validation.passwordBytes') : t('shell.auth.validation.passwordMin'),
      trigger: ['blur', 'input']
    }
  ]
}));

const mockGoogleRules = computed<FormRules>(() => ({
  email: [
    { required: true, message: t('shell.auth.validation.googleEmailRequired'), trigger: ['blur', 'input'] },
    {
      validator: (_rule, val: string) => isValidEmail(val || ''),
      message: t('shell.auth.validation.emailInvalid'),
      trigger: 'blur'
    }
  ],
  name: [
    { required: true, message: t('shell.auth.validation.displayNameRequired'), trigger: ['blur', 'input'] }
  ]
}));

function handleTabChange(val: string | number) {
  if (isSubmitting.value) return;
  userChangedTab = true;
  clearPasswordVerification();
  activeTab.value = val === 'register' ? 'register' : 'login';
  authError.value = '';
  authSuccess.value = '';
}

function switchLoginMethod(method: 'password' | 'code' | 'forgot') {
  if (isSubmitting.value || (method !== 'password' && !codeEnabled.value)) return;
  clearPasswordVerification();
  if (method === 'forgot' && !forgotModel.email.trim() && loginPasswordModel.email.trim()) {
    forgotModel.email = loginPasswordModel.email.trim();
  } else if (method === 'code' && !loginCodeModel.email.trim() && loginPasswordModel.email.trim()) {
    loginCodeModel.email = loginPasswordModel.email.trim();
  }
  loginMethod.value = method;
  authError.value = '';
  if (method !== 'password') {
    authSuccess.value = '';
  }
}

function completeSession(session: AuthSessionResponse, entry?: 'registration') {
  if (session.token) {
    setAuthToken(session.token);
  }
  emit('authenticated', session, entry);
}

async function handleSendVerificationCode(purpose: 'register' | 'login' | 'reset_password') {
  const email = (
    purpose === 'register'
      ? registerModel.email
      : purpose === 'login'
        ? loginCodeModel.email
        : forgotModel.email
  ).trim();
  if (!email || !isValidEmail(email)) {
    authError.value = t('shell.auth.error.emailBeforeCode');
    return;
  }
  const activeCd =
    purpose === 'register'
      ? registerCountdown.value
      : purpose === 'login'
        ? loginCountdown.value
        : forgotCountdown.value;
  if (sendingPurpose.value !== null || activeCd > 0) return;

  authError.value = '';
  authSuccess.value = '';
  sendingPurpose.value = purpose;
  try {
    const res = await authApi.sendEmailCode({ email, purpose });
    startCountdown(purpose, res.resendAfterSeconds ?? 1);
    if (purpose === 'register') {
      registerDebugCode.value = res.debugCode || '';
      registerCodeField.value?.restoreValidation();
    } else if (purpose === 'login') {
      loginDebugCode.value = res.debugCode || '';
    } else {
      forgotDebugCode.value = res.debugCode || '';
    }
    if (purpose !== 'register') message.success(t('shell.auth.success.codeSent', { email: res.email, minutes: Math.floor((res.expiresInSeconds || 300) / 60) }));
  } catch (err) {
    const retry = codeRetryDelay(err);
    if (retry > 0) startCountdown(purpose, retry, false);
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.sendCodeFailed');
  } finally {
    sendingPurpose.value = null;
  }
}

async function handleEmailPasswordLogin(resend = false) {
  if (isSubmitting.value || ((resend || !passwordVerification.value) && passwordVerificationCountdown.value > 0)) return;
  authError.value = '';
  authSuccess.value = '';
  const challenge = resend ? null : passwordVerification.value;
  const code = passwordVerificationCode.value.trim();
  if (challenge && !/^\d{6}$/.test(code)) {
    authError.value = t('shell.auth.validation.codeSixDigits');
    return;
  }
  isSubmitting.value = true;
  const controller = new AbortController();
  passwordLoginAbort = controller;
  const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(20000)]);
  let validated = false;
  try {
    await loginPasswordFormRef.value?.validate();
    if (controller.signal.aborted) return;
    validated = true;
    const credentials = { email: loginPasswordModel.email.trim(), password: loginPasswordModel.password };
    let session: AuthSessionResponse;
    if (realPlatform) {
      const result = await platformAuth.loginWithEmail({
        ...credentials,
        ...(challenge ? {code, challenge_id: challenge.challenge_id} : {}),
      }, signal);
      if (controller.signal.aborted) return;
      if (result.verification) {
        passwordVerification.value = result.verification;
        passwordVerificationCode.value = '';
        startCountdown('verify_login', result.verification.resend_after ?? 1);
        return;
      }
      session = result.session;
    } else {
      session = await authApi.loginWithEmail(credentials) as AuthSessionResponse;
    }
    if (controller.signal.aborted) return;
    void storePasswordCredential(credentials.email, credentials.password, session.user.name);
    message.success(t('shell.auth.success.welcomeBack', { name: session.user.name }));
    clearPasswordVerification();
    completeSession(session);
  } catch (err) {
    if (!validated || controller.signal.aborted) return;
    if (err instanceof D2ApiError && ['invalid_credentials', 'login_verification_changed', 'email_code_disabled'].includes(err.code)) {
      clearPasswordVerification();
    }
    const retry = !challenge ? codeRetryDelay(err) : 0;
    if (retry > 0) startCountdown('verify_login', retry, false);
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.loginFailed');
  } finally {
    passwordLoginAbort = undefined;
    isSubmitting.value = false;
  }
}

async function handleEmailCodeLogin() {
  authError.value = '';
  authSuccess.value = '';
  try {
    await loginCodeFormRef.value?.validate();
  } catch {
    return;
  }
  isSubmitting.value = true;
  try {
    const session = await authApi.loginWithEmailCode({
      email: loginCodeModel.email.trim(),
      code: loginCodeModel.code.trim()
    });
    message.success(t('shell.auth.success.welcomeBack', { name: session.user.name }));
    completeSession(session);
  } catch (err) {
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.codeLoginFailed');
  } finally {
    isSubmitting.value = false;
  }
}

async function handleResetPassword() {
  authError.value = '';
  authSuccess.value = '';
  try {
    await forgotFormRef.value?.validate();
  } catch {
    return;
  }
  isSubmitting.value = true;
  try {
    const submittedEmail = forgotModel.email.trim();
    const submittedPassword = forgotModel.newPassword;
    const res = await authApi.resetPassword({
      email: submittedEmail,
      code: forgotModel.code.trim(),
      newPassword: submittedPassword
    });
    const resolvedEmail = res.email || submittedEmail;
    void storePasswordCredential(resolvedEmail, submittedPassword);
    if (realPlatform) emit('session-invalidated');
    loginPasswordModel.email = resolvedEmail;
    loginPasswordModel.password = '';
    forgotModel.code = '';
    forgotDebugCode.value = '';
    forgotCountdown.value = 0;
    hasSentForgotCode.value = false;
    loginMethod.value = 'password';
    void nextTick(() => {
      forgotModel.newPassword = '';
      forgotModel.confirmPassword = '';
    });
    authSuccess.value = t('shell.auth.success.passwordReset');
    message.success(t('shell.auth.success.passwordReset'));
  } catch (err) {
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.resetFailed');
  } finally {
    isSubmitting.value = false;
  }
}

async function handleRegister() {
  if (realPlatform && (!authConfig.value || configLoading.value || !registrationAvailable.value)) return;
  authError.value = '';
  authSuccess.value = '';
  try {
    await registerFormRef.value?.validate();
  } catch {
    return;
  }
  isSubmitting.value = true;
  try {
    const submittedName = registerModel.name.trim();
    const submittedEmail = registerModel.email.trim();
    const submittedPassword = registerModel.password;
    const session = await authApi.registerWithEmail({
      name: submittedName,
      email: submittedEmail,
      code: registerModel.code.trim(),
      ...(realPlatform ? { method: registrationNeedsCode.value ? 'code' as const : 'password' as const, ...(props.referralCode ? { referral_code: props.referralCode } : {}) } : {}),
      password: submittedPassword
    });
    if (submittedPassword) {
      void storePasswordCredential(submittedEmail, submittedPassword, session.user.name || submittedName);
    }
    message.success(realPlatform && session.user.isPlatformAdmin ? t('shell.auth.success.registeredAdmin') : t('shell.auth.success.registered'));
    completeSession(session, 'registration');
  } catch (err) {
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.registerFailed');
  } finally {
    isSubmitting.value = false;
  }
}

function getOAuthRedirectUri(): string {
  return `${window.location.origin}${window.location.pathname}`;
}

async function handleGoogleOAuthLogin() {
  if (realPlatform || isStartingGoogleOAuth.value || isSubmitting.value) return;
  authError.value = '';
  authSuccess.value = '';
  isStartingGoogleOAuth.value = true;
  try {
    const redirectUri = getOAuthRedirectUri();
    const res = await authApi.getGoogleOAuthUrl(redirectUri);
    if (res.isMock) {
      pendingGoogleState.value = res.state;
      pendingGoogleRedirectUri.value = redirectUri;
      showMockGoogleModal.value = true;
      return;
    }
    window.location.assign(res.authorizeUrl);
  } catch (err) {
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.googleStartFailed');
  } finally {
    isStartingGoogleOAuth.value = false;
  }
}

async function confirmMockGoogleConsent() {
  try {
    await mockGoogleFormRef.value?.validate();
  } catch {
    return;
  }
  isConfirmingMockGoogle.value = true;
  authError.value = '';
  try {
    const code = `gauth_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;
    const session = await authApi.exchangeGoogleOAuthCallback({
      code,
      state: pendingGoogleState.value,
      redirectUri: pendingGoogleRedirectUri.value || getOAuthRedirectUri(),
      mockAccount: {
        email: mockGoogleModel.email.trim(),
        name: mockGoogleModel.name.trim()
      }
    });
    showMockGoogleModal.value = false;
    message.success(t('shell.auth.success.googleSignedIn', { email: session.user.email }));
    completeSession(session);
  } catch (err) {
    authError.value = err instanceof Error ? err.message : t('shell.auth.error.googleLoginFailed');
  } finally {
    isConfirmingMockGoogle.value = false;
  }
}

function cancelMockGoogleConsent() {
  showMockGoogleModal.value = false;
  pendingGoogleState.value = '';
}

function cleanOAuthParamsFromUrl() {
  if (typeof window === 'undefined') return;
  const url = new URL(window.location.href);
  const keysToDelete = ['code', 'state', 'scope', 'authuser', 'prompt', 'error', 'error_description', 'mock_google_oauth'];
  let changed = false;
  for (const key of keysToDelete) {
    if (url.searchParams.has(key)) {
      url.searchParams.delete(key);
      changed = true;
    }
  }
  if (changed) {
    const nextUrl = `${url.pathname}${url.search}${url.hash}`;
    window.history.replaceState(null, '', nextUrl);
  }
}

async function checkAndConsumeOAuthCallbackOnMount() {
  if (realPlatform || typeof window === 'undefined') return;
  const params = new URLSearchParams(window.location.search);
  const oauthError = params.get('error');
  const code = params.get('code');
  const state = params.get('state');

  if (oauthError) {
    const desc = params.get('error_description');
    authError.value = desc ? t('shell.auth.error.googleIncompleteWithDesc', { desc }) : t('shell.auth.error.googleCancelled');
    cleanOAuthParamsFromUrl();
    return;
  }

  if (code && state) {
    isProcessingOAuthCallback.value = true;
    authError.value = '';
    try {
      const session = await authApi.exchangeGoogleOAuthCallback({
        code,
        state,
        redirectUri: getOAuthRedirectUri()
      });
      cleanOAuthParamsFromUrl();
      message.success(t('shell.auth.success.googleSignedIn', { email: session.user.email }));
      completeSession(session);
    } catch (err) {
      cleanOAuthParamsFromUrl();
      authError.value = err instanceof Error ? err.message : t('shell.auth.error.googleCallbackFailed');
    } finally {
      isProcessingOAuthCallback.value = false;
    }
  }
}

onMounted(() => {
  void loadAuthConfig();
  checkAndConsumeOAuthCallbackOnMount();
});

onUnmounted(() => {
  passwordLoginAbort?.abort();
  if (countdownTimer) {
    clearInterval(countdownTimer);
    countdownTimer = null;
  }
});
</script>

<template>
  <div class="auth-page">
    <div class="auth-card">
      <div class="auth-brand-header">
        <div class="auth-brand-row">
          <div class="auth-brand-identity">
            <img src="/brand/mark.svg" class="auth-brand-mark" alt="" aria-hidden="true" />
            <span class="auth-brand-name">{{ t('common.brand.short') }}</span>
            <span class="auth-brand-badge">{{ t('common.brand.descriptor') }}</span>
          </div>
          <LanguageSwitcher variant="pill" compact />
        </div>
        <h1 class="auth-title">
          {{ activeTab === 'register' ? (initialAdminSetup ? t('shell.auth.title.adminSetup') : t('shell.auth.title.register')) : (loginMethod === 'forgot' ? t('shell.auth.title.forgot') : t('shell.auth.title.login')) }}
        </h1>
        <p class="auth-subtitle">
          {{
            activeTab === 'register'
              ? (initialAdminSetup ? t('shell.auth.subtitle.adminSetup') : t('shell.auth.subtitle.register'))
              : loginMethod === 'forgot'
                ? t('shell.auth.subtitle.forgot')
                : (realPlatform ? (codeEnabled ? t('shell.auth.subtitle.loginCodeOrPassword') : t('shell.auth.subtitle.loginPasswordOnly')) : t('shell.auth.subtitle.loginDemo'))
          }}
        </p>
      </div>

      <NAlert v-if="isProcessingOAuthCallback" type="info" :show-icon="true" class="auth-alert">
        {{ t('shell.auth.alert.oauthChecking') }}
      </NAlert>

      <NAlert v-else-if="authError" type="error" :show-icon="true" closable class="auth-alert" @close="authError = ''">
        {{ authError }}
      </NAlert>

      <NAlert v-else-if="authSuccess" type="success" :show-icon="true" closable class="auth-alert" @close="authSuccess = ''">
        {{ authSuccess }}
      </NAlert>

      <NAlert v-if="realPlatform && !configLoading && !authConfig" type="warning"><NButton text @click="loadAuthConfig">{{ t('shell.auth.alert.retryConfig') }}</NButton></NAlert>
      <NAlert v-if="initialAdminSetup && registrationAvailable" type="info" :show-icon="true" class="auth-alert">
        {{ t('shell.auth.alert.adminSetupBanner') }}
      </NAlert>
      <NAlert v-if="realPlatform && authConfig && activeTab === 'register' && !registrationAvailable" type="warning">{{ t('shell.auth.alert.registrationUnavailable') }}</NAlert>
      <NTabs
        :value="activeTab"
        type="segment"
        animated
        class="auth-mode-tabs"
        @update:value="handleTabChange"
      >
        <NTabPane name="login" :tab="t('shell.auth.tab.login')">
          <NForm
            v-if="loginMethod === 'password'"
            id="kiko-login-form"
            ref="loginPasswordFormRef"
            name="login"
            method="post"
            action="/login"
            :model="loginPasswordModel"
            :rules="loginPasswordRules"
            label-placement="top"
            :show-require-mark="false"
            class="auth-form"
            @submit.prevent="handleEmailPasswordLogin()"
          >
            <NFormItem :label="t('shell.auth.field.email')" path="email">
              <NInput
                v-model:value="loginPasswordModel.email"
                :readonly="isSubmitting || Boolean(passwordVerification)"
                :class="{ 'is-locked-input': Boolean(passwordVerification) }"
                placeholder="name@company.com"
                size="large"
                :input-props="{ id: 'kiko-login-email', name: 'username', type: 'email', autocomplete: 'username', autocapitalize: 'none', spellcheck: false }"
              />
            </NFormItem>

            <NFormItem :label="t('shell.auth.field.password')" path="password">
              <NInput
                v-model:value="loginPasswordModel.password"
                :readonly="isSubmitting || Boolean(passwordVerification)"
                :class="{ 'is-locked-input': Boolean(passwordVerification) }"
                type="password"
                show-password-on="click"
                :placeholder="t('shell.auth.placeholder.password')"
                size="large"
                :input-props="{ id: 'kiko-login-password', name: 'password', autocomplete: 'current-password' }"
              />
            </NFormItem>

            <NFormItem v-if="passwordVerification" :label="t('shell.auth.field.code')">
              <div class="verify-code-row">
                <NInput
                  v-model:value="passwordVerificationCode"
                  :placeholder="t('shell.auth.placeholder.codeShort')"
                  size="large"
                  maxlength="6"
                  class="verify-code-input"
                  :readonly="isSubmitting"
                  :input-props="{ id: 'kiko-login-otp', name: 'one-time-code', inputmode: 'numeric', autocomplete: 'one-time-code', autofocus: true }"
                />
                <NButton
                  size="large"
                  attr-type="button"
                  class="send-code-btn"
                  :disabled="passwordVerificationCountdown > 0 || isSubmitting"
                  @click="handleEmailPasswordLogin(true)"
                >
                  {{ sendButtonLabel(passwordVerificationCountdown, true) }}
                </NButton>
              </div>
            </NFormItem>

            <div class="auth-method-row">
              <button v-if="passwordVerification" type="button" class="auth-link-btn" :disabled="isSubmitting" @click="clearPasswordVerification(); authError = ''">
                {{ t('shell.auth.link.editCredentials') }}
              </button>
              <button v-if="codeEnabled && !passwordVerification" type="button" class="auth-link-btn" @click="switchLoginMethod('code')">
                {{ t('shell.auth.link.useCodeLogin') }}
              </button>
              <button v-if="codeEnabled" type="button" class="auth-link-btn" @click="switchLoginMethod('forgot')">
                {{ t('shell.auth.link.forgotPassword') }}
              </button>
            </div>

            <NButton
              type="primary"
              attr-type="submit"
              size="large"
              block
              :loading="isSubmitting"
              :disabled="isProcessingOAuthCallback || configLoading || (realPlatform && !authConfig) || (!passwordVerification && passwordVerificationCountdown > 0)"
            >
              {{ !passwordVerification && passwordVerificationCountdown > 0 ? sendButtonLabel(passwordVerificationCountdown, false) : t('shell.auth.submit.login') }}
            </NButton>
          </NForm>

          <NForm
            v-else-if="loginMethod === 'code'"
            id="kiko-code-login-form"
            ref="loginCodeFormRef"
            name="code-login"
            method="post"
            action="/login"
            :model="loginCodeModel"
            :rules="loginCodeRules"
            label-placement="top"
            :show-require-mark="false"
            class="auth-form"
            @submit.prevent="handleEmailCodeLogin"
          >
            <NFormItem :label="t('shell.auth.field.email')" path="email">
              <NInput
                v-model:value="loginCodeModel.email"
                placeholder="name@company.com"
                size="large"
                :input-props="{ id: 'kiko-code-login-email', name: 'username', type: 'email', autocomplete: 'username', autocapitalize: 'none', spellcheck: false }"
              />
            </NFormItem>

            <NFormItem :label="t('shell.auth.field.code')" path="code">
              <div class="verify-code-row">
                <NInput
                  v-model:value="loginCodeModel.code"
                  :placeholder="t('shell.auth.placeholder.codeShort')"
                  size="large"
                  maxlength="6"
                  class="verify-code-input"
                  :input-props="{ id: 'kiko-code-login-otp', name: 'one-time-code', inputmode: 'numeric', autocomplete: 'one-time-code' }"
                />
                <NButton
                  size="large"
                  attr-type="button"
                  class="send-code-btn"
                  :loading="sendingPurpose === 'login'"
                  :disabled="loginCountdown > 0 || sendingPurpose !== null || isSubmitting"
                  @click="handleSendVerificationCode('login')"
                >
                  {{ sendButtonLabel(loginCountdown, hasSentLoginCode) }}
                </NButton>
              </div>
            </NFormItem>

            <NAlert v-if="isDevMode && loginDebugCode" type="info" :show-icon="true" class="debug-code-alert">
              <div class="debug-code-row">
                <span>{{ t('shell.auth.code.debugLabel') }}<strong class="tabular-num mono-code">{{ loginDebugCode }}</strong></span>
                <button type="button" class="auth-link-btn" @click="loginCodeModel.code = loginDebugCode">{{ t('shell.auth.code.debugFill') }}</button>
              </div>
            </NAlert>

            <div class="auth-method-row">
              <button type="button" class="auth-link-btn" @click="switchLoginMethod('password')">
                {{ t('shell.auth.link.backToPassword') }}
              </button>
              <button v-if="codeEnabled" type="button" class="auth-link-btn" @click="switchLoginMethod('forgot')">
                {{ t('shell.auth.link.forgotPassword') }}
              </button>
            </div>

            <NButton
              type="primary"
              attr-type="submit"
              size="large"
              block
              :loading="isSubmitting"
              :disabled="isProcessingOAuthCallback || configLoading || (realPlatform && !authConfig)"
            >
              {{ t('shell.auth.submit.codeLogin') }}
            </NButton>
          </NForm>

          <NForm
            v-else
            id="kiko-reset-password-form"
            ref="forgotFormRef"
            name="reset-password"
            method="post"
            action="/login"
            :model="forgotModel"
            :rules="forgotRules"
            label-placement="top"
            :show-require-mark="true"
            class="auth-form"
            @submit.prevent="handleResetPassword"
          >
            <NFormItem :label="t('shell.auth.field.registeredEmail')" path="email">
              <NInput
                v-model:value="forgotModel.email"
                :readonly="isSubmitting"
                placeholder="name@company.com"
                size="large"
                :input-props="{ id: 'kiko-reset-email', name: 'username', type: 'email', autocomplete: 'username', autocapitalize: 'none', spellcheck: false }"
              />
            </NFormItem>

            <NFormItem :label="t('shell.auth.field.code')" path="code">
              <div class="verify-code-row">
                <NInput
                  v-model:value="forgotModel.code"
                  :readonly="isSubmitting"
                  :placeholder="t('shell.auth.placeholder.codeInput')"
                  size="large"
                  maxlength="6"
                  class="verify-code-input"
                  :input-props="{ id: 'kiko-reset-otp', name: 'one-time-code', inputmode: 'numeric', autocomplete: 'one-time-code' }"
                />
                <NButton
                  size="large"
                  attr-type="button"
                  class="send-code-btn"
                  :loading="sendingPurpose === 'reset_password'"
                  :disabled="forgotCountdown > 0 || sendingPurpose !== null || isSubmitting"
                  @click="handleSendVerificationCode('reset_password')"
                >
                  {{ sendButtonLabel(forgotCountdown, hasSentForgotCode) }}
                </NButton>
              </div>
            </NFormItem>

            <NAlert v-if="isDevMode && forgotDebugCode" type="info" :show-icon="true" class="debug-code-alert">
              <div class="debug-code-row">
                <span>{{ t('shell.auth.code.debugLabel') }}<strong class="tabular-num mono-code">{{ forgotDebugCode }}</strong></span>
                <button type="button" class="auth-link-btn" @click="forgotModel.code = forgotDebugCode">{{ t('shell.auth.code.debugFill') }}</button>
              </div>
            </NAlert>

            <NFormItem :label="t('shell.auth.field.newPassword')" path="newPassword">
              <NInput
                v-model:value="forgotModel.newPassword"
                :readonly="isSubmitting"
                type="password"
                show-password-on="click"
                :placeholder="realPlatform ? t('shell.auth.placeholder.passwordBytes') : t('shell.auth.placeholder.passwordMin')"
                size="large"
                :input-props="{ id: 'kiko-reset-new-password', name: 'new-password', autocomplete: 'new-password' }"
              />
            </NFormItem>

            <NFormItem :label="t('shell.auth.field.confirmPassword')" path="confirmPassword">
              <NInput
                v-model:value="forgotModel.confirmPassword"
                :readonly="isSubmitting"
                type="password"
                show-password-on="click"
                :placeholder="t('shell.auth.placeholder.confirmPassword')"
                size="large"
                :input-props="{ id: 'kiko-reset-confirm-password', name: 'confirm-password', autocomplete: 'new-password' }"
              />
            </NFormItem>

            <div class="auth-method-row">
              <button type="button" class="auth-link-btn" @click="switchLoginMethod('password')">
                {{ t('shell.auth.link.backToPassword') }}
              </button>
              <button v-if="codeEnabled" type="button" class="auth-link-btn" @click="switchLoginMethod('code')">
                {{ t('shell.auth.link.switchToCode') }}
              </button>
            </div>

            <NButton
              type="primary"
              attr-type="submit"
              size="large"
              block
              :loading="isSubmitting"
              :disabled="isProcessingOAuthCallback || configLoading || (realPlatform && !authConfig)"
            >
              {{ t('shell.auth.submit.resetPassword') }}
            </NButton>
          </NForm>
        </NTabPane>

        <NTabPane name="register" :tab="t('shell.auth.tab.register')">
          <NForm
            id="kiko-register-form"
            ref="registerFormRef"
            name="register"
            method="post"
            action="/register"
            :model="registerModel"
            :rules="registerRules"
            label-placement="top"
            :show-require-mark="true"
            class="auth-form"
            @submit.prevent="handleRegister"
          >
            <NFormItem :label="t('shell.auth.field.name')" path="name">
              <NInput
                v-model:value="registerModel.name"
                :readonly="isSubmitting"
                :placeholder="t('shell.auth.placeholder.name')"
                size="large"
                :input-props="{ id: 'kiko-register-name', name: 'display_name', autocomplete: 'name' }"
              />
            </NFormItem>

            <NFormItem :label="t('shell.auth.field.email')" path="email">
              <NInput
                v-model:value="registerModel.email"
                :readonly="isSubmitting"
                placeholder="name@company.com"
                size="large"
                :input-props="{ id: 'kiko-register-email', name: 'username', type: 'email', autocomplete: 'username', autocapitalize: 'none', spellcheck: false }"
              />
            </NFormItem>

            <NFormItem v-if="registrationNeedsCode" ref="registerCodeField" :label="t('shell.auth.field.code')" path="code">
              <div class="verify-code-row">
                <NInput
                  v-model:value="registerModel.code"
                  :readonly="isSubmitting"
                  :placeholder="t('shell.auth.placeholder.codeInput')"
                  size="large"
                  maxlength="6"
                  class="verify-code-input"
                  :input-props="{ id: 'kiko-register-otp', name: 'one-time-code', inputmode: 'numeric', autocomplete: 'one-time-code' }"
                />
                <NButton
                  size="large"
                  attr-type="button"
                  class="send-code-btn"
                  :loading="sendingPurpose === 'register'"
                  :disabled="!isValidEmail(registerModel.email) || registerCountdown > 0 || sendingPurpose !== null || isSubmitting"
                  @click="handleSendVerificationCode('register')"
                >
                  {{ sendButtonLabel(registerCountdown, hasSentRegisterCode) }}
                </NButton>
              </div>
            </NFormItem>

            <NAlert v-if="isDevMode && registerDebugCode" type="info" :show-icon="true" class="debug-code-alert">
              <div class="debug-code-row">
                <span>{{ t('shell.auth.code.debugLabel') }}<strong class="tabular-num mono-code">{{ registerDebugCode }}</strong></span>
                <button type="button" class="auth-link-btn" @click="registerModel.code = registerDebugCode">{{ t('shell.auth.code.debugFill') }}</button>
              </div>
            </NAlert>

            <NFormItem :label="realPlatform && registrationNeedsCode ? t('shell.auth.field.setPasswordOptional') : t('shell.auth.field.setPassword')" path="password">
              <NInput
                v-model:value="registerModel.password"
                :readonly="isSubmitting"
                type="password"
                show-password-on="click"
                :placeholder="realPlatform ? t('shell.auth.placeholder.passwordBytes') : t('shell.auth.placeholder.passwordMin')"
                size="large"
                :input-props="{ id: 'kiko-register-password', name: 'password', autocomplete: 'new-password' }"
              />
            </NFormItem>

            <NButton
              type="primary"
              attr-type="submit"
              size="large"
              block
              :loading="isSubmitting"
              :disabled="isProcessingOAuthCallback || configLoading || (realPlatform && !authConfig) || !registrationAvailable"
            >
              {{ t('shell.auth.submit.register') }}
            </NButton>
          </NForm>
        </NTabPane>
      </NTabs>

      <NDivider class="auth-divider">{{ t('shell.auth.oauth.divider') }}</NDivider>

      <div class="oauth-section">
        <NButton
          block
          size="large"
          class="google-oauth-btn"
          :loading="isStartingGoogleOAuth || isProcessingOAuthCallback"
          :disabled="realPlatform || isSubmitting"
          @click="handleGoogleOAuthLogin"
        >
          <template #icon>
            <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true">
              <path fill="#4285F4" d="M23.49 12.27c0-.79-.07-1.54-.2-2.27H12v4.3h6.46a5.52 5.52 0 0 1-2.4 3.62v3h3.88c2.27-2.09 3.55-5.17 3.55-8.65Z" />
              <path fill="#34A853" d="M12 24c3.24 0 5.95-1.07 7.94-2.91l-3.88-3c-1.07.72-2.44 1.15-4.06 1.15-3.12 0-5.77-2.11-6.72-4.95H1.28v3.11A12 12 0 0 0 12 24Z" />
              <path fill="#FBBC05" d="M5.28 14.29A7.2 7.2 0 0 1 4.9 12c0-.8.14-1.57.38-2.29V6.6H1.28A12 12 0 0 0 0 12c0 1.94.46 3.77 1.28 5.4l4-3.11Z" />
              <path fill="#EA4335" d="M12 4.75c1.76 0 3.34.61 4.58 1.8l3.44-3.44C17.95 1.19 15.24 0 12 0A12 12 0 0 0 1.28 6.6l4 3.11C6.23 6.86 8.88 4.75 12 4.75Z" />
            </svg>
          </template>
          {{ realPlatform ? t('shell.auth.oauth.googleUnavailable') : t('shell.auth.oauth.googleContinue') }}
        </NButton>
      </div>

      <div class="auth-footer-note">
        <div>{{ t('shell.auth.footer.inviteNote') }}</div>
        <nav class="auth-public-links" :aria-label="t('shell.auth.footer.publicLinksAria')">
          <a :href="docsUrl()">{{ t('common.links.docs') }}</a>
          <span aria-hidden="true">·</span>
          <a :href="blogUrl()">{{ t('common.links.blog') }}</a>
          <span aria-hidden="true">·</span>
          <a :href="isZh ? docsUrl('', 'en-US') : docsUrl('', 'zh-CN')">{{ isZh ? t('common.lang.en') : t('common.lang.zh') }}</a>
          <span aria-hidden="true">·</span>
          <a href="https://github.com/unrealm-ai/kikoteam" target="_blank" rel="noopener noreferrer">{{ t('common.links.github') }}</a>
        </nav>
      </div>
    </div>

    <!-- Google OAuth 本地授权选择弹窗 (仅当后端返回 isMock 时触发) -->
    <NModal
      v-model:show="showMockGoogleModal"
      preset="card"
      :title="t('shell.auth.oauth.mockTitle')"
      style="width: min(440px, 94vw);"
      :mask-closable="true"
    >
      <div class="google-picker-body">
        <p class="google-picker-desc">
          {{ t('shell.auth.oauth.mockDesc') }}
        </p>

        <NForm
          ref="mockGoogleFormRef"
          :model="mockGoogleModel"
          :rules="mockGoogleRules"
          label-placement="top"
          :show-require-mark="false"
        >
          <NFormItem :label="t('shell.auth.oauth.mockEmail')" path="email">
            <NInput v-model:value="mockGoogleModel.email" placeholder="user@gmail.com" />
          </NFormItem>
          <NFormItem :label="t('shell.auth.oauth.mockName')" path="name">
            <NInput v-model:value="mockGoogleModel.name" placeholder="Alex Chen" />
          </NFormItem>
        </NForm>
      </div>

      <template #footer>
        <div class="google-modal-footer">
          <NButton @click="cancelMockGoogleConsent">{{ t('shell.auth.oauth.mockCancel') }}</NButton>
          <NButton type="primary" :loading="isConfirmingMockGoogle" @click="confirmMockGoogleConsent">
            {{ t('shell.auth.oauth.mockConfirm') }}
          </NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.auth-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 16px;
  background: var(--id-bg-canvas);
  color: var(--id-text-primary);
  font-family: var(--id-font-sans);
}

.auth-card {
  width: min(440px, 100%);
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
  padding: 24px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.auth-brand-header {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.auth-brand-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.auth-brand-identity {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}

.auth-brand-mark {
  width: 24px;
  height: 24px;
  display: block;
  object-fit: contain;
}

.auth-brand-name {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--id-text-primary);
}

.auth-brand-badge {
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-secondary);
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-sm);
  padding: 2px 8px;
}

.auth-title {
  margin: 4px 0 0;
  font-size: 20px;
  line-height: 28px;
  font-weight: 600;
  color: var(--id-text-primary);
}

.auth-subtitle {
  margin: 0;
  font-size: 13px;
  line-height: 20px;
  color: var(--id-text-secondary);
}

.auth-alert {
  margin: 0;
}

.oauth-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.google-oauth-btn {
  font-weight: 500;
}

.auth-divider {
  margin: 0;
  font-size: 12px;
  color: var(--id-text-muted);
}

.auth-mode-tabs :deep(.n-tabs-pane-wrapper) {
  padding-top: 12px;
}

.auth-form {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.verify-code-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.verify-code-input {
  flex: 1;
  min-width: 0;
}

.verify-code-input :deep(input) {
  font-family: var(--id-font-mono);
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.08em;
}

.send-code-btn {
  flex-shrink: 0;
  min-width: 124px;
  font-variant-numeric: tabular-nums;
}

.debug-code-alert {
  margin-bottom: 12px;
}

.debug-code-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
}

.mono-code {
  font-family: var(--id-font-mono);
  color: var(--id-text-primary);
}

.auth-method-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  margin: 0 0 12px;
}

.auth-link-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 0;
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--id-accent-primary);
  cursor: pointer;
}

.auth-link-btn:hover {
  color: var(--id-accent-primary-hover);
  text-decoration: underline;
}

.auth-link-btn:focus-visible {
  outline: none;
  box-shadow: var(--id-focus-ring);
  border-radius: var(--id-radius-sm);
}

.auth-hint-row {
  margin-top: 8px;
  text-align: center;
}

.auth-hint-mono {
  font-size: 12px;
  color: var(--id-text-muted);
  font-family: var(--id-font-mono);
}

.auth-footer-note {
  font-size: 12px;
  line-height: 18px;
  color: var(--id-text-muted);
  border-top: 1px solid var(--id-border-hairline);
  padding-top: 12px;
}

.auth-public-links {
  margin-top: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
}

.auth-public-links a {
  color: var(--id-text-secondary);
  text-decoration: none;
}

.auth-public-links a:hover {
  color: var(--id-accent-primary);
  text-decoration: underline;
}

.google-picker-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.google-picker-desc {
  margin: 0;
  font-size: 13px;
  line-height: 20px;
  color: var(--id-text-secondary);
}

.google-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.auth-form .is-locked-input :deep(.n-input__input-el) {
  opacity: 0.72;
  cursor: default;
}

@media (max-width: 640px) {
  .auth-page {
    padding: 16px 12px;
    align-items: flex-start;
  }

  .auth-card {
    padding: 20px 16px;
  }

  .verify-code-row {
    flex-wrap: wrap;
  }

  .send-code-btn {
    width: 100%;
  }
}
</style>
