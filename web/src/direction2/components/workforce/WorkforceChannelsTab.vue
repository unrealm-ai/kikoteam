<script setup lang="ts">
import { copyText } from '../../utils/clipboard';
import WorkforceConnectionStatus from './WorkforceConnectionStatus.vue';
import WorkforceStatusHelp from './WorkforceStatusHelp.vue';
import WorkforceWecomContactPermission from './WorkforceWecomContactPermission.vue';
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal,
  NQrCode, NRadio, NRadioGroup, NSlider, NSpace, NSwitch,
  NTab, NTabs, NTag, useMessage
} from 'naive-ui';
import D2ChannelLogo from '../D2ChannelLogo.vue';
import FeishuRegistrationQr from '../FeishuRegistrationQr.vue';
import WorkforceGroupPolicies from './WorkforceGroupPolicies.vue';
import { useWorkforcePorts } from '../../api/workforce-ports';
import { activeWorkspaceId } from '../../api/client';
import { realPlatform } from '../../api/platform';
import type { ChannelRebindImpact } from '../../api/feishu';
import { beginWeComRegistration } from '../../api/wecom-registration';
import { buildManualCredPayload, validateManualCredentials } from '../../utils/workforce';
import { listSeparator, t } from '../../i18n';
import {
  type ChannelDirectoryUser,
  type ChannelQrRegistrationSession,
  type DigitalEmployee,
  type EmployeeChannelBinding,
  type FeishuRegexTemplateItem,
  type FeishuTriggerRule,
  type PlatformType
} from '../../types';

const { workforceApi } = useWorkforcePorts();

const props = withDefaults(defineProps<{
  canManage?: boolean;
  employee: DigitalEmployee;
  savedEmployee: DigitalEmployee | null;
  activeChannelPlatform: PlatformType;
  isActiveTab: boolean;
  retryingChannel?: PlatformType | undefined;
  directoryUsers: ChannelDirectoryUser[];
  platformCandidateGroups: Record<PlatformType, string[]>;
  feishuRegexTemplates: FeishuRegexTemplateItem[];
  isDevMode: boolean;
  syncModuleField: <K extends keyof DigitalEmployee>(field: K, value: DigitalEmployee[K]) => Promise<boolean>;
  syncServerFieldIntoSnapshot: <K extends keyof DigitalEmployee>(
    empId: string,
    savedRaw: DigitalEmployee,
    fields: K[]
  ) => void;
  handleOptimisticConflictError: (err: unknown) => boolean;
}>(), {canManage:true});

const emit = defineEmits<{
  'update:activeChannelPlatform': [platform: PlatformType];
  'configure-access': [];
  'retry-channel': [];
  dirty: [];
}>();

const message = useMessage();

const currentPlatform = computed({
  get: () => props.activeChannelPlatform,
  set: (v: PlatformType) => emit('update:activeChannelPlatform', v)
});

const currentChannel = computed(() =>
  props.employee.channels.find(c => c.platform === currentPlatform.value) || null
);
const channelReadError = computed(() => realPlatform ? props.employee.channelReadErrors?.[currentPlatform.value] : undefined);
const channelNeedsWhitelist = computed(() => {
  const channel = currentChannel.value;
  if (!realPlatform || !channel || channel.status === 'disabled') return false;
  const scope = channel.usageScope;
  return scope.mode === 'whitelist' && scope.whitelistMembers.length === 0 && scope.whitelistDepartments.length === 0;
});
const groupMembersAllowed = computed(() => currentChannel.value?.usageScope.groupMembersEnabled
  ?? ((props.savedEmployee ?? props.employee).unifiedAccess?.allowGroupMembers === true));

const directoryAvailability = computed(() => {
  const channel = currentChannel.value;
  if (channel?.status === 'disabled') return { label: t('workforce.channels.dirUnavailableTag'), type: 'default' } as const;
  const directory = channel?.directoryStatus;
  if (!directory) return { label: t('workforce.channels.dirUnconfirmedTag'), type: 'default' } as const;
  return directory.complete
    ? { label: t('workforce.channels.dirAvailableTag'), type: 'success' } as const
    : { label: t('workforce.channels.dirUnavailableTag'), type: 'default' } as const;
});

function directoryStatusText(channel: EmployeeChannelBinding) {
  const directory = channel.directoryStatus;
  if (channel.status === 'disabled') return t('workforce.channels.dirPaused');
  if (directory?.status === 'syncing') return t('workforce.channels.dirSyncing');
  if (directory?.complete) return t('workforce.channels.dirSynced', { users: directory.user_count, depts: directory.department_count });
  if (channel.platform === 'dingtalk' && directory?.error_code === 'directory_authorization_failed') {
    return t('workforce.channels.dirDingtalkAuthzFailed');
  }
  if (channel.platform === 'dingtalk' && directory?.error_code === 'directory_authentication_failed') {
    return t('workforce.channels.dirDingtalkAuthnFailed');
  }
  if (directory?.status === 'invalidated' || directory?.status === 'failed') return t('workforce.channels.dirFailed');
  return t('workforce.channels.dirWaiting');
}
const feishuChannel = computed(() =>
  props.employee.channels.find(c => c.platform === 'feishu') || null
);
const wecomChannel = computed(() =>
  props.employee.channels.find(c => c.platform === 'wecom') || null
);
const dingtalkChannel = computed(() =>
  props.employee.channels.find(c => c.platform === 'dingtalk') || null
);
const dingtalkSendPermissionMissing = computed(() => {
  const channel = dingtalkChannel.value;
  return realPlatform && channel?.status !== 'disabled' && !channel?.configurationChanged
    && channel?.dingtalkProactiveSendPermissionMissing === true;
});
const dingtalkSendHelp = computed(() => [
  t('workforce.channels.dingtalkSendHelp'),
]);
const dingtalkDirectoryAuthorizationFailed = computed(() => {
  const channel = dingtalkChannel.value;
  return realPlatform && channel?.status !== 'disabled'
    && channel?.directoryStatus?.error_code === 'directory_authorization_failed';
});
const dingtalkDirectoryHelp = computed(() => [
  t('workforce.channels.dingtalkDirectoryHelp'),
]);
const savedFeishuChannel = computed(() =>
  props.savedEmployee?.channels.find(c => c.platform === 'feishu') || null
);
const savedWecomChannel = computed(() =>
  props.savedEmployee?.channels.find(c => c.platform === 'wecom') || null
);

type ChannelPatchTarget = 'feishuPolicy' | 'wecomPolicy' | 'feishuRules' | 'sharingRules';

const isSavingChannelSection = ref(false);

const isFeishuPolicyDirty = computed(() => {
  const cur = feishuChannel.value;
  const saved = savedFeishuChannel.value;
  if (!cur || !saved) return false;
  return (
    Boolean(cur.capabilities.ordinaryGroupEnabled) !== Boolean(saved.capabilities.ordinaryGroupEnabled) ||
    Boolean(cur.capabilities.recentContextEnabled) !== Boolean(saved.capabilities.recentContextEnabled) ||
    (cur.capabilities.recentContextWindow ?? 20) !== (saved.capabilities.recentContextWindow ?? 20)
  );
});

const isWecomPolicyDirty = computed(() => {
  const cur = wecomChannel.value;
  const saved = savedWecomChannel.value;
  if (!cur || !saved) return false;
  return (
    Boolean(cur.capabilities.recentContextEnabled) !== Boolean(saved.capabilities.recentContextEnabled) ||
    (cur.capabilities.recentContextWindow ?? 20) !== (saved.capabilities.recentContextWindow ?? 20)
  );
});

async function persistChannelPatch(
  target: ChannelPatchTarget,
  successMsg: string,
  mutator: (channels: EmployeeChannelBinding[]) => void
): Promise<boolean> {
  if (isSavingChannelSection.value) return false;

  // Preserve unsaved inline drafts on other cards so saving one card or modal does not commit or wipe them.
  const feishuCur = feishuChannel.value;
  const wecomCur = wecomChannel.value;
  const draftFeishuPolicy = target !== 'feishuPolicy' && isFeishuPolicyDirty.value && feishuCur
    ? {
        ordinaryGroupEnabled: feishuCur.capabilities.ordinaryGroupEnabled,
        recentContextEnabled: feishuCur.capabilities.recentContextEnabled,
        recentContextWindow: feishuCur.capabilities.recentContextWindow
      }
    : null;
  const draftWecomPolicy = target !== 'wecomPolicy' && isWecomPolicyDirty.value && wecomCur
    ? {
        recentContextEnabled: wecomCur.capabilities.recentContextEnabled,
        recentContextWindow: wecomCur.capabilities.recentContextWindow
      }
    : null;

  const baseChannels = JSON.parse(
    JSON.stringify(props.savedEmployee?.channels ?? props.employee.channels)
  ) as EmployeeChannelBinding[];
  mutator(baseChannels);

  isSavingChannelSection.value = true;
  try {
    const ok = await props.syncModuleField('channels', baseChannels);
    if (!ok) return false;

    if (draftFeishuPolicy && feishuChannel.value) {
      feishuChannel.value.capabilities.ordinaryGroupEnabled = draftFeishuPolicy.ordinaryGroupEnabled;
      feishuChannel.value.capabilities.recentContextEnabled = draftFeishuPolicy.recentContextEnabled;
      feishuChannel.value.capabilities.recentContextWindow = draftFeishuPolicy.recentContextWindow;
    }
    if (draftWecomPolicy && wecomChannel.value) {
      wecomChannel.value.capabilities.recentContextEnabled = draftWecomPolicy.recentContextEnabled;
      wecomChannel.value.capabilities.recentContextWindow = draftWecomPolicy.recentContextWindow;
    }

    emit('dirty');
    message.success(successMsg);
    return true;
  } finally {
    isSavingChannelSection.value = false;
  }
}

function cancelFeishuPolicy() {
  const cur = feishuChannel.value;
  const saved = savedFeishuChannel.value;
  if (!cur || !saved) return;
  cur.capabilities.ordinaryGroupEnabled = saved.capabilities.ordinaryGroupEnabled;
  cur.capabilities.recentContextEnabled = saved.capabilities.recentContextEnabled;
  cur.capabilities.recentContextWindow = saved.capabilities.recentContextWindow;
  emit('dirty');
}

async function saveFeishuPolicy() {
  const cur = feishuChannel.value;
  if (!cur) return;
  const nextOrdinary = cur.capabilities.ordinaryGroupEnabled;
  const nextRecentEnabled = cur.capabilities.recentContextEnabled;
  const nextRecentWindow = cur.capabilities.recentContextWindow;
  await persistChannelPatch('feishuPolicy', t('workforce.channels.feishuPolicySaved'), (channels) => {
    const ch = channels.find(c => c.platform === 'feishu');
    if (!ch) return;
    ch.capabilities.ordinaryGroupEnabled = nextOrdinary;
    ch.capabilities.recentContextEnabled = nextRecentEnabled;
    ch.capabilities.recentContextWindow = nextRecentWindow;
  });
}

function cancelWecomPolicy() {
  const cur = wecomChannel.value;
  const saved = savedWecomChannel.value;
  if (!cur || !saved) return;
  cur.capabilities.recentContextEnabled = saved.capabilities.recentContextEnabled;
  cur.capabilities.recentContextWindow = saved.capabilities.recentContextWindow;
  emit('dirty');
}

async function saveWecomPolicy() {
  const cur = wecomChannel.value;
  if (!cur) return;
  const nextRecentEnabled = cur.capabilities.recentContextEnabled;
  const nextRecentWindow = cur.capabilities.recentContextWindow;
  await persistChannelPatch('wecomPolicy', t('workforce.channels.wecomPolicySaved'), (channels) => {
    const ch = channels.find(c => c.platform === 'wecom');
    if (!ch) return;
    ch.capabilities.recentContextEnabled = nextRecentEnabled;
    ch.capabilities.recentContextWindow = nextRecentWindow;
  });
}

// ================= QR 扫码接入与轮询 =================
const channelOnboardingMode = ref<Record<PlatformType, 'choice' | 'qrcode' | 'existing_app'>>({
  feishu: 'choice',
  wecom: 'choice',
  dingtalk: 'choice'
});

const qrSession = ref<ChannelQrRegistrationSession | null>(null);
const qrSecondsLeft = ref(0);
const activeQrSessionId = ref<string | null>(null);
const qrLoading = ref(false);
const qrError = ref('');
const qrQueryTimedOut = ref(false);
const qrConfirming = ref(false);
const wecomOpening = ref(false);
const usingWecomPopup = computed(() => realPlatform && currentPlatform.value === 'wecom');
let wecomAttempt: ReturnType<typeof beginWeComRegistration> | undefined;
const qrOutcomeUnknown = computed(() => qrSession.value?.restartNeedsReview
  || ['interrupted', 'unknown', 'uncertain'].includes(qrSession.value?.registrationState || ''));
