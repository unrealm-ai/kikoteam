import { platformRequest, post } from './platform';

export interface MailSettingsFields {
  enabled: boolean;
  registration_verification_required: boolean;
  address: string;
  host: string;
  username: string;
  from: string;
  implicit_tls: boolean;
}
export type MailSettings = MailSettingsFields & {
  version: number;
  source: 'unset' | 'database';
  password_configured: boolean;
};
export type MailSettingsWrite = MailSettingsFields & { version: number; password?: string };

export interface GithubOAuthApp {
  provider: 'github';
  purpose: 'plugin';
  version: number;
  enabled: boolean;
  client_id: string;
  has_client_secret: boolean;
  source: 'unset' | 'database';
  redirect_uri: string;
}
export interface GithubOAuthWrite {
  expected_version: number;
  enabled: boolean;
  client_id?: string;
  client_secret?: string;
  clear_client_secret?: boolean;
}

export interface ChannelDownloadSettings {
  version: number;
  validate_public_ip: boolean;
}
type ChannelDownloadSettingsWrite = Omit<ChannelDownloadSettings, 'version'> & { expected_version: number };

export interface TimezoneSettings { version: number; timezone: string }
const timezonePath = '/platform/timezone-settings';

export interface DeveloperModeSettings { version: number; enabled: boolean }
const developerModePath = '/platform/developer-mode-settings';

export interface WechatDraftSettings { version: number; egress_ip: string }
const wechatDraftPath = '/platform/wechat-draft-settings';

export interface MarketOnboardingSettings { reset_version: number; reset_at: string | null }
const marketOnboardingPath = '/platform/market-onboarding-settings';

export interface TaskLinkSettings { version: number; origin: string; enabled: boolean }
type TaskLinkSettingsWrite = Omit<TaskLinkSettings, 'version'> & { expected_version: number };
const taskLinkPath = '/platform/task-link-settings';

export interface LandingPageSettings {
  version: number;
  enabled: boolean;
  serve_at_root: boolean;
  path_suffix: string;
  html: string;
  public_origin: string;
  url: string;
}
export interface LandingPageSettingsWrite {
  expected_version: number;
  enabled: boolean;
  serve_at_root: boolean;
  path_suffix: string;
  html: string;
}
const landingPagePath = '/platform/landing-page-settings';
const mailPath = '/platform/mail-settings';
const githubPath = '/platform/oauth-apps/github';
const channelDownloadPath = '/platform/channel-download-settings';
const bounded = (signal: AbortSignal) => AbortSignal.any([signal, AbortSignal.timeout(20_000)]);
const update = <T>(path: string, data: unknown, signal: AbortSignal) =>
  platformRequest<T>(path, { method: 'PATCH', body: JSON.stringify(data), signal: bounded(signal) });

export const platformSettings = {
  developerMode: (signal: AbortSignal) => platformRequest<DeveloperModeSettings>(developerModePath, {signal: bounded(signal)}),
  saveDeveloperMode: (data: {expected_version: number; enabled: boolean}, signal: AbortSignal) =>
    update<DeveloperModeSettings>(developerModePath, data, signal),
  timezone: (signal: AbortSignal) => platformRequest<TimezoneSettings>(timezonePath, {signal: bounded(signal)}),
  saveTimezone: (data: {expected_version: number; timezone: string}, signal: AbortSignal) =>
    update<TimezoneSettings>(timezonePath, data, signal),
  marketOnboarding: (signal: AbortSignal) =>
    platformRequest<MarketOnboardingSettings>(marketOnboardingPath, { signal: bounded(signal) }),
  resetMarketOnboarding: (data: { expected_version: number }, signal: AbortSignal) =>
    platformRequest<MarketOnboardingSettings>(marketOnboardingPath + '/reset', { ...post(data), signal: bounded(signal) }),
  mail: (signal: AbortSignal) => platformRequest<MailSettings>(mailPath, { signal: bounded(signal) }),
  saveMail: (data: MailSettingsWrite & { test_receipt?: string }, signal: AbortSignal) => update<MailSettings>(mailPath, data, signal),
  testMail: (data: MailSettingsWrite, signal: AbortSignal) =>
    platformRequest<{ok: true; test_receipt: string}>(mailPath + '/test', { ...post(data), signal: bounded(signal) }),
  github: (signal: AbortSignal) => platformRequest<GithubOAuthApp>(githubPath, { signal: bounded(signal) }),
  saveGithub: (data: GithubOAuthWrite, signal: AbortSignal) => update<GithubOAuthApp>(githubPath, data, signal),
  wechatDrafts: (signal: AbortSignal) => platformRequest<WechatDraftSettings>(wechatDraftPath, { signal: bounded(signal) }),
  saveWechatDrafts: (data: { expected_version: number; egress_ip: string }, signal: AbortSignal) => update<WechatDraftSettings>(wechatDraftPath, data, signal),
  wechatDraftSetup: (signal: AbortSignal) => platformRequest<{ egress_ip: string }>('/integrations/wechat-drafts/setup', { signal: bounded(signal) }),
  taskLinks: (signal: AbortSignal) => platformRequest<TaskLinkSettings>(taskLinkPath, { signal: bounded(signal) }),
  saveTaskLinks: (data: TaskLinkSettingsWrite, signal: AbortSignal) => update<TaskLinkSettings>(taskLinkPath, data, signal),
  landingPage: (signal: AbortSignal) => platformRequest<LandingPageSettings>(landingPagePath, { signal: bounded(signal) }),
  saveLandingPage: (data: LandingPageSettingsWrite, signal: AbortSignal) => update<LandingPageSettings>(landingPagePath, data, signal),
  channelDownloads: (signal: AbortSignal) => platformRequest<ChannelDownloadSettings>(channelDownloadPath, { signal: bounded(signal) }),
  saveChannelDownloads: (data: ChannelDownloadSettingsWrite, signal: AbortSignal) =>
    update<ChannelDownloadSettings>(channelDownloadPath, data, signal),
};
