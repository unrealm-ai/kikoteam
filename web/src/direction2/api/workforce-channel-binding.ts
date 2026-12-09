import { isZh, t } from '../i18n';
import type { ChannelBusinessCapability, EmployeeChannelBinding } from '../types';
import type { FeishuBinding } from './feishu';
import {feishuAuthorizationUrl, feishuPermissionReadiness, type FeishuDiagnostics, type FeishuPermissionGroup} from './feishu-setup';
import type { UsageResource } from './agent-usage';
import { channelLabels, type ChannelProvider } from './channels';

function channelErrorMessage(code: string): string | undefined {
  switch (code) {
    case 'connection_failed': return t('api.workforce.channel.errConnectionFailed');
    case 'wecom_connection_failed': return t('api.workforce.channel.errWecomConnectionFailed');
    case 'wecom_authentication_failed': return t('api.workforce.channel.errWecomAuthFailed');
    case 'wecom_status_update_failed': return t('api.workforce.channel.errWecomStatusUpdateFailed');
    default: return undefined;
  }
}

export function bindingForWorkforce(binding: FeishuBinding, usage?: UsageResource, diagnostics: FeishuDiagnostics | undefined = binding.permission_diagnostics, groups: FeishuPermissionGroup[] | undefined = binding.permission_groups): EmployeeChannelBinding {
  const provider = binding.provider as ChannelProvider;
  if (!['feishu', 'wecom', 'dingtalk'].includes(provider)) throw new Error(t('api.workforce.channel.unknownProvider'));
  const applied = binding.applied?.connection_generation === binding.connection_generation
    && binding.applied.config_revision === binding.config_revision ? binding.applied : undefined;
  const connected = binding.enabled && applied?.status === 'connected';
  const failed = binding.enabled && applied?.status === 'failed';
  const needsCredentials = applied?.error_code === 'wecom_authentication_failed';
  const access = usage?.usage_config.access;
  const selected = (side: 'allow'|'deny', kind: 'user'|'department'|'group') => (access?.[side] ?? [])
    .filter(value => value.channel === provider && value.kind === kind && value.binding_id === binding.id && value.identity_epoch === binding.identity_epoch).map(value => value.id);
  const groupMembersEnabled = binding.access?.group_members_enabled ?? access?.group_members_enabled;
  return {
    platform: provider, platformName: channelLabels[provider], connectionId: binding.id,
    status: !binding.enabled ? 'disabled' : connected ? 'connected' : 'pending_config',
    statusText: !binding.enabled ? t('api.workforce.channel.statusDisabled') : connected ? t('api.workforce.channel.statusConnected') : needsCredentials ? t('api.workforce.channel.statusAuthFailed') : failed || applied?.status === 'disconnected' ? t('api.workforce.channel.statusReconnecting') : t('api.workforce.channel.statusConnecting'),
    connectionGeneration: binding.connection_generation,
    identityEpoch: binding.identity_epoch,
    configRevision: binding.config_revision,
    credentialStatus: binding.has_secret ? 'saved' : 'unsaved',
    connectionState: connected ? 'connected' : failed ? 'error' : 'disconnected',
    connectionErrorCode: !connected && /^[a-z][a-z0-9_]{0,95}$/.test(applied?.error_code || '') ? applied?.error_code : undefined,
    errorDetail: failed ? channelErrorMessage(applied.error_code || '') || applied.error_code || t('api.workforce.channel.longConnectionFailed') : undefined,
    permissionReady: provider === 'feishu' ? feishuPermissionReadiness(diagnostics) : undefined,
    businessCapabilities:provider==='feishu' ? [...(groups ?? []).map(group => businessCapability(group,binding.app_id)), feishuCardCallbackCapability()] : undefined,
    identityConfirmed: binding.identity_confirmed,
    directoryStatus: binding.directory_status,
    dingtalkProactiveSendPermissionMissing: provider === 'dingtalk' && binding.enabled ? binding.dingtalk_proactive_send_permission_missing : undefined,
    appId: provider === 'feishu' ? binding.app_id : '', appKey: provider === 'dingtalk' ? binding.app_id : '', botId: provider === 'wecom' ? binding.app_id : '',
    lastVerifiedAt: diagnostics?.checked_at || '',
    usageScope: {
      mode: (binding.access?.mode ?? access?.mode) === 'allowlist' ? 'whitelist' : 'all',
      ...(groupMembersEnabled === undefined ? {} : {groupMembersEnabled}),
      whitelistMembers: binding.access?.allow_ids ?? selected('allow','user'),
      whitelistDepartments: binding.access?.allow_department_ids ?? selected('allow','department'),
      blacklistMembers: binding.access?.deny_ids ?? selected('deny','user'),
      allowedGroupIds: binding.access?.allow_chat_ids ?? selected('allow','group'),
    },
    capabilities: { supportsOrdinaryGroup: provider === 'feishu', supportsKeywords: provider === 'feishu', supportsRecentContext: provider !== 'dingtalk',
      ordinaryGroupEnabled: binding.trigger
        ? Boolean(binding.trigger.keywords?.length || binding.trigger.regexes?.length)
        : Boolean(usage?.usage_config.trigger.keywords.some(x=>x.channels.includes(provider)) || usage?.usage_config.trigger.regexes.some(x=>x.channels.includes(provider))),
      recentContextEnabled: binding.history?.enabled ?? Boolean(usage?.usage_config.history.enabled && usage.usage_config.history.channels.includes(provider)),
      recentContextWindow: binding.history?.limit ?? usage?.usage_config.history.limit },
    sharingRules: [], boundGroups: []
  };
}

function businessCapability(group:FeishuPermissionGroup, appId:string):ChannelBusinessCapability {
  const states=group.scopeStates||[];
  const platformAuthStatus=group.status==='granted'?'authorized':group.status==='missing'?(states.some(p=>p.status==='granted')?'partial':'unauthorized'):group.status==='not_detected'?'not_detected':'unknown';
  const missing = states.find(p => p.status === 'missing' || p.status === 'not_detected')?.scope;
  const authorizationUrl = feishuAuthorizationUrl(appId, missing);
  return {
    id:group.id,name:group.label,description:group.note||'',platformAuthStatus,
    ...(authorizationUrl ? {authorizationUrl} : {}),
    resourceAccessStatus:'unknown',
    statusDetail:[group.note,t('api.workforce.channel.resourceAccessUnverified'),
      ...states.map(p=>t('api.workforce.channel.scopePair',{scope:p.scope,status:p.status==='granted'?t('api.workforce.channel.scopeGranted'):p.status==='missing'?t('api.workforce.channel.scopeMissing'):p.status==='not_detected'?t('api.workforce.channel.scopeNotDetected'):t('api.workforce.channel.scopeUnconfirmed')}))
    ].filter(Boolean).join(isZh.value ? '；' : '; ')
  };
}

function feishuCardCallbackCapability(): ChannelBusinessCapability {
  return {
    id: 'feishu-card-callback',
    name: t('api.workforce.channel.cardCallbackName'),
    description: t('api.workforce.channel.cardCallbackDesc'),
    platformAuthStatus: 'unknown',
    resourceAccessStatus: 'unknown',
    statusDetail: t('api.workforce.channel.cardCallbackDetail'),
  };
}