const feishuQrIsCurrent = computed(() => realPlatform && currentPlatform.value === 'feishu' && !!qrSession.value && ['starting','awaiting_confirmation','polling'].includes(qrSession.value.registrationState || ''));
const qrCanRecheck = computed(() => qrSession.value?.credentialSaved || qrSession.value?.registrationState === 'ready');
const pendingWecomCredentials = ref<{botId:string;secret:string} | null>(null);
const qrLink = computed(() => qrSession.value?.status === 'waiting_scan' && qrSecondsLeft.value > 0
  ? qrSession.value.verificationUrl : undefined);
const qrPayload = computed(() => qrSession.value?.qrPayload || qrLink.value || '');

const qrFormattedCountdown = computed(() => {
  const m = Math.floor(qrSecondsLeft.value / 60);
  const s = qrSecondsLeft.value % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
});

let qrCountdownTimer: ReturnType<typeof setInterval> | null = null;
let qrPollTimer: ReturnType<typeof setInterval> | null = null;
let qrLoadSeq = 0;
let qrLoopSeq = 0;
let qrDisposed = false;
let qrPollFailureCount = 0;

function stopQrTimers() {
  qrLoopSeq += 1;
  if (qrCountdownTimer) {
    clearInterval(qrCountdownTimer);
    qrCountdownTimer = null;
  }
  if (qrPollTimer) {
    clearInterval(qrPollTimer);
    qrPollTimer = null;
  }
}

function resetQrState() {
  qrLoadSeq += 1;
  pendingWecomCredentials.value = null;
  wecomAttempt?.cancel();
  wecomAttempt = undefined;
  wecomOpening.value = false;
  stopQrTimers();
  qrSession.value = null;
  activeQrSessionId.value = null;
  qrSecondsLeft.value = 0;
  qrLoading.value = false;
  qrConfirming.value = false;
  qrQueryTimedOut.value = false;
  qrError.value = '';
}

function isQrContextStillActive(
  expectedWsId: string,
  expectedEmpId: string,
  expectedPlatform: PlatformType,
  expectedSessionId?: string | null
): boolean {
  if (qrDisposed || props.canManage === false || activeWorkspaceId.value !== expectedWsId) return false;
  if (props.employee.id !== expectedEmpId) return false;
  if (!props.isActiveTab || channelOnboardingMode.value[expectedPlatform] !== 'qrcode') return false;
  if (currentPlatform.value !== expectedPlatform) return false;
  if (expectedSessionId && activeQrSessionId.value !== expectedSessionId) return false;
  return true;
}

async function applyAuthorizedQrRefresh(expectedWsId: string, expectedEmpId: string, expectedPlatform: PlatformType) {
  try {
    const fresh = await workforceApi.getEmployee(expectedEmpId);
    if (!isQrContextStillActive(expectedWsId,expectedEmpId,expectedPlatform)) return;
    props.syncServerFieldIntoSnapshot(expectedEmpId, fresh, ['channels', 'status']);
  } catch (err) {
    message.error(err instanceof Error ? err.message : t('workforce.channels.refreshStatusFailed', { platform: expectedPlatform }));
  }
}

function registrationTerminalMessage(session: ChannelQrRegistrationSession) {
  if(session.restartNeedsReview || session.registrationState==='interrupted')return t('workforce.channels.qrInterrupted');
  if(session.registrationState==='cancelled')return t('workforce.channels.qrCancelled');
  if(session.registrationState==='denied')return t('workforce.channels.qrDenied');
  if(session.registrationState==='failed')return session.registrationError ? t('workforce.channels.qrFailedWithReason', { reason: session.registrationError }) : t('workforce.channels.qrFailed');
  return t('workforce.channels.qrExpired');
}

function shouldReplaceExpiredQr(session: ChannelQrRegistrationSession) {
  return realPlatform && session.platform === 'dingtalk' && session.registrationState === 'expired' && !session.credentialSaved;
}

function startQrLoops(wsId: string, empId: string, platform: PlatformType, sessionId: string) {
  stopQrTimers();
  const loop = qrLoopSeq;
  const current = () => loop === qrLoopSeq && isQrContextStillActive(wsId, empId, platform, sessionId);
  let inFlight = false;
  let displayedQr = Boolean(qrLink.value);
  qrPollFailureCount = 0;
  qrCountdownTimer = setInterval(() => {
    if (qrSecondsLeft.value > 0) {
      qrSecondsLeft.value -= 1;
    } else if (!realPlatform && qrSession.value && qrSession.value.status === 'waiting_scan') {
      qrSession.value.status = 'expired';
      qrError.value = t('workforce.channels.qrExpired');
      stopQrTimers();
    }
  }, 1000);

  if (qrSession.value?.feishuFailure?.automaticRetry === false) return;
  qrPollTimer = setInterval(async () => {
    if (inFlight || !current()) return;
    try {
      inFlight = true;
      const polled = await workforceApi.pollChannelQrRegistration(sessionId);
      if (!current()) return;
      qrPollFailureCount = 0;
      qrError.value = '';
      qrSession.value = polled;
      qrSecondsLeft.value = polled.expiresInSeconds;
      displayedQr ||= Boolean(qrLink.value);
      if (polled.feishuFailure?.automaticRetry === false) {
        if (qrPollTimer) clearInterval(qrPollTimer);
        qrPollTimer = null;
      } else if (polled.status === 'authorized' && polled.binding) {
        stopQrTimers();
        await applyAuthorizedQrRefresh(wsId, empId, platform);
        message.success(t('workforce.channels.configSaved', { platform: polled.binding.platformName }));
      } else if (polled.status === 'expired') {
        stopQrTimers();
        if (displayedQr && shouldReplaceExpiredQr(polled)) {
          await loadQrCodeForPlatform(platform);
        } else {
          qrError.value = registrationTerminalMessage(polled);
        }
      }
    } catch (err) {
      if (!current()) return;
      qrPollFailureCount += 1;
      const errMsg = err instanceof Error ? err.message : t('workforce.channels.qrPollFailed');
      if (qrPollFailureCount >= 3) {
        qrQueryTimedOut.value = true;
        qrError.value = t('workforce.channels.qrPollTimedOut', { error: errMsg });
        stopQrTimers();
      } else {
        qrError.value = t('workforce.channels.qrPollRetrying', { error: errMsg, attempt: qrPollFailureCount });
      }
    } finally { inFlight = false; }
  }, 2000);
}

async function loadQrCodeForPlatform(platform: PlatformType, forceNew = false, replaceId?: string) {
 if(qrLoading.value)return;
  if(props.canManage===false){resetQrState();qrError.value=t('workforce.channels.qrAdminRequired');return;}
  if (qrSession.value && (qrSession.value.platform !== platform || qrSession.value.employeeId !== props.employee.id || qrSession.value.workspaceId !== activeWorkspaceId.value)) resetQrState();
  const empId = props.employee.id;
  const wsId = activeWorkspaceId.value;
  const seq = ++qrLoadSeq;

  stopQrTimers();
  qrLoading.value = true;
  qrError.value = '';
  qrQueryTimedOut.value = false;
  if (forceNew && !replaceId) {
    qrSession.value = null;
    activeQrSessionId.value = null;
    qrSecondsLeft.value = 0;
  }

  try {
    let sess: ChannelQrRegistrationSession | null = null;
    if (!forceNew) {
      const latest = await workforceApi.getLatestChannelQrRegistration(empId, platform);
      if (seq !== qrLoadSeq || !isQrContextStillActive(wsId, empId, platform)) return;
      const previous = latest.session;
      if (previous) {
        const dismissed = realPlatform && platform !== 'feishu' && !previous.credentialSaved && !previous.restartNeedsReview
          && ['cancelled', 'denied'].includes(previous.registrationState || '');
        if (!dismissed && !shouldReplaceExpiredQr(previous)) sess = previous;
      }
    }

    if (!sess) {
      sess = replaceId ? await workforceApi.startChannelQrRegistration(empId, platform, wsId, replaceId)
        : await workforceApi.startChannelQrRegistration(empId, platform, wsId);
    }
    if (seq !== qrLoadSeq || !isQrContextStillActive(wsId, empId, platform)) return;
    if ((sess.workspaceId && sess.workspaceId !== wsId) || (sess.employeeId && sess.employeeId !== empId) || sess.platform !== platform) {
      return;
    }

    qrSession.value = sess;
    activeQrSessionId.value = sess.sessionId;
    qrSecondsLeft.value = sess.expiresInSeconds;

    if (sess.status === 'authorized' && sess.binding) {
      await applyAuthorizedQrRefresh(wsId, empId, platform);
    } else if (sess.status === 'expired') {
      qrError.value = registrationTerminalMessage(sess);
    } else if (sess.status === 'waiting_scan' || sess.status === 'scanned_confirming') {
      startQrLoops(wsId, empId, platform, sess.sessionId);
    }
  } catch (err) {
    if (seq !== qrLoadSeq || !isQrContextStillActive(wsId, empId, platform)) return;
    qrQueryTimedOut.value = true;
    const baseMsg = err instanceof Error ? err.message : t('workforce.channels.qrAuthQueryFailed');
    qrError.value = t('workforce.channels.qrPollTimedOut', { error: baseMsg });
    message.error(qrError.value);
  } finally {
    if (seq === qrLoadSeq) {
      qrLoading.value = false;
    }
  }
}

function resumeQrPolling() {
  if (!activeQrSessionId.value || qrSession.value?.feishuFailure) {
    return loadQrCodeForPlatform(currentPlatform.value, false);
  }
  qrQueryTimedOut.value = false;
  qrError.value = '';
  startQrLoops(
    activeWorkspaceId.value,
    props.employee.id,
    currentPlatform.value,
    activeQrSessionId.value
  );
}

async function refreshQrCode(confirmedPreviousOutcome = false) {
  const workspaceId=activeWorkspaceId.value, employeeId=props.employee.id, platform=currentPlatform.value, sessionId=activeQrSessionId.value;
  if (qrLoading.value || qrConfirming.value || (qrOutcomeUnknown.value && !confirmedPreviousOutcome)) return;
  if (feishuQrIsCurrent.value) return loadQrCodeForPlatform('feishu');
  if (realPlatform && sessionId && qrCanRecheck.value) {
    message.warning(t('workforce.channels.qrAlreadyHasCredential')); return;
  }
  try {
    if (realPlatform && platform !== 'feishu' && sessionId && qrSession.value?.status === 'waiting_scan' && workforceApi.cancelChannelQrRegistration) {
      await workforceApi.cancelChannelQrRegistration(sessionId);
      if (!isQrContextStillActive(workspaceId,employeeId,platform,sessionId)) return;
      const latest = (await workforceApi.getLatestChannelQrRegistration(employeeId, platform)).session;
      if (!isQrContextStillActive(workspaceId,employeeId,platform,sessionId)) return;
      if (latest && (latest.sessionId !== sessionId || latest.credentialSaved || latest.status !== 'expired')) {
        await loadQrCodeForPlatform(platform);
        return;
      }
    }
    if (!isQrContextStillActive(workspaceId,employeeId,platform,sessionId)) return;
    await loadQrCodeForPlatform(platform, true);
  } catch(error) { if(isQrContextStillActive(workspaceId,employeeId,platform,sessionId))qrError.value=error instanceof Error?error.message:t('workforce.channels.qrRefreshFailed'); }
}
async function cancelQrWaiting() {
  const workspaceId=activeWorkspaceId.value, employeeId=props.employee.id, platform=currentPlatform.value, sessionId=activeQrSessionId.value;
  if (!sessionId || !workforceApi.cancelChannelQrRegistration) return;
  try {
    await workforceApi.cancelChannelQrRegistration(sessionId);
    if (!isQrContextStillActive(workspaceId,employeeId,platform,sessionId)) return;
    stopQrTimers();
    if (qrSession.value && !qrSession.value.credentialSaved) qrSession.value.status = 'expired';
    qrError.value = qrSession.value?.credentialSaved ? t('workforce.channels.qrStopWithCredential') : t('workforce.channels.qrStopWithoutCredential');
  } catch(error) { if(isQrContextStillActive(workspaceId,employeeId,platform,sessionId))qrError.value=error instanceof Error?error.message:t('workforce.channels.qrStopFailed'); }
}
async function retryQrCheck() {
  const workspaceId=activeWorkspaceId.value, employeeId=props.employee.id, platform=currentPlatform.value, sessionId=activeQrSessionId.value;
  if (!sessionId || qrLoading.value || qrConfirming.value) return;
  stopQrTimers();
  qrError.value = '';
  qrQueryTimedOut.value = false;
  qrConfirming.value = true;
  try {
    const value = await workforceApi.confirmChannelQrRegistration(sessionId);
    if (!isQrContextStillActive(workspaceId,employeeId,platform,sessionId)) return;
    qrSession.value = value;
    if (value.status === 'authorized' && value.binding) await applyAuthorizedQrRefresh(workspaceId,employeeId,platform);
    else startQrLoops(workspaceId,employeeId,platform,value.sessionId);
  } catch(error) { if(isQrContextStillActive(workspaceId,employeeId,platform,sessionId))qrError.value=error instanceof Error?error.message:t('workforce.channels.qrCheckFailed'); }
  finally {if(isQrContextStillActive(workspaceId,employeeId,platform,sessionId))qrConfirming.value=false;}
}

