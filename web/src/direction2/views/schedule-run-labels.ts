import { t, type MessageKey } from '../i18n';

const reasonKeys: Record<string, MessageKey> = {
  missed_while_offline: 'chat.schedule.reason.missedWhileOffline',
  agent_disabled: 'chat.schedule.reason.agentDisabled',
  task_space_archived: 'chat.schedule.reason.taskSpaceArchived',
};
const stateKeys: Record<string, MessageKey> = {
  queued: 'chat.schedule.execStatus.queued',
  started: 'chat.schedule.execStatus.running',
  running: 'chat.schedule.execStatus.running',
  completed: 'chat.schedule.execStatus.completed',
  failed: 'chat.schedule.execStatus.failed',
  rejected: 'chat.schedule.execStatus.rejected',
  canceled: 'common.state.cancelled',
  interrupted: 'chat.schedule.execStatus.interrupted',
};
export function scheduleRunReason(code: string) {
  const key = reasonKeys[code];
  if (key) return t(key);
  if (code.includes('archived')) return t('chat.schedule.reason.sourceArchived');
  if (code.includes('revoked')) return t('chat.schedule.reason.sourceRevoked');
  return code;
}
export function scheduleExecutionStatus(code: string) {
  const key = stateKeys[code];
  return key ? t(key) : code;
}