// Navigation never initiates registration.
watch([activeWorkspaceId, () => props.employee.id, () => props.isActiveTab, currentPlatform], () => {
  channelOnboardingMode.value = {feishu: 'choice', wecom: 'choice', dingtalk: 'choice'};
  resetQrState();
  onAppBindFieldChange();
}, {flush: 'sync'});

function chooseCreateRobot() {
  if (props.canManage === false || appBindForm.value.isSaving) return;
  if (channelOnboardingMode.value[currentPlatform.value] === 'qrcode') return;
  onAppBindFieldChange();
  resetQrState();
  channelOnboardingMode.value[currentPlatform.value] = 'qrcode';
  if (usingWecomPopup.value) {
    openWecomRegistration();
    return;
  }
  void loadQrCodeForPlatform(currentPlatform.value);
}

function chooseExistingRobot() {
  if (props.canManage === false) return;
  resetQrState();
  channelOnboardingMode.value[currentPlatform.value] = 'existing_app';
}

onUnmounted(() => {
  qrDisposed = true;
  resetQrState();
});

async function copyEmployeeName() {
  try { await copyText(props.employee.name); message.success(t('workforce.channels.employeeNameCopied')); }
  catch { message.warning(t('workforce.channels.employeeNameCopyFailed')); }
}

function openWecomRegistration() {
  if (props.canManage === false || wecomOpening.value || qrConfirming.value || pendingWecomCredentials.value || !usingWecomPopup.value) return;
  const employeeId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const generation = ++qrLoadSeq;
  const current = () => generation === qrLoadSeq && isQrContextStillActive(workspaceId, employeeId, 'wecom');
  qrError.value = '';
  wecomAttempt = beginWeComRegistration({
    host: window,
    onStatus(status) {
      if (!current()) return;
      wecomOpening.value = status === 'waiting' || status === 'ready';
      if (status === 'blocked') qrError.value = t('workforce.channels.wecomPopupBlocked');
      if (status === 'expired') qrError.value = t('workforce.channels.wecomPopupExpired');
      if (status === 'failed') qrError.value = t('workforce.channels.wecomPopupFailed');
    },
    onCredentials(credentials) {
      if (!current()) return;
      pendingWecomCredentials.value = credentials;
      void saveWecomRegistration();
    },
  });
}

async function saveWecomRegistration(recover = false) {
  const credentials = pendingWecomCredentials.value;
  const employeeId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const generation = qrLoadSeq;
  const current = () => generation === qrLoadSeq && isQrContextStillActive(workspaceId, employeeId, 'wecom');
  if (!credentials || !current() || qrConfirming.value) return;
  qrConfirming.value = true;
  qrError.value = '';
  try {
    if (recover) {
      const employee = await workforceApi.getEmployee(employeeId);
      if (!current()) return;
      const binding = employee.channels.find(channel => channel.platform === 'wecom');
      if (binding) {
        pendingWecomCredentials.value = null;
        props.syncServerFieldIntoSnapshot(employeeId, employee, ['channels', 'status']);
        if (binding.botId !== credentials.botId) message.warning(t('workforce.channels.wecomBindingChanged'));
        return;
      }
    }
    const payload = {botId: credentials.botId, botSecret: credentials.secret};
    await workforceApi.testChannelConnection(employeeId, 'wecom', {...payload, configVersion: 0});
    if (!current()) return;
    const result = await workforceApi.bindChannelCredentials(employeeId, 'wecom', {
      ...payload, channelTestReceipt: '', expectedVersion: props.employee.version,
    });
    if (!current()) return;
    pendingWecomCredentials.value = null;
    props.syncServerFieldIntoSnapshot(employeeId, result.employee, ['channels', 'status']);
    message.success(t('workforce.channels.wecomCredsSaved'));
  } catch (error) {
    if (current()) qrError.value = error instanceof Error ? error.message : t('workforce.channels.wecomCredsSaveFailed');
  } finally {
    if (current()) qrConfirming.value = false;
  }
}

async function handleChannelQrSuccess(platform: PlatformType) {
  const empId = props.employee.id;
  const wsId = activeWorkspaceId.value;
  const sessionId = activeQrSessionId.value;
  if (!sessionId) {
    message.error(t('workforce.channels.qrInvalidRefresh'));
    return;
  }
  qrConfirming.value = true;
  qrError.value = '';
  try {
    const res = await workforceApi.confirmChannelQrRegistration(sessionId);
    if (!isQrContextStillActive(wsId, empId, platform, sessionId)) return;
    if (res.status !== 'authorized' || !res.binding) {
      throw new Error(t('workforce.channels.bindingIncomplete'));
    }
    stopQrTimers();
    qrSession.value = res;
    await applyAuthorizedQrRefresh(wsId, empId, platform);
    message.success(t('workforce.channels.qrConfirmSuccess', { platform: res.binding.platformName }));
  } catch (err) {
    if (isQrContextStillActive(wsId, empId, platform, sessionId)) {
      const errMsg = err instanceof Error ? err.message : t('workforce.channels.qrConfirmFailed');
      qrError.value = errMsg;
      message.error(errMsg);
    }
  } finally {
    qrConfirming.value = false;
  }
}

// ================= 手动凭据接入 =================
const appBindForm = ref({
  appId: '',
  appSecret: '',
  botId: '',
  botSecret: '',
  corpId: '',
  agentId: '',
  appKey: '',
  encryptKey: '',
  verificationToken: '',
  isTesting: false,
  isSaving: false,
  testReceipt: '',
  formatOnly: false,
  testedSignature: '',
  testLatency: '',
  errorMsg: ''
});

let appCredentialTestSequence = 0;
function onAppBindFieldChange() {
  appCredentialTestSequence += 1;
  appBindForm.value.isTesting = false;
  appBindForm.value.testReceipt = '';
  appBindForm.value.formatOnly = false;
  appBindForm.value.testedSignature = '';
  appBindForm.value.testLatency = '';
  appBindForm.value.errorMsg = '';
}

watch(currentPlatform, () => {
  appBindForm.value.appSecret = '';
  appBindForm.value.botSecret = '';
});

async function runChannelConnectivityTest(platformOverride?: PlatformType) {
  if(props.canManage===false){message.warning(t('workforce.channels.modifyAdminRequired'));return;}
  const sequence = ++appCredentialTestSequence;
  const employeeId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const platform = platformOverride || currentPlatform.value;
  const current = () => sequence === appCredentialTestSequence && props.employee.id === employeeId
    && activeWorkspaceId.value === workspaceId && currentPlatform.value === platform
    && props.isActiveTab && channelOnboardingMode.value[platform] === 'existing_app';
  const validationErr = validateManualCredentials(platform, appBindForm.value);
  if (validationErr) {
    appBindForm.value.errorMsg = validationErr;
    message.error(validationErr);
    return;
  }
  const creds = buildManualCredPayload(platform, appBindForm.value);
  appBindForm.value.isTesting = true;
  appBindForm.value.errorMsg = '';
  appBindForm.value.testReceipt = '';
  appBindForm.value.formatOnly = false;
  appBindForm.value.testedSignature = '';
  try {
    const res = await workforceApi.testChannelConnection(props.employee.id, platform, {...creds,...(realPlatform?{configVersion:props.employee.resourceVersions?.channels[platform]??0}:{})});
    if (!current()) return;
    appBindForm.value.testReceipt = res.channelTestReceipt;
    appBindForm.value.formatOnly = res.credentialStatus === 'format_only';
    appBindForm.value.testedSignature = `${platform}::${JSON.stringify(creds)}`;
    appBindForm.value.testLatency = res.latency;
    message.success(res.credentialStatus === 'format_only' ? t('workforce.channels.formatCheckPassed') : t('workforce.channels.credVerifiedWithLatency', { latency: res.latency }));
  } catch (err) {
    if (!current()) return;
    const errMsg = err instanceof Error ? err.message : t('workforce.channels.testConnFailed');
    appBindForm.value.errorMsg = errMsg;
    message.error(errMsg);
  } finally {
    if (current()) appBindForm.value.isTesting = false;
  }
}

async function handleSaveAppBinding(platformOverride?: PlatformType) {
  if (props.canManage === false || appBindForm.value.isSaving) return;
  const empId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const platform = platformOverride || currentPlatform.value;
  const validationErr = validateManualCredentials(platform, appBindForm.value);
  if (validationErr) {
    appBindForm.value.errorMsg = validationErr;
    message.error(validationErr);
    return;
  }
  const creds = buildManualCredPayload(platform, appBindForm.value);
  const currentSig = `${platform}::${JSON.stringify(creds)}`;
  if (!realPlatform && ((!appBindForm.value.testReceipt && !(platform === 'wecom' && appBindForm.value.formatOnly)) || appBindForm.value.testedSignature !== currentSig)) {
    const errMsg = platform === 'wecom' ? t('workforce.channels.wecomCheckFormatFirst') : t('workforce.channels.verifyConnFirst');
    appBindForm.value.errorMsg = errMsg;
    message.error(errMsg);
    return;
  }

  appBindForm.value.isSaving = true;
  appBindForm.value.errorMsg = '';
  const sequence = ++appCredentialTestSequence;
  const current = () => !qrDisposed && props.canManage !== false && props.employee.id === empId && activeWorkspaceId.value === workspaceId
    && currentPlatform.value === platform && appCredentialTestSequence === sequence && props.isActiveTab
    && channelOnboardingMode.value[platform] === 'existing_app';
  try {
    const receipt = realPlatform
      ? (await workforceApi.testChannelConnection(empId, platform, {...creds, configVersion: 0})).channelTestReceipt
      : appBindForm.value.testReceipt;
    if (!current()) return;
    const res = await workforceApi.bindChannelCredentials(empId, platform, {
      ...creds,
      channelTestReceipt: receipt,
      expectedVersion: props.employee.version
    });
    if (!current()) return;
    props.syncServerFieldIntoSnapshot(empId, res.employee, ['channels', 'status']);
    appBindForm.value.appSecret = '';
    appBindForm.value.botSecret = '';
    appBindForm.value.testReceipt = '';
    appBindForm.value.formatOnly = false;
    appBindForm.value.testedSignature = '';
    message.success(platform === 'wecom' ? t('workforce.channels.wecomSavedWaitVerify') : t('workforce.channels.channelSavedWaitConnect', { platform: res.channel.platformName }));
  } catch (err) {
    if (current() && !props.handleOptimisticConflictError(err)) {
      const errMsg = err instanceof Error ? err.message : t('workforce.channels.saveCredsFailed');
      appBindForm.value.errorMsg = errMsg;
      message.error(errMsg);
    }
  } finally {
    appBindForm.value.isSaving = false;
  }
}

watch([() => props.employee.id, () => activeWorkspaceId.value], () => {
  onAppBindFieldChange();
  onRebindFieldChange();
  appBindForm.value.appSecret = '';
  appBindForm.value.botSecret = '';
  rebindForm.value.appSecret = '';
  rebindForm.value.botSecret = '';
  showRebindModal.value = false;
});

// ================= 换绑流程 & 渠道启停 =================
const showRebindModal = ref(false);
const rebindPlatform = ref<PlatformType>('feishu');
const rebindConfigurationChanged = computed(() => realPlatform && props.employee.channels
  .some(channel => channel.platform === rebindPlatform.value && channel.configurationChanged));
const rebindForm = ref({
  appId: '',
  appSecret: '',
  botId: '',
  botSecret: '',
  appKey: '',
  confirmedImpact: false,
  isTesting: false,
  isSaving: false,
  testReceipt: '',
  formatOnly: false,
  testedSignature: '',
  testLatency: '',
  errorMsg: ''
});

const isSwitchingRobot = computed(() => {
  const ch = props.employee.channels.find(c => c.platform === rebindPlatform.value);
  if (!ch) return false;
  if (rebindPlatform.value === 'wecom') {
    return !!rebindForm.value.botId && rebindForm.value.botId.trim() !== (ch.botId || '');
  }
  if (rebindPlatform.value === 'dingtalk') {
    return !!rebindForm.value.appKey && rebindForm.value.appKey.trim() !== (ch.appKey || '');
  }
  return !!rebindForm.value.appId && rebindForm.value.appId.trim() !== (ch.appId || '');
});

const rebindImpact = ref<ChannelRebindImpact>();
const rebindImpactError = ref('');
const rebindImpactRetry = ref(0);
watch([showRebindModal, isSwitchingRobot, activeWorkspaceId, () => props.employee.id, rebindPlatform, rebindImpactRetry], async ([open, replacing, workspace, employee, provider], _, cleanup) => {
  rebindImpact.value = undefined;
  rebindImpactError.value = '';
  if (!realPlatform || !open || !replacing) return;
  const controller = new AbortController();
  cleanup(() => controller.abort());
  try {
    const result = await workforceApi.getChannelRebindImpact?.(workspace, employee, provider, controller.signal);
    if (controller.signal.aborted) return;
    if (!result?.rebind_impact) throw new Error(t('workforce.channels.rebindImpactLoadFailed'));
    const current = props.employee.channels.find(channel => channel.platform === provider);
    const version = props.employee.resourceVersions?.channels[provider];
    if (result.id !== current?.connectionId || (version !== undefined && result.config_revision !== version)) {
      rebindImpactError.value = t('workforce.channels.rebindConfigChangedShort');
      return;
    }
    rebindImpact.value = result.rebind_impact;
  } catch (error) {
    if (!controller.signal.aborted) rebindImpactError.value = error instanceof Error ? error.message : t('workforce.channels.rebindImpactLoadFailed');
  }
});

let rebindCredentialTestSequence = 0;
function onRebindFieldChange() {
  rebindCredentialTestSequence += 1;
  rebindForm.value.confirmedImpact = false;
  rebindForm.value.testReceipt = '';
  rebindForm.value.formatOnly = false;
  rebindForm.value.testedSignature = '';
  rebindForm.value.testLatency = '';
  rebindForm.value.errorMsg = '';
}

function openRebindModal(platform: PlatformType) {
  rebindCredentialTestSequence += 1;
  rebindPlatform.value = platform;
  const ch = props.employee.channels.find(c => c.platform === platform);
  rebindForm.value = {
    appId: ch?.appId || '',
    appSecret: '',
    botId: ch?.botId || '',
    botSecret: '',
    appKey: ch?.appKey || '',
    confirmedImpact: false,
    isTesting: false,
    isSaving: false,
    testReceipt: '',
  formatOnly: false,
    testedSignature: '',
    testLatency: '',
    errorMsg: ''
  };
  showRebindModal.value = true;
}

async function runRebindConnectivityTest() {
  if(props.canManage===false){message.warning(t('workforce.channels.modifyAdminRequired'));return;}
  const sequence = ++rebindCredentialTestSequence;
  const employeeId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const platform = rebindPlatform.value;
  const validationErr = validateManualCredentials(platform, rebindForm.value);
  if (validationErr) {
    rebindForm.value.errorMsg = validationErr;
    message.error(validationErr);
    return;
  }
  const creds = buildManualCredPayload(platform, rebindForm.value);
  rebindForm.value.isTesting = true;
  rebindForm.value.errorMsg = '';
  rebindForm.value.testReceipt = '';
  rebindForm.value.formatOnly = false;
  rebindForm.value.testedSignature = '';
  try {
    const res = await workforceApi.testChannelConnection(props.employee.id, platform, {...creds,...(realPlatform?{configVersion:props.employee.resourceVersions?.channels[platform]??0}:{})});
    if (sequence !== rebindCredentialTestSequence || props.employee.id !== employeeId || activeWorkspaceId.value !== workspaceId) return;
    rebindForm.value.testReceipt = res.channelTestReceipt;
    rebindForm.value.formatOnly = res.credentialStatus === 'format_only';
    rebindForm.value.testedSignature = `${platform}::${JSON.stringify(creds)}`;
    rebindForm.value.testLatency = res.latency;
    message.success(res.credentialStatus === 'format_only' ? t('workforce.channels.rebindFormatCheckPassed') : t('workforce.channels.rebindVerifiedWithLatency', { latency: res.latency }));
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : t('workforce.channels.rebindTestFailed');
    rebindForm.value.errorMsg = errMsg;
    message.error(errMsg);
  } finally {
    rebindForm.value.isTesting = false;
  }
}

async function handleExecuteRebind() {
  if (props.canManage === false || rebindForm.value.isSaving || rebindConfigurationChanged.value) return;
  const empId = props.employee.id;
  const workspaceId = activeWorkspaceId.value;
  const platform = rebindPlatform.value;
  const validationErr = validateManualCredentials(platform, rebindForm.value);
  if (validationErr) {
    rebindForm.value.errorMsg = validationErr;
    message.error(validationErr);
    return;
  }
  if (isSwitchingRobot.value && (!rebindForm.value.confirmedImpact || (realPlatform && !rebindImpact.value))) {
    message.warning(t('workforce.channels.rebindConfirmImpactRequired'));
    return;
  }
  const creds = buildManualCredPayload(platform, rebindForm.value);
  const currentSig = `${platform}::${JSON.stringify(creds)}`;
  if (!realPlatform && ((!rebindForm.value.testReceipt && !(platform === 'wecom' && rebindForm.value.formatOnly)) || rebindForm.value.testedSignature !== currentSig)) {
    const errMsg = platform === 'wecom' ? t('workforce.channels.rebindWecomCheckFirst') : t('workforce.channels.rebindTestFirst');
    rebindForm.value.errorMsg = errMsg;
    message.error(errMsg);
    return;
  }

  rebindForm.value.isSaving = true;
  rebindForm.value.errorMsg = '';
  const sequence = ++rebindCredentialTestSequence;
  const confirmedImpact = rebindForm.value.confirmedImpact;
  const current = () => !qrDisposed && props.canManage !== false && props.employee.id === empId && activeWorkspaceId.value === workspaceId
    && rebindPlatform.value === platform && rebindCredentialTestSequence === sequence && showRebindModal.value;
  try {
    const receipt = realPlatform
      ? (await workforceApi.testChannelConnection(empId, platform, {...creds, configVersion: props.employee.resourceVersions?.channels[platform] ?? 0})).channelTestReceipt
      : rebindForm.value.testReceipt;
    if (!current() || rebindConfigurationChanged.value) return;
    const res = await workforceApi.rebindChannelCredentials(empId, platform, {
      ...creds,
      channelTestReceipt: receipt,
      confirmedImpact,
      expectedVersion: props.employee.version
    });
    if (!current()) return;
    props.syncServerFieldIntoSnapshot(empId, res.employee, ['channels', 'humanConfirmationRules', 'status']);
    showRebindModal.value = false;
    message.success(
      res.switchingRobot
        ? t('workforce.channels.rebindSwitchedSuccess')
        : t('workforce.channels.rebindUpdatedSuccess', { platform: res.channel.platformName })
    );
  } catch (err) {
    if (current() && !props.handleOptimisticConflictError(err)) {
      const errMsg = err instanceof Error ? err.message : t('workforce.channels.rebindSubmitFailed');
      rebindForm.value.errorMsg = errMsg;
      message.error(errMsg);
    }
  } finally {
    rebindForm.value.isSaving = false;
  }
}

async function retestChannel(channel: EmployeeChannelBinding) {
  message.loading(t('workforce.channels.retestLoading', { platform: channel.platformName }));
  try {
    const res = await workforceApi.testChannelConnection(
      props.employee.id,
      channel.platform,
      { useStored: true }
    );
    const fresh = await workforceApi.getEmployee(props.employee.id);
    props.syncServerFieldIntoSnapshot(props.employee.id, fresh, ['channels']);
    if (res.ok) message.success(t('workforce.channels.retestOk', { platform: channel.platformName }));
    else message.warning(t('workforce.channels.retestNotConnected', { platform: channel.platformName }));
  } catch (err) {
    message.error(err instanceof Error ? err.message : t('workforce.channels.retestFailed'));
  }
}

async function toggleChannelStatus(channel: EmployeeChannelBinding) {
  if (realPlatform && channel.configurationChanged) return;
  if(props.canManage===false){message.warning(t('workforce.channels.modifyAdminRequired'));return;}
  const empId = props.employee.id;
  const nextEnabled = channel.status === 'disabled';
  try {
    const saved = await workforceApi.toggleEmployeeChannelStatus(
      empId,
      channel.platform,
      nextEnabled,
      props.employee.version
    );
    props.syncServerFieldIntoSnapshot(empId, saved, ['channels', 'status']);
    if (nextEnabled) {
      message.success(t('workforce.channels.enabledSuccess', { platform: channel.platformName }));
    } else {
      message.warning(t('workforce.channels.disabledWarning', { platform: channel.platformName }));
    }
  } catch (err) {
    if (!props.handleOptimisticConflictError(err)) {
      message.error(err instanceof Error ? err.message : t('workforce.channels.toggleStatusFailed'));
    }
  }
}

// ================= 飞书多规则触发器 =================
const showFeishuRuleModal = ref(false);
const showFeishuRuleTesterModal = ref(false);
const editingFeishuRule = ref<FeishuTriggerRule | null>(null);
const feishuRuleTestInput = ref('');
const feishuRuleTestResult = ref<{ matched: boolean; ruleName?: string; reason?: string } | null>(null);

function openAddFeishuRule() {
  editingFeishuRule.value = {
    id: `fs-r-${Date.now()}`,
    type: 'keyword',
    name: '',
    pattern: '',
    enabled: true,
    description: ''
  };
  showFeishuRuleModal.value = true;
}

function openEditFeishuRule(rule: FeishuTriggerRule) {
  editingFeishuRule.value = JSON.parse(JSON.stringify(rule));
  showFeishuRuleModal.value = true;
}

function applyFeishuRegexTemplate(templatePattern: string, templateDesc: string) {
  if (editingFeishuRule.value) {
    editingFeishuRule.value.type = 'regex';
    editingFeishuRule.value.pattern = templatePattern;
    if (!editingFeishuRule.value.description) {
      editingFeishuRule.value.description = templateDesc;
    }
  }
}

async function saveFeishuRule() {
  if (!editingFeishuRule.value || !editingFeishuRule.value.name.trim() || !editingFeishuRule.value.pattern.trim()) {
    message.warning(t('workforce.channels.feishuRuleRequired'));
    return;
  }
  if (!feishuChannel.value) return;
  const draftRule = { ...editingFeishuRule.value };
  const ok = await persistChannelPatch('feishuRules', t('workforce.channels.feishuRuleSaved'), (channels) => {
    const ch = channels.find(c => c.platform === 'feishu');
    if (!ch) return;
    if (!ch.capabilities.feishuRules) {
      ch.capabilities.feishuRules = [];
    }
    const idx = ch.capabilities.feishuRules.findIndex(r => r.id === draftRule.id);
    if (idx >= 0) {
      ch.capabilities.feishuRules[idx] = draftRule;
    } else {
      ch.capabilities.feishuRules.push(draftRule);
    }
  });
  if (ok) {
    showFeishuRuleModal.value = false;
  }
}

async function deleteFeishuRule(ruleId: string) {
  await persistChannelPatch('feishuRules', t('workforce.channels.feishuRuleDeleted'), (channels) => {
    const ch = channels.find(c => c.platform === 'feishu');
    if (ch?.capabilities.feishuRules) {
      ch.capabilities.feishuRules = ch.capabilities.feishuRules.filter(r => r.id !== ruleId);
    }
  });
}

async function toggleFeishuRuleEnabled(ruleId: string, enabled: boolean) {
  await persistChannelPatch('feishuRules', enabled ? t('workforce.channels.feishuRuleEnabled') : t('workforce.channels.feishuRuleDisabled'), (channels) => {
    const target = channels.find(c => c.platform === 'feishu')?.capabilities.feishuRules?.find(r => r.id === ruleId);
    if (target) {
      target.enabled = enabled;
    }
  });
}

async function testFeishuRulesMatch() {
  if (!feishuRuleTestInput.value.trim()) {
    message.warning(t('workforce.channels.feishuTestInputRequired'));
    return;
  }
  const rules = feishuChannel.value?.capabilities.feishuRules || [];
  try {
    const res = await workforceApi.testFeishuRules(feishuRuleTestInput.value.trim(), rules, activeWorkspaceId.value, props.employee.id);
    if (res.matchedCount > 0 && res.matched[0]) {
      const hit = res.matched[0];
      feishuRuleTestResult.value = {
        matched: true,
        ruleName: hit.ruleName,
        reason: hit.type === 'keyword'
          ? t('workforce.channels.feishuTestMatchedKeyword', { text: hit.matchedText })
          : t('workforce.channels.feishuTestMatchedRegex', { text: hit.matchedText })
      };
    } else {
      feishuRuleTestResult.value = {
        matched: false,
        reason: t('workforce.channels.feishuTestNoMatch')
      };
    }
  } catch (err) {
    message.error(err instanceof Error ? err.message : t('workforce.channels.feishuTestFailed'));
  }
}

const channelOnboarding = computed(() => ({
  wecom: {
    title: t('workforce.channels.onboardingWecomTitle'),
    subtitle: t('workforce.channels.onboardingWecomSubtitle'),
    qrAlt: t('workforce.channels.onboardingWecomQrAlt'),
    qrGuide: t('workforce.channels.onboardingWecomQrGuide'),
    scanLinkLabel: t('workforce.channels.onboardingWecomScanLink'),
    consoleUrl: 'https://work.weixin.qq.com/wework_admin/frame#/aiHelper/list?from=manage_tools',
    consoleLabel: t('workforce.channels.onboardingWecomConsole'),
    idField: 'botId' as const, idLabel: 'BotID',
    secretField: 'botSecret' as const, secretLabel: 'Bot Secret',
  },
  dingtalk: {
    title: t('workforce.channels.onboardingDingtalkTitle'),
    subtitle: t('workforce.channels.onboardingDingtalkSubtitle'),
    qrAlt: t('workforce.channels.onboardingDingtalkQrAlt'),
    qrGuide: t('workforce.channels.onboardingDingtalkQrGuide'),
    scanLinkLabel: t('workforce.channels.onboardingDingtalkScanLink'),
    consoleUrl: 'https://open-dev.dingtalk.com/fe/app#/corp/app',
    consoleLabel: t('workforce.channels.onboardingDingtalkConsole'),
    idField: 'appKey' as const, idLabel: t('workforce.channels.dingtalkIdLabel'),
    secretField: 'appSecret' as const, secretLabel: t('workforce.channels.dingtalkSecretLabel'),
  },
  feishu: {
    title: t('workforce.channels.onboardingFeishuTitle'),
    subtitle: t('workforce.channels.onboardingFeishuSubtitle'),
    qrAlt: t('workforce.channels.onboardingFeishuQrAlt'),
    qrGuide: t('workforce.channels.onboardingFeishuQrGuide'),
    scanLinkLabel: t('workforce.channels.onboardingFeishuScanLink'),
    consoleUrl: 'https://open.feishu.cn/app',
    consoleLabel: t('workforce.channels.onboardingFeishuConsole'),
    idField: 'appId' as const, idLabel: 'App ID',
    secretField: 'appSecret' as const, secretLabel: 'App Secret',
  }
}));
const onboardingMeta = computed(() => channelOnboarding.value[currentPlatform.value]);

function channelDotClass(platform: PlatformType): string {
  const ch = props.employee.channels.find(c => c.platform === platform);
  if (!ch || ch.status === 'disabled') return 'is-muted';
  return ch.connectionState === 'connected' ? 'is-connected' : 'is-pending';
}

defineExpose({ resetQrState, stopQrTimers });
</script>

<template>
  <div class="tab-panel-inner">
    <NTabs v-model:value="currentPlatform" type="segment" size="small" class="channel-platform-tabs">
      <NTab name="feishu">
        <span class="ch-tab-label">
          <D2ChannelLogo platform="feishu" :size="17" show-label :label-text="t('workforce.channels.tabFeishu')" />
          <span class="ch-tab-dot" :class="channelDotClass('feishu')" aria-hidden="true" />
        </span>
      </NTab>
      <NTab name="wecom">
        <span class="ch-tab-label">
          <D2ChannelLogo platform="wecom" :size="17" show-label :label-text="t('workforce.channels.tabWecom')" />
          <span class="ch-tab-dot" :class="channelDotClass('wecom')" aria-hidden="true" />
        </span>
      </NTab>
      <NTab name="dingtalk">
        <span class="ch-tab-label">
          <D2ChannelLogo platform="dingtalk" :size="17" show-label :label-text="t('workforce.channels.tabDingtalk')" />
          <span class="ch-tab-dot" :class="channelDotClass('dingtalk')" aria-hidden="true" />
        </span>
      </NTab>
    </NTabs>
    <div class="channel-config-box">
      <!-- 已接入状态：飞书 -->
      <div v-if="currentPlatform === 'feishu' && feishuChannel" class="ch-form-sections">
        <div class="channel-lifecycle-bar">
          <div class="clb-left">
            <D2ChannelLogo platform="feishu" :size="20" />
            <span class="clb-title">{{ t('workforce.channels.feishuStatusTitle') }}</span>
            <WorkforceConnectionStatus :connected="feishuChannel.connectionState === 'connected'" :status-text="feishuChannel.statusText" :error-code="feishuChannel.connectionErrorCode" :real-backend="realPlatform"/>
            <NTag size="small" :type="feishuChannel.permissionReady === true ? 'success' : feishuChannel.permissionReady === false ? 'warning' : 'default'">
              {{ feishuChannel.permissionReady === true ? t('workforce.channels.permReady') : feishuChannel.permissionReady === false ? t('workforce.channels.permNotReady') : t('workforce.channels.permUnconfirmed') }}
            </NTag>
            <NTag v-if="realPlatform" size="small" :type="directoryAvailability.type">{{ directoryAvailability.label }}</NTag>
            <span class="clb-appid">App ID: <code>{{ feishuChannel.appId }}</code></span>
          </div>
          <div class="clb-actions">
            <NButton v-if="!realPlatform" size="tiny" secondary @click="retestChannel(feishuChannel)">{{ t('workforce.channels.checkConnAction') }}</NButton>
            <NButton size="tiny" secondary :disabled="feishuChannel.configurationChanged === true" @click="openRebindModal('feishu')">{{ t('workforce.channels.updateCredsRebindAction') }}</NButton>
            <NButton size="tiny" :type="feishuChannel.status === 'disabled' ? 'success' : 'default'" secondary :disabled="feishuChannel.configurationChanged === true" @click="toggleChannelStatus(feishuChannel)">
              {{ feishuChannel.status === 'disabled' ? t('common.action.enable') : t('common.action.disable') }}
            </NButton>
          </div>
        </div>

        <div v-if="realPlatform && feishuChannel.directoryStatus" class="ch-section">
          <p class="field-note" role="status">{{ directoryStatusText(feishuChannel) }}</p>
        </div>
      </div>

      <!-- 已接入状态：企业微信 -->
      <div v-else-if="currentPlatform === 'wecom' && wecomChannel" class="ch-form-sections">
        <div class="channel-lifecycle-bar">
          <div class="clb-left">
            <D2ChannelLogo platform="wecom" :size="20" />
            <span class="clb-title">{{ t('workforce.channels.wecomStatusTitle') }}</span>
            <WorkforceConnectionStatus :connected="wecomChannel.connectionState === 'connected'" :status-text="wecomChannel.statusText" :error-code="wecomChannel.connectionErrorCode" :real-backend="realPlatform"/>
            <WorkforceWecomContactPermission v-if="realPlatform && canManage && isActiveTab"
              :workspace="activeWorkspaceId" :employee="employee.id" :binding="wecomChannel.connectionId"
              :generation="wecomChannel.connectionGeneration" :revision="wecomChannel.configRevision"
              :eligible="wecomChannel.status !== 'disabled' && wecomChannel.identityConfirmed === true && !wecomChannel.configurationChanged" />
            <span class="clb-appid">BotID: <code>{{ wecomChannel.botId || t('workforce.channels.unsetValue') }}</code></span>
          </div>
          <div class="clb-actions">
            <NButton v-if="!realPlatform" size="tiny" secondary @click="retestChannel(wecomChannel)">{{ t('workforce.channels.checkConnAction') }}</NButton>
            <NButton size="tiny" secondary :disabled="wecomChannel.configurationChanged === true" @click="openRebindModal('wecom')">{{ t('workforce.channels.updateCredsRebindAction') }}</NButton>
            <NButton size="tiny" :type="wecomChannel.status === 'disabled' ? 'success' : 'default'" secondary :disabled="wecomChannel.configurationChanged === true" @click="toggleChannelStatus(wecomChannel)">
              {{ wecomChannel.status === 'disabled' ? t('common.action.enable') : t('common.action.disable') }}
            </NButton>
          </div>
        </div>
        <p v-if="realPlatform && wecomChannel.connectionState === 'connected' && wecomChannel.identityConfirmed === false" class="field-note">
          {{ t('workforce.channels.wecomIdentityPrompt') }}
        </p>
      </div>

      <!-- 已接入状态：钉钉 -->
      <div v-else-if="currentPlatform === 'dingtalk' && dingtalkChannel" class="ch-form-sections">
        <div class="channel-lifecycle-bar">
          <div class="clb-left">
            <D2ChannelLogo platform="dingtalk" :size="20" />
            <span class="clb-title">{{ t('workforce.channels.dingtalkStatusTitle') }}</span>
            <WorkforceConnectionStatus :connected="dingtalkChannel.connectionState === 'connected'" :status-text="dingtalkChannel.statusText" :error-code="dingtalkChannel.connectionErrorCode" :real-backend="realPlatform"/>
            <NTag v-if="!realPlatform" size="small" :type="dingtalkChannel.permissionReady === true ? 'success' : dingtalkChannel.permissionReady === false ? 'warning' : 'default'">
              {{ dingtalkChannel.permissionReady === true ? t('workforce.channels.permReady') : dingtalkChannel.permissionReady === false ? t('workforce.channels.permNotReady') : t('workforce.channels.permUnconfirmed') }}
            </NTag>
            <WorkforceStatusHelp v-if="dingtalkDirectoryAuthorizationFailed"
              :label="directoryAvailability.label" :lines="dingtalkDirectoryHelp" />
            <NTag v-else-if="realPlatform" size="small" :type="directoryAvailability.type">{{ directoryAvailability.label }}</NTag>
            <WorkforceStatusHelp v-if="dingtalkSendPermissionMissing"
              :label="t('workforce.channels.dingtalkSendPermLabel')" :lines="dingtalkSendHelp" />
            <span class="clb-appid">{{ t('workforce.channels.dingtalkIdLabel') }}: <code>{{ dingtalkChannel.appKey }}</code></span>
          </div>
          <div class="clb-actions">
            <NButton v-if="!realPlatform" size="tiny" secondary @click="retestChannel(dingtalkChannel)">{{ t('workforce.channels.checkConnAction') }}</NButton>
            <NButton size="tiny" secondary :disabled="dingtalkChannel.configurationChanged === true" @click="openRebindModal('dingtalk')">{{ t('workforce.channels.updateCredsRebindAction') }}</NButton>
            <NButton size="tiny" :type="dingtalkChannel.status === 'disabled' ? 'success' : 'default'" secondary :disabled="dingtalkChannel.configurationChanged === true" @click="toggleChannelStatus(dingtalkChannel)">
              {{ dingtalkChannel.status === 'disabled' ? t('common.action.enable') : t('common.action.disable') }}
            </NButton>
          </div>
        </div>

        <div v-if="realPlatform && dingtalkChannel.directoryStatus" class="ch-section">
          <p class="field-note" role="status">{{ directoryStatusText(dingtalkChannel) }}</p>
          <p v-if="canManage !== false && dingtalkDirectoryAuthorizationFailed" class="field-note">
            <a :href="channelOnboarding.dingtalk.consoleUrl" target="_blank" rel="noopener noreferrer">{{ t('workforce.channels.dingtalkGoAddDirPerm') }}</a>
          </p>
        </div>
      </div>

      <div v-if="currentPlatform === 'wecom'" class="ch-notice dingtalk-notice">
        <strong>{{ t('workforce.channels.wecomLimitTitle') }}</strong>
        <span>{{ t('workforce.channels.wecomLimitDesc') }}</span>
      </div>
      <div v-else-if="currentPlatform === 'dingtalk'" class="ch-notice dingtalk-notice">
        <strong>{{ t('workforce.channels.dingtalkLimitTitle') }}</strong>
        <span>{{ t('workforce.channels.dingtalkLimitDesc') }}</span>
      </div>

      <NAlert v-if="channelReadError" type="error" role="alert" :aria-label="t('workforce.channels.readErrorAria')">
        <p>{{ t('workforce.channels.readErrorText', { error: channelReadError }) }}</p>
        <NButton
          size="small"
          :loading="retryingChannel === currentPlatform"
          :disabled="!!retryingChannel"
          @click="emit('retry-channel')"
        >{{ t('workforce.channels.retryReadAction') }}</NButton>
      </NAlert>

      <div v-if="!currentChannel && !channelReadError" class="unconnected-channel-card">
        <div class="ucc-header-row">
          <div class="ucc-title-col">
            <h3 class="ucc-logo-heading"><D2ChannelLogo :platform="currentPlatform" :size="24" /> {{ onboardingMeta.title }}</h3>
            <p>{{ onboardingMeta.subtitle }}</p>
          </div>
          <NButton
            v-if="channelOnboardingMode[currentPlatform] !== 'choice'"
            class="onboarding-mode-link"
            text
            type="primary"
            :disabled="canManage === false || appBindForm.isSaving"
            @click="channelOnboardingMode[currentPlatform] === 'qrcode' ? chooseExistingRobot() : chooseCreateRobot()"
          >
            {{ channelOnboardingMode[currentPlatform] === 'qrcode' ? t('workforce.channels.bindExistingRobot') : t('workforce.channels.createSmartRobot') }}
          </NButton>
        </div>

        <div v-if="channelOnboardingMode[currentPlatform] === 'choice'" class="onboarding-choice-actions">
          <NButton type="primary" :disabled="canManage === false" @click="chooseCreateRobot">{{ t('workforce.channels.createSmartRobot') }}</NButton>
          <NButton secondary :disabled="canManage === false" @click="chooseExistingRobot">{{ t('workforce.channels.bindExistingRobot') }}</NButton>
        </div>
        <div v-else-if="channelOnboardingMode[currentPlatform] === 'qrcode' && usingWecomPopup" class="onboarding-qr-pane">
          <p v-if="qrConfirming" class="qr-note" role="status">{{ t('workforce.channels.wecomSavingCreds') }}</p>
          <p v-else-if="wecomOpening" class="qr-note" role="status">{{ t('workforce.channels.wecomWaitingScan') }}</p>
          <p v-else class="qr-note">{{ t('workforce.channels.wecomIdleScan') }}</p>
          <NAlert v-if="qrError" type="warning" role="status">{{ qrError }}</NAlert>
          <div class="qr-actions">
            <NButton v-if="pendingWecomCredentials && !qrConfirming" text type="primary" @click="saveWecomRegistration(true)">{{ t('workforce.channels.retrySave') }}</NButton>
            <NButton v-else-if="!wecomOpening && !qrConfirming" text type="primary" @click="openWecomRegistration">
              {{ onboardingMeta.scanLinkLabel }} <span aria-hidden="true">↗</span>
            </NButton>
            <NButton v-if="wecomOpening" text size="tiny" @click="wecomAttempt?.cancel()">{{ t('workforce.channels.stopWaiting') }}</NButton>
            <span class="qr-name">{{ t('workforce.channels.robotNameLabel', { name: employee.name }) }}<NButton text size="tiny" @click="copyEmployeeName">{{ t('common.action.copy') }}</NButton></span>
          </div>
        </div>

        <div v-else-if="channelOnboardingMode[currentPlatform] === 'qrcode'" class="onboarding-qr-pane">
          <div v-if="qrLoading" role="status">{{ t('workforce.channels.qrFetching') }}</div>
          <div v-else-if="qrLink || (qrSession?.qrSvgDataUrl && qrSession.status === 'waiting_scan')" class="qr-pane-body">
            <div class="qr-code-art">
              <FeishuRegistrationQr
                v-if="qrLink && currentPlatform === 'feishu'"
                :value="qrPayload"
                :compact-size="168"
                role="img"
                :aria-label="onboardingMeta.qrAlt"
              />
              <NQrCode v-else-if="qrLink" :value="qrPayload" :size="168" type="svg" role="img" :aria-label="onboardingMeta.qrAlt" />
              <img v-else :src="qrSession?.qrSvgDataUrl" :alt="onboardingMeta.qrAlt" class="qr-svg-img" />
            </div>
            <div class="qr-details">
              <p>{{ onboardingMeta.qrGuide }}</p>
              <a v-if="qrLink" class="onboarding-link" :href="qrLink" target="_blank" rel="noopener noreferrer">
                {{ onboardingMeta.scanLinkLabel }} <span aria-hidden="true">↗</span>
              </a>
              <span v-if="qrSecondsLeft > 0" class="qr-countdown">{{ t('workforce.channels.qrCountdown', { time: qrFormattedCountdown }) }}</span>
              <p v-if="realPlatform && currentPlatform !== 'feishu'" class="qr-name">
                {{ t('workforce.channels.robotNameLabel', { name: employee.name }) }}<NButton text size="tiny" @click="copyEmployeeName">{{ t('common.action.copy') }}</NButton>
              </p>
            </div>
          </div>
          <NAlert v-else-if="qrSession?.feishuFailure" type="warning" role="status" :title="qrSession.feishuFailure.reason">
            <p v-if="qrSession.feishuFailure.detail">{{ qrSession.feishuFailure.detail }}</p>
            <p>{{ qrSession.feishuFailure.automaticRetry ? t('workforce.channels.feishuAutoRetryOn') : t('workforce.channels.feishuAutoRetryOff') }}</p>
            <a v-if="qrSession.authorizationUrl" :href="qrSession.authorizationUrl" target="_blank" rel="noopener noreferrer">{{ t('workforce.channels.feishuGoAuthorize') }}</a>
            <p v-if="qrSession.feishuFailure.canReauthorize">{{ t('workforce.channels.feishuReauthorizeNote') }}</p>
          </NAlert>
          <div v-else-if="qrSession?.status === 'scanned_confirming'" role="status">
            {{ qrSession.credentialSaved ? t('workforce.channels.qrCredSavedVerifying') : t('workforce.channels.qrConfirming') }}
            <a v-if="qrSession.authorizationUrl" :href="qrSession.authorizationUrl" target="_blank" rel="noopener noreferrer">{{ t('workforce.channels.feishuGoAuthorize') }}</a>
          </div>
          <div v-else-if="!qrError" role="status">
            {{ qrSession?.status === 'authorized' ? t('workforce.channels.qrAuthorizedSaved') : t('workforce.channels.qrCheckingStatus') }}
          </div>

          <NAlert v-if="qrError" type="warning" role="status">{{ qrError }}</NAlert>
          <div class="qr-actions">
            <NButton v-if="qrQueryTimedOut" size="tiny" text type="primary" @click="resumeQrPolling">{{ t('workforce.channels.qrResumePoll') }}</NButton>
            <NButton v-if="currentPlatform !== 'feishu' && qrOutcomeUnknown && !qrSession?.credentialSaved" size="tiny" text type="primary" :disabled="qrLoading" @click="refreshQrCode(true)">{{ t('workforce.channels.qrRestartScan') }}</NButton>
            <NButton v-else-if="currentPlatform === 'feishu' && qrOutcomeUnknown && !qrSession?.credentialSaved && qrSecondsLeft === 0" size="tiny" text type="primary" :disabled="qrLoading" @click="refreshQrCode(true)">{{ t('workforce.channels.qrReviewAndRescan') }}</NButton>
            <NButton v-else-if="!qrCanRecheck && !qrLoading && (qrError || !qrLink) && qrSession?.status !== 'authorized' && (currentPlatform !== 'feishu' || !qrSession || ['expired', 'denied', 'failed', 'cancelled'].includes(qrSession.registrationState || ''))" size="tiny" text type="primary" @click="refreshQrCode()">{{ t('workforce.channels.qrRefresh') }}</NButton>
            <NButton
              v-if="realPlatform && currentPlatform !== 'feishu' && activeQrSessionId && !qrSession?.feishuFailure && qrSession?.status !== 'expired' && qrSession?.status !== 'authorized' && qrSession?.registrationState !== 'ready'"
              size="tiny" text @click="cancelQrWaiting"
            >{{ t('workforce.channels.stopWaiting') }}</NButton>
            <NButton v-if="realPlatform && qrCanRecheck" size="tiny" text type="primary" :disabled="qrLoading" :loading="qrConfirming" @click="retryQrCheck">
              {{ currentPlatform === 'dingtalk' ? t('workforce.channels.qrRecheckSaveDingtalk') : t('workforce.channels.qrRecheck') }}
            </NButton>
            <NButton v-if="realPlatform && qrSession?.feishuFailure?.canReauthorize && qrSecondsLeft === 0" size="tiny" type="primary" :disabled="qrLoading || qrConfirming" @click="loadQrCodeForPlatform('feishu', true, qrSession.sessionId)">{{ t('workforce.channels.qrReauthorize') }}</NButton>
            <NButton
              v-if="isDevMode && !realPlatform"
              size="tiny" :loading="qrConfirming"
              :disabled="qrLoading || !activeQrSessionId || qrSession?.status === 'expired'"
              @click="handleChannelQrSuccess(currentPlatform)"
            >{{ t('workforce.channels.qrDevSimulate') }}</NButton>
          </div>
        </div>

        <div v-else class="onboarding-form-pane">
          <div class="ofp-form">
            <NForm label-placement="top">
              <NFormItem :label="onboardingMeta.idLabel">
                <NInput
                  v-model:value="appBindForm[onboardingMeta.idField]"
                  :input-props="{'aria-label': onboardingMeta.idLabel}"
                  @update:value="onAppBindFieldChange"
                />
              </NFormItem>
              <NFormItem :label="onboardingMeta.secretLabel">
                <NInput
                  v-model:value="appBindForm[onboardingMeta.secretField]"
                  type="password" show-password-on="click"
                  :input-props="{'aria-label': onboardingMeta.secretLabel, autocomplete: 'off'}"
                  @update:value="onAppBindFieldChange"
                />
              </NFormItem>
            </NForm>

            <NAlert v-if="appBindForm.errorMsg" type="error" role="alert">{{ appBindForm.errorMsg }}</NAlert>
            <div class="form-test-actions">
              <NButton v-if="!realPlatform" size="small" secondary :loading="appBindForm.isTesting" :disabled="appBindForm.isSaving" @click="runChannelConnectivityTest()">
                {{ currentPlatform === 'wecom' ? t('workforce.channels.checkFormatAction') : t('workforce.channels.verifyConnAction') }}
              </NButton>
              <NButton
                type="primary" size="small" :loading="appBindForm.isSaving"
                :disabled="appBindForm.isTesting || (!realPlatform && !appBindForm.testReceipt && !appBindForm.formatOnly) || !appBindForm[onboardingMeta.idField].trim() || !appBindForm[onboardingMeta.secretField].trim()"
                @click="handleSaveAppBinding()"
              >{{ realPlatform ? t('workforce.channels.verifyAndSaveAction') : t('workforce.channels.confirmBindEnableAction') }}</NButton>
            </div>
            <p v-if="appBindForm.testReceipt || appBindForm.formatOnly" class="tr-receipt-msg" role="status">
              {{ appBindForm.formatOnly ? t('workforce.channels.formatCheckShort') : t('workforce.channels.credVerifiedWithLatency', { latency: appBindForm.testLatency }) }}
            </p>
          </div>
          <a class="onboarding-link" :href="onboardingMeta.consoleUrl" target="_blank" rel="noopener noreferrer">
            {{ onboardingMeta.consoleLabel }} <span aria-hidden="true">↗</span>
          </a>
        </div>
      </div>

      <template v-else-if="!realPlatform && currentPlatform === 'feishu' && feishuChannel">
        <div class="ch-section">
          <div class="cs-header-flex">
            <div>
              <h4 class="cs-title">{{ t('workforce.channels.feishuGroupTitle') }}</h4>
              <p class="cs-sub">
                {{ t('workforce.channels.feishuGroupSubtitle') }}
              </p>
            </div>
            <div style="display: flex; gap: 8px; flex-wrap: wrap; align-items: center;">
              <template v-if="isFeishuPolicyDirty">
                <NButton size="tiny" :disabled="isSavingChannelSection" @click="cancelFeishuPolicy">{{ t('common.action.cancel') }}</NButton>
                <NButton size="tiny" type="primary" :loading="isSavingChannelSection" @click="saveFeishuPolicy">{{ t('common.action.save') }}</NButton>
              </template>
              <NButton size="tiny" type="primary" secondary @click="openAddFeishuRule">
                {{ t('workforce.channels.feishuAddRuleAction') }}
              </NButton>
              <NButton size="tiny" secondary @click="feishuRuleTestInput = ''; feishuRuleTestResult = null; showFeishuRuleTesterModal = true">
                {{ t('workforce.channels.feishuOpenTesterAction') }}
              </NButton>
            </div>
          </div>

          <div class="policy-rows">
            <div class="feishu-rules-list-box">
              <div class="frl-header">
                <span class="frl-title">{{ t('workforce.channels.feishuRulesListTitle') }}</span>
              </div>
              <div class="rules-table-scroll">
                <table class="feishu-rules-table">
                  <thead>
                    <tr>
                      <th style="width: 140px;">{{ t('workforce.channels.colRuleName') }}</th>
                      <th style="width: 100px;">{{ t('workforce.channels.colMatchType') }}</th>
                      <th>{{ t('workforce.channels.colMatchPattern') }}</th>
                      <th style="width: 90px;">{{ t('workforce.channels.colStatus') }}</th>
                      <th style="width: 110px;">{{ t('workforce.channels.colActions') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="rule in (feishuChannel.capabilities.feishuRules || [])" :key="rule.id">
                      <td><strong>{{ rule.name }}</strong></td>
                      <td>
                        <NTag size="tiny" :type="rule.type === 'keyword' ? 'info' : 'warning'" round>
                          {{ rule.type === 'keyword' ? t('workforce.channels.typeKeyword') : t('workforce.channels.typeAdvancedRegex') }}
                        </NTag>
                      </td>
                      <td>
                        <code>{{ rule.pattern }}</code>
                        <span v-if="rule.description" class="rule-desc-inline">({{ rule.description }})</span>
                      </td>
                      <td>
                        <NSwitch
                          size="small"
                          :value="rule.enabled"
                          :disabled="isSavingChannelSection"
                          @update:value="v => toggleFeishuRuleEnabled(rule.id, v)"
                        />
                      </td>
                      <td>
                        <NButton size="tiny" quaternary @click="openEditFeishuRule(rule)">{{ t('common.action.edit') }}</NButton>
                        <NButton size="tiny" type="error" quaternary :disabled="isSavingChannelSection" @click="deleteFeishuRule(rule.id)">{{ t('common.action.delete') }}</NButton>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>

            <div class="p-row">
              <div class="p-info">
                <strong>{{ t('workforce.channels.keepRecentTitle') }}</strong>
                <p>{{ t('workforce.channels.feishuKeepRecentDesc') }}</p>
              </div>
              <NSwitch
                v-model:value="feishuChannel.capabilities.recentContextEnabled"
                @update:value="emit('dirty')"
              />
            </div>

            <div v-if="feishuChannel.capabilities.recentContextEnabled" class="slider-row">
              <span class="slider-lbl">{{ t('workforce.channels.keepRecentSliderLabel') }}</span>
              <NSlider
                :value="feishuChannel.capabilities.recentContextWindow ?? 20"
                :min="5"
                :max="100"
                :step="5"
                class="context-window-slider"
                @update:value="(v: number) => { feishuChannel!.capabilities.recentContextWindow = v; emit('dirty'); }"
              />
              <span class="slider-val">{{ t('workforce.channels.recentMsgCount', { count: feishuChannel.capabilities.recentContextWindow ?? '' }) }}</span>
            </div>
            <p style="margin: 4px 0 0 0; font-size: 12px; color: var(--id-text-secondary);">
              {{ t('workforce.channels.recentMsgRangeHint') }}
            </p>
          </div>
        </div>
      </template>

      <template v-else-if="!realPlatform && currentPlatform === 'wecom' && wecomChannel">
        <div class="ch-section">
          <div class="card-edit-header">
            <h4 class="cs-title">{{ t('workforce.channels.wecomGroupTitle') }}</h4>
            <div v-if="isWecomPolicyDirty" class="card-edit-actions">
              <NButton size="small" :disabled="isSavingChannelSection" @click="cancelWecomPolicy">{{ t('common.action.cancel') }}</NButton>
              <NButton size="small" type="primary" :loading="isSavingChannelSection" @click="saveWecomPolicy">{{ t('common.action.save') }}</NButton>
            </div>
          </div>
          <div class="policy-rows">
            <div class="p-row disabled-row">
              <div class="p-info">
                <strong>{{ t('workforce.channels.wecomFullListenTitle') }}</strong>
                <p class="text-muted">{{ t('workforce.channels.wecomFullListenDesc') }}</p>
              </div>
              <NTag size="tiny" type="default">{{ t('workforce.channels.platformUnsupportedTag') }}</NTag>
            </div>

            <div class="p-row">
              <div class="p-info">
                <strong>{{ t('workforce.channels.wecomKeepRecentTitle') }}</strong>
                <p>{{ t('workforce.channels.wecomKeepRecentDesc') }}</p>
              </div>
              <NSwitch
                v-model:value="wecomChannel.capabilities.recentContextEnabled"
                @update:value="emit('dirty')"
              />
            </div>

            <div v-if="wecomChannel.capabilities.recentContextEnabled" class="slider-row">
              <span class="slider-lbl">{{ t('workforce.channels.reviewMsgSliderLabel') }}</span>
              <NSlider
                :value="wecomChannel.capabilities.recentContextWindow ?? 20"
                :min="5"
                :max="100"
                :step="5"
                class="context-window-slider"
                @update:value="(v: number) => { wecomChannel!.capabilities.recentContextWindow = v; emit('dirty'); }"
              />
              <span class="slider-val">{{ t('workforce.channels.recentMsgCount', { count: wecomChannel.capabilities.recentContextWindow ?? '' }) }}</span>
            </div>
            <p style="margin: 4px 0 0 0; font-size: 12px; color: var(--id-text-secondary);">
              {{ t('workforce.channels.recentMsgRangeHint') }}
            </p>
          </div>
        </div>
      </template>

      <template v-else-if="currentPlatform === 'dingtalk' && dingtalkChannel">
        <div class="ch-section">
          <h4 class="cs-title">{{ realPlatform ? t('workforce.channels.dingtalkGroupTitleReal') : t('workforce.channels.dingtalkGroupTitleMock') }}</h4>
          <div class="policy-rows">
            <div class="p-row">
              <div class="p-info">
                <strong>{{ t('workforce.channels.dingtalkMentionTitle') }}</strong>
                <p>{{ t('workforce.channels.dingtalkMentionDesc') }}</p>
              </div>
              <NTag size="small" type="default">{{ t('workforce.channels.unverifiedTag') }}</NTag>
            </div>

            <div v-if="!realPlatform" class="p-row disabled-row">
              <div class="p-info">
                <strong>{{ t('workforce.channels.dingtalkUnsupportedTitle') }}</strong>
                <p class="text-muted">{{ t('workforce.channels.dingtalkUnsupportedDesc') }}</p>
              </div>
              <NTag size="tiny" type="default">{{ t('workforce.channels.platformUnsupportedTag') }}</NTag>
            </div>
          </div>
        </div>
      </template>

      <WorkforceGroupPolicies
        v-else-if="realPlatform && currentChannel && isActiveTab"
        :channel="currentPlatform"
        :workspace="activeWorkspaceId"
        :employee-id="employee.id"
        :can-manage="canManage"
      />

      <NAlert v-if="channelNeedsWhitelist" type="info" :aria-label="t('workforce.channels.whitelistNoticeAria')">
        <p>{{ groupMembersAllowed ? t('workforce.channels.whitelistNoticeGroupAllowed') : t('workforce.channels.whitelistNoticeGroupRestricted') }}</p>
        <NButton v-if="canManage" text type="primary" @click="emit('configure-access')">{{ t('workforce.channels.configureAccessAction') }}</NButton>
      </NAlert>

      <div v-if="currentPlatform === 'feishu' && feishuChannel" class="ch-section">
        <details>
          <summary class="cs-title" style="cursor: pointer;">
            {{ t('workforce.channels.bizCapSummaryTitle') }}
            <span class="cs-sub">{{ feishuChannel.businessCapabilities?.length ? t('workforce.channels.bizCapSummaryCount', { count: feishuChannel.businessCapabilities.length }) : t('workforce.channels.bizCapSummaryEmpty') }}</span>
          </summary>
          <p class="cs-sub" style="margin: 12px 0;">
            {{ t('workforce.channels.bizCapDesc') }}
            <span class="text-note">{{ t('workforce.channels.bizCapNote') }}</span>
          </p>
          <div class="business-capabilities-table">
            <table class="cap-matrix-table">
              <thead>
                <tr>
                  <th style="width: 140px;">{{ t('workforce.channels.colBizModule') }}</th>
                  <th style="width: 140px;">{{ t('workforce.channels.colPlatformAuth') }}</th>
                  <th style="width: 150px;">{{ t('workforce.channels.colResourceAccess') }}</th>
                  <th>{{ t('workforce.channels.colAuthDetail') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="!feishuChannel.businessCapabilities?.length"><td colspan="4">{{ t('workforce.channels.bizCapEmpty') }}</td></tr>
                <tr v-for="cap in (feishuChannel.businessCapabilities || [])" :key="cap.id">
                  <td><strong>{{ cap.name }}</strong></td>
                  <td>
                    <NTag size="tiny" :type="cap.platformAuthStatus === 'authorized' ? 'success' : cap.platformAuthStatus === 'partial' ? 'warning' : 'default'">
                      {{ cap.platformAuthStatus === 'authorized' ? t('workforce.channels.authAuthorized') : cap.platformAuthStatus === 'partial' ? t('workforce.channels.authPartial') : cap.platformAuthStatus === 'unauthorized' ? t('workforce.channels.authUnauthorized') : cap.platformAuthStatus === 'not_detected' ? t('workforce.channels.authNotDetected') : t('workforce.channels.authUnknown') }}
                    </NTag>
                  </td>
                  <td>
                    <NTag size="tiny" :type="cap.resourceAccessStatus === 'ready' ? 'success' : cap.resourceAccessStatus === 'pending_collaborator' ? 'warning' : 'default'">
                      {{ cap.resourceAccessStatus === 'ready' ? t('workforce.channels.resReady') : cap.resourceAccessStatus === 'pending_collaborator' ? t('workforce.channels.resPendingCollaborator') : cap.resourceAccessStatus === 'not_configured' ? t('common.state.unconfigured') : t('workforce.channels.resUnconfirmed') }}
                    </NTag>
                  </td>
                  <td class="cap-detail-cell">
                    <span>{{ cap.statusDetail }}</span>
                    <a v-if="realPlatform && cap.id === 'feishu-card-callback'" href="https://open.feishu.cn/document/event-subscription-guide/callback-subscription/add-callback"
                      target="_blank" rel="noopener noreferrer">{{ t('workforce.channels.feishuConfigGuide') }}</a>
                    <a v-if="realPlatform && canManage !== false && cap.authorizationUrl" :href="cap.authorizationUrl"
                      target="_blank" rel="noopener noreferrer">{{ t('workforce.channels.feishuGoAuthorize') }}</a>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </details>
      </div>
    </div>

    <!-- 智能换绑判定弹窗 -->
    <NModal v-model:show="showRebindModal" preset="card" :title="t('workforce.channels.rebindModalTitle', { bot: rebindPlatform === 'feishu' ? t('workforce.channels.rebindBotFeishu') : rebindPlatform === 'wecom' ? t('workforce.channels.rebindBotWecom') : t('workforce.channels.rebindBotDingtalk') })" style="width: min(580px, 94vw);">
      <div class="rebind-modal-content">
        <div style="margin-bottom: 14px;">
          <NAlert v-if="!isSwitchingRobot" type="info" :show-icon="true">
            {{ t('workforce.channels.rebindSameBotInfo') }}
          </NAlert>
          <NAlert v-else type="warning" :show-icon="true" :aria-label="t('workforce.channels.rebindImpactAria')">
            <p>{{ t('workforce.channels.rebindImpactIntro') }}</p>
            <template v-if="rebindImpact">
              <ul style="margin: 6px 0 0 16px; padding: 0; line-height: 1.6; font-size: 12px;">
                <li>{{ t('workforce.channels.rebindImpactCounts', { allow: rebindImpact.allow_entries, deny: rebindImpact.deny_entries }) }}</li>
                <li v-if="rebindImpact.deny_entries">{{ t('workforce.channels.rebindImpactDenyWarning') }}</li>
                <li v-if="rebindImpact.package_names.length">{{ t('workforce.channels.rebindImpactPackages', { names: rebindImpact.package_names.join(listSeparator()) }) }}</li>
                <li v-if="rebindImpact.package_deny_names.length">{{ t('workforce.channels.rebindImpactPackageDenies', { names: rebindImpact.package_deny_names.join(listSeparator()) }) }}</li>
                <li v-if="rebindImpact.sharing_names.length">{{ t('workforce.channels.rebindImpactSharing', { names: rebindImpact.sharing_names.join(listSeparator()) }) }}</li>
                <li v-if="rebindImpact.notification_names.length">{{ t('workforce.channels.rebindImpactNotifications', { names: rebindImpact.notification_names.join(listSeparator()) }) }}</li>
              </ul>
            </template>
            <template v-else-if="rebindImpactError">
              <p role="alert">{{ rebindImpactError }}</p>
              <NButton size="small" @click="rebindImpactRetry++">{{ t('workforce.channels.rebindImpactReload') }}</NButton>
            </template>
            <p v-else-if="realPlatform" role="status">{{ t('workforce.channels.rebindImpactLoading') }}</p>
          </NAlert>
        </div>

        <NForm label-placement="top">
          <template v-if="rebindPlatform === 'wecom'">
            <NFormItem :label="t('workforce.channels.rebindWecomIdLabel')">
              <NInput v-model:value="rebindForm.botId" :placeholder="t('workforce.channels.rebindWecomIdPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
            <NFormItem label="Secret">
              <NInput v-model:value="rebindForm.botSecret" type="password" show-password-on="click" :placeholder="t('workforce.channels.rebindWecomSecretPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
          </template>
          <template v-else-if="rebindPlatform === 'dingtalk'">
            <NFormItem :label="t('workforce.channels.rebindDingtalkIdLabel')">
              <NInput v-model:value="rebindForm.appKey" :placeholder="t('workforce.channels.rebindDingtalkIdPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
            <NFormItem :label="t('workforce.channels.dingtalkSecretLabel')">
              <NInput v-model:value="rebindForm.appSecret" type="password" show-password-on="click" :placeholder="t('workforce.channels.rebindDingtalkSecretPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
          </template>
          <template v-else>
            <NFormItem :label="t('workforce.channels.rebindFeishuIdLabel')">
              <NInput v-model:value="rebindForm.appId" :placeholder="t('workforce.channels.rebindFeishuIdPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
            <NFormItem :label="t('workforce.channels.rebindFeishuSecretLabel')">
              <NInput v-model:value="rebindForm.appSecret" type="password" show-password-on="click" :placeholder="t('workforce.channels.rebindFeishuSecretPlaceholder')" @update:value="onRebindFieldChange" />
            </NFormItem>
          </template>

          <NAlert v-if="rebindForm.errorMsg" type="error" :show-icon="true" style="margin-bottom: 10px;">
            {{ rebindForm.errorMsg }}
          </NAlert>

          <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 10px;">
            <NButton v-if="!realPlatform" size="small" secondary :loading="rebindForm.isTesting" @click="runRebindConnectivityTest">
              {{ rebindPlatform === 'wecom' ? t('workforce.channels.rebindCheckNewFormat') : t('workforce.channels.rebindVerifyNewConn') }}
            </NButton>
            <span v-if="rebindForm.testReceipt || rebindForm.formatOnly" style="font-size: 12px; color: var(--id-status-success);">
              {{ rebindForm.formatOnly ? t('workforce.channels.rebindFormatShort') : t('workforce.channels.rebindVerifiedShort', { latency: rebindForm.testLatency }) }}
            </span>
          </div>

          <div v-if="isSwitchingRobot" style="margin-top: 12px; padding: 10px; background: var(--id-status-danger-soft); border: 1px solid var(--id-status-danger-border); border-radius: var(--id-radius-md);">
            <NCheckbox v-model:checked="rebindForm.confirmedImpact" :disabled="realPlatform && !rebindImpact">
              <strong style="color: var(--id-status-danger);">{{ t('workforce.channels.rebindConfirmCheckbox') }}</strong>
            </NCheckbox>
          </div>
        </NForm>
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap;">
          <span v-if="rebindConfigurationChanged" role="status">{{ t('workforce.channels.rebindConfigChangedLong') }}</span>
          <NButton @click="showRebindModal = false">{{ t('common.action.cancel') }}</NButton>
          <NButton
            type="primary"
            :loading="rebindForm.isSaving"
            :disabled="rebindConfigurationChanged || (!realPlatform && !rebindForm.testReceipt && !(rebindPlatform === 'wecom' && rebindForm.formatOnly)) || (isSwitchingRobot && (!rebindForm.confirmedImpact || (realPlatform && !rebindImpact)))"
            @click="handleExecuteRebind"
          >
            {{ isSwitchingRobot ? t('workforce.channels.rebindConfirmSwitchAction') : realPlatform ? t('workforce.channels.rebindVerifyUpdateAction') : t('workforce.channels.rebindSaveUpdateAction') }}
          </NButton>
        </div>
      </template>
    </NModal>

    <!-- 飞书多规则匹配创建/编辑弹窗 -->
    <NModal v-model:show="showFeishuRuleModal" preset="card" :title="editingFeishuRule?.id ? t('workforce.channels.feishuModalEditTitle') : t('workforce.channels.feishuModalAddTitle')" style="width: min(540px, 94vw);">
      <NForm v-if="editingFeishuRule" label-placement="top">
        <NFormItem :label="t('workforce.channels.colRuleName')">
          <NInput v-model:value="editingFeishuRule.name" :placeholder="t('workforce.channels.feishuRuleNamePlaceholder')" />
        </NFormItem>
        <NFormItem :label="t('workforce.channels.feishuMatchMethodLabel')">
          <NRadioGroup v-model:value="editingFeishuRule.type">
            <NSpace wrap>
              <NRadio value="keyword">{{ t('workforce.channels.feishuMatchKeywordOption') }}</NRadio>
              <NRadio value="regex">{{ t('workforce.channels.feishuMatchRegexOption') }}</NRadio>
            </NSpace>
          </NRadioGroup>
        </NFormItem>

        <div v-if="editingFeishuRule.type === 'regex'" style="margin-bottom: 12px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px;">
          <span style="font-size: 12px; font-weight: 600; color: var(--id-text-primary);">{{ t('workforce.channels.feishuRegexTemplatesLabel') }}</span>
          <div style="display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px;">
            <NButton
              v-for="tpl in feishuRegexTemplates"
              :key="tpl.pattern"
              size="tiny"
              secondary
              @click="applyFeishuRegexTemplate(tpl.pattern, tpl.description)"
            >
              {{ tpl.label }}
            </NButton>
          </div>
        </div>

        <NFormItem :label="editingFeishuRule.type === 'keyword' ? t('workforce.channels.feishuPatternKeywordLabel') : t('workforce.channels.feishuPatternRegexLabel')">
          <NInput v-model:value="editingFeishuRule.pattern" :placeholder="editingFeishuRule.type === 'keyword' ? t('workforce.channels.feishuPatternKeywordPlaceholder') : t('workforce.channels.feishuPatternRegexPlaceholder')" />
        </NFormItem>
        <NFormItem :label="t('workforce.channels.feishuRuleDescLabel')">
          <NInput :value="editingFeishuRule.description || ''" :placeholder="t('workforce.channels.feishuRuleDescPlaceholder')" @update:value="v => editingFeishuRule!.description = v" />
        </NFormItem>
        <NFormItem :label="t('workforce.channels.feishuRuleEnableLabel')">
          <NSwitch v-model:value="editingFeishuRule.enabled" />
        </NFormItem>
      </NForm>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap;">
          <NButton :disabled="isSavingChannelSection" @click="showFeishuRuleModal = false">{{ t('common.action.cancel') }}</NButton>
          <NButton type="primary" :loading="isSavingChannelSection" @click="saveFeishuRule">{{ t('workforce.channels.saveRuleAction') }}</NButton>
        </div>
      </template>
    </NModal>

    <!-- 飞书规则命中实时测试器 -->
    <NModal v-model:show="showFeishuRuleTesterModal" preset="card" :title="t('workforce.channels.testerModalTitle')" style="width: min(520px, 94vw);">
      <div style="display: flex; flex-direction: column; gap: 12px;">
        <p style="font-size: 13px; color: var(--id-text-secondary); margin: 0;">{{ t('workforce.channels.testerDesc') }}</p>
        <NInput
          v-model:value="feishuRuleTestInput"
          type="textarea"
          :rows="3"
          :placeholder="t('workforce.channels.testerPlaceholder')"
        />
        <div style="display: flex; justify-content: flex-end;">
          <NButton type="primary" size="small" @click="testFeishuRulesMatch">{{ t('workforce.channels.testerRunAction') }}</NButton>
        </div>

        <div v-if="feishuRuleTestResult" style="padding: 12px; border-radius: var(--id-radius-md);" :style="{ background: feishuRuleTestResult.matched ? 'var(--id-status-success-soft)' : 'var(--id-status-danger-soft)', border: feishuRuleTestResult.matched ? '1px solid var(--id-status-success-border)' : '1px solid var(--id-status-danger-border)' }">
          <div style="font-weight: 600; font-size: 13px;" :style="{ color: feishuRuleTestResult.matched ? 'var(--id-status-success)' : 'var(--id-status-danger)' }">
            {{ feishuRuleTestResult.matched ? t('workforce.channels.testerHitTitle', { name: feishuRuleTestResult.ruleName ?? '' }) : t('workforce.channels.testerMissTitle') }}
          </div>
          <p style="margin: 4px 0 0 0; font-size: 12px; color: var(--id-text-secondary);">{{ feishuRuleTestResult.reason }}</p>
        </div>
      </div>
    </NModal>

    <!-- 群消息共享规则新建/编辑弹窗 -->

  </div>
</template>

<style scoped>
@import './workforce-shared.css';

.channel-config-box {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-top: 10px;
}

.ch-tab-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.ch-tab-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--id-text-placeholder);
}

.ch-tab-dot.is-connected {
  background: var(--id-status-success-dot);
}

.ch-tab-dot.is-pending {
  background: var(--id-status-warning-dot);
}

.ch-form-sections {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.unconnected-channel-card {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.ucc-header-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: start;
  gap: 12px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--id-border-hairline);
}

.ucc-logo-heading {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.ucc-title-col h3 {
  font-size: 15px;
  font-weight: 600;
  color: var(--id-text-primary);
  margin: 0 0 4px 0;
}

.ucc-title-col p {
  font-size: 12px;
  color: var(--id-text-secondary);
  margin: 0;
}

.onboarding-choice-actions, .qr-actions, .form-test-actions {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}

.onboarding-qr-pane {
  display: grid;
  gap: 12px;
}

.qr-actions:empty {
  display: none;
}

.qr-pane-body, .onboarding-form-pane {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 24px;
  align-items: center;
  width: fit-content;
  max-width: 100%;
}

.qr-code-art {
  display: grid;
  place-items: center;
  min-width: 184px;
  min-height: 184px;
  padding: 8px;
  background: #fff;
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
}

.qr-code-art:has(> .feishu-qr-expanded) {
  grid-template-columns: minmax(0, 1fr);
}

.qr-svg-img {
  display: block;
  width: 168px;
  height: 168px;
}

.qr-details {
  display: grid;
  gap: 8px;
  justify-items: start;
}

.qr-details p, .qr-note {
  margin: 0;
}

.qr-countdown, .qr-name {
  color: var(--id-text-secondary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.onboarding-link {
  width: fit-content;
  color: var(--id-text-link, var(--id-accent-primary));
  font-size: 13px;
  font-weight: 500;
  text-decoration: underline;
  text-underline-offset: 3px;
}

.onboarding-form-pane {
  grid-template-columns: minmax(220px, 340px) minmax(0, 1fr);
  align-items: start;
}

.onboarding-form-pane > .onboarding-link {
  margin-top: 30px;
}

.form-test-actions {
  margin-top: 4px;
}

.tr-receipt-msg {
  margin: 8px 0 0;
}

.business-capabilities-table,
.rules-table-scroll {
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
}

.cap-matrix-table,
.feishu-rules-table {
  width: 100%;
  min-width: 580px;
  border-collapse: collapse;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.cap-matrix-table th,
.cap-matrix-table td,
.feishu-rules-table th,
.feishu-rules-table td {
  padding: 8px 10px;
  text-align: left;
  border-bottom: 1px solid var(--id-border-hairline);
}

.cap-matrix-table th,
.feishu-rules-table th {
  background: var(--id-bg-subtle);
  font-weight: 600;
  color: var(--id-text-secondary);
}

.cap-detail-cell {
  color: var(--id-text-secondary);
  line-height: 1.5;
}

.feishu-rules-list-box {
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 12px;
  margin: 8px 0;
}

.frl-header {
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
  margin-bottom: 8px;
}

.rule-desc-inline {
  color: var(--id-text-muted);
  font-size: 12px;
  margin-left: 6px;
}

.channel-lifecycle-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 10px 14px;
}

.clb-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12px;
}

.clb-title { font-weight: 600; color: var(--id-text-primary); }
.clb-appid { color: var(--id-text-secondary); font-family: var(--id-font-mono); word-break: break-all; }
.clb-time { color: var(--id-text-muted); font-size: 12px; font-variant-numeric: tabular-nums; }
.clb-actions { display: flex; gap: 8px; flex-wrap: wrap; }

.policy-rows {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.slider-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 12px;
}

.context-window-slider {
  width: min(240px, 100%);
}

.slider-lbl { color: var(--id-text-secondary); }
.slider-val { font-weight: 600; font-family: var(--id-font-mono); font-variant-numeric: tabular-nums; color: var(--id-text-primary); }

.sharing-rules-grid {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sharing-rule-card {
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.src-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.src-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.src-name-row strong {
  font-size: 13px;
  color: var(--id-text-primary);
}

.src-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.src-details {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
}

.src-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.sr-lbl { color: var(--id-text-secondary); min-width: 110px; }
.sr-val { color: var(--id-text-primary); font-weight: 500; word-break: break-word; }

.src-error-note {
  font-size: 12px;
  color: var(--id-status-danger);
  background: var(--id-status-danger-soft);
  padding: 4px 8px;
  border-radius: var(--id-radius-sm);
}

.ch-notice {
  font-size: 12px;
  padding: 10px 14px;
  border-radius: var(--id-radius-md);
  line-height: 1.5;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  color: var(--id-text-secondary);
}

.feishu-notice { background: var(--id-status-info-soft); border: 1px solid var(--id-status-info-border); color: var(--id-status-info); }
.dingtalk-notice { background: var(--id-status-warning-soft); border: 1px solid var(--id-status-warning-border); color: var(--id-status-warning); }

:deep(.n-tabs.n-tabs--segment-type .n-tabs-tab .n-tabs-tab__label) {
  color: var(--id-text-secondary) !important;
  font-weight: 500 !important;
}

:deep(.n-tabs.n-tabs--segment-type .n-tabs-tab.n-tabs-tab--active .n-tabs-tab__label) {
  color: var(--id-text-primary) !important;
  font-weight: 600 !important;
}

@media (max-width: 860px) {
  .unconnected-channel-card {
    padding: 14px;
  }
}

@media (max-width: 760px) {
  .qr-pane-body,
  .onboarding-form-pane {
    grid-template-columns: minmax(0, 1fr);
  }

  .onboarding-form-pane > .onboarding-link {
    margin-top: 0;
  }

  :deep(.channel-platform-tabs .n-tabs-rail) {
    flex-wrap: wrap;
    height: auto;
    padding: 4px;
    gap: 4px;
  }

  :deep(.channel-platform-tabs .n-tabs-capsule) {
    display: none;
  }

  :deep(.channel-platform-tabs .n-tabs-tab-wrapper) {
    flex: 1 1 130px;
  }

  :deep(.channel-platform-tabs .n-tabs-tab) {
    padding: 6px 8px;
    border-radius: 6px;
  }

  :deep(.channel-platform-tabs .n-tabs-tab--active) {
    background: var(--id-bg-surface);
    box-shadow: var(--id-shadow-sm);
  }
}
</style>
