import { computed, ref, type ComputedRef, type Ref } from 'vue';
import type {
  BuiltinLocale,
  LocaleCode,
  LocaleOption,
  MessageDictionary,
  MessageParams,
  SetLocaleOptions,
} from './types';

import zhCommon from './locales/zh-CN/common';
import zhShell from './locales/zh-CN/shell';
import zhMarket from './locales/zh-CN/market';
import zhChat from './locales/zh-CN/chat';
import zhTasks from './locales/zh-CN/tasks';
import zhWorkforce from './locales/zh-CN/workforce';
import zhChannels from './locales/zh-CN/channels';
import zhTriggers from './locales/zh-CN/triggers';
import zhResources from './locales/zh-CN/resources';
import zhSettings from './locales/zh-CN/settings';
import zhApi from './locales/zh-CN/api';

import enCommon from './locales/en-US/common';
import enShell from './locales/en-US/shell';
import enMarket from './locales/en-US/market';
import enChat from './locales/en-US/chat';
import enTasks from './locales/en-US/tasks';
import enWorkforce from './locales/en-US/workforce';
import enChannels from './locales/en-US/channels';
import enTriggers from './locales/en-US/triggers';
import enResources from './locales/en-US/resources';
import enSettings from './locales/en-US/settings';
import enApi from './locales/en-US/api';

export type {
  BuiltinLocale,
  LocaleCode,
  LocaleOption,
  MessageDictionary,
  MessageParams,
  SetLocaleOptions,
};

type PrefixedKeys<P extends string, T extends Record<string, string>> =
  `${P}.${Extract<keyof T, string>}`;

export type MessageKey =
  | PrefixedKeys<'common', typeof zhCommon>
  | PrefixedKeys<'shell', typeof zhShell>
  | PrefixedKeys<'market', typeof zhMarket>
  | PrefixedKeys<'chat', typeof zhChat>
  | PrefixedKeys<'tasks', typeof zhTasks>
  | PrefixedKeys<'workforce', typeof zhWorkforce>
  | PrefixedKeys<'channels', typeof zhChannels>
  | PrefixedKeys<'triggers', typeof zhTriggers>
  | PrefixedKeys<'resources', typeof zhResources>
  | PrefixedKeys<'settings', typeof zhSettings>
  | PrefixedKeys<'api', typeof zhApi>;

export const DEFAULT_LOCALE: BuiltinLocale = 'zh-CN';
export const FALLBACK_LOCALE: BuiltinLocale = 'en-US';
export const LOCALE_STORAGE_KEY = 'kiko_locale';

const BUILTIN_LOCALE_OPTIONS: readonly LocaleOption[] = [
  {
    code: 'zh-CN',
    shortLabel: '中',
    label: '简体中文',
    htmlLang: 'zh-CN',
    intlLocale: 'zh-CN',
    summaryLang: 'zh',
  },
  {
    code: 'en-US',
    shortLabel: 'EN',
    label: 'English',
    htmlLang: 'en',
    intlLocale: 'en-US',
    summaryLang: 'en',
  },
];

function buildBundle(namespaces: Record<string, Record<string, string>>): MessageDictionary {
  const out: MessageDictionary = {};
  for (const [prefix, entries] of Object.entries(namespaces)) {
    for (const [key, value] of Object.entries(entries)) {
      out[`${prefix}.${key}`] = value;
    }
  }
  return out;
}

const localeRegistry = ref<LocaleOption[]>([...BUILTIN_LOCALE_OPTIONS]);

const messageRegistry: Record<string, MessageDictionary> = {
  'zh-CN': buildBundle({
    common: zhCommon,
    shell: zhShell,
    market: zhMarket,
    chat: zhChat,
    tasks: zhTasks,
    workforce: zhWorkforce,
    channels: zhChannels,
    triggers: zhTriggers,
    resources: zhResources,
    settings: zhSettings,
    api: zhApi,
  }),
  'en-US': buildBundle({
    common: enCommon,
    shell: enShell,
    market: enMarket,
    chat: enChat,
    tasks: enTasks,
    workforce: enWorkforce,
    channels: enChannels,
    triggers: enTriggers,
    resources: enResources,
    settings: enSettings,
    api: enApi,
  }),
};

const registryRevision = ref(0);

function getStorage(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      return window.localStorage;
    }
  } catch {
    return null;
  }
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const s = (globalThis as { localStorage?: Storage }).localStorage;
      return s ?? null;
    }
  } catch {
    return null;
  }
  return null;
}

function readStoredLocale(): LocaleCode | null {
  const storage = getStorage();
  if (!storage) return null;
  try {
    return normalizeLocale(storage.getItem(LOCALE_STORAGE_KEY));
  } catch {
    return null;
  }
}

function writeStoredLocale(code: LocaleCode): void {
  const storage = getStorage();
  if (!storage) return;
  try {
    storage.setItem(LOCALE_STORAGE_KEY, code);
  } catch {
    // Ignore storage quota or privacy-mode errors.
  }
}

export function normalizeLocale(raw: string | null | undefined): LocaleCode | null {
  if (!raw) return null;
  const cleaned = raw.trim().replace(/_/g, '-');
  if (!cleaned) return null;
  const lower = cleaned.toLowerCase();

  for (const opt of localeRegistry.value) {
    if (opt.code.toLowerCase() === lower || opt.htmlLang.toLowerCase() === lower) {
      return opt.code;
    }
  }
  if (lower === 'zh' || lower.startsWith('zh-')) return 'zh-CN';
  if (lower === 'en' || lower.startsWith('en-')) return 'en-US';

  const base = lower.split('-')[0];
  if (base) {
    for (const opt of localeRegistry.value) {
      if (opt.code.toLowerCase().split('-')[0] === base) {
        return opt.code;
      }
    }
  }
  return null;
}

export function detectBrowserLocale(): LocaleCode {
  try {
    if (typeof navigator !== 'undefined') {
      const candidates = Array.isArray(navigator.languages) && navigator.languages.length > 0
        ? navigator.languages
        : navigator.language
          ? [navigator.language]
          : [];
      for (const candidate of candidates) {
        const matched = normalizeLocale(candidate);
        if (matched) return matched;
      }
    }
  } catch {
    // Fall back to default locale.
  }
  return DEFAULT_LOCALE;
}

function readQueryLang(): string | null {
  try {
    if (typeof window === 'undefined' || !window.location) return null;
    const searchLang = new URLSearchParams(window.location.search).get('lang');
    if (searchLang) return searchLang;
    const hash = window.location.hash || '';
    const qIdx = hash.indexOf('?');
    if (qIdx >= 0) {
      const hashLang = new URLSearchParams(hash.slice(qIdx + 1)).get('lang');
      if (hashLang) return hashLang;
    }
  } catch {
    return null;
  }
  return null;
}

function readReferrerLocale(): LocaleCode | null {
  try {
    if (typeof document === 'undefined' || !document.referrer || typeof window === 'undefined' || !window.location) {
      return null;
    }
    const refUrl = new URL(document.referrer);
    if (refUrl.origin !== window.location.origin) return null;
    if (refUrl.pathname === '/en' || refUrl.pathname.startsWith('/en/')) {
      return 'en-US';
    }
  } catch {
    return null;
  }
  return null;
}

function syncDocumentLang(code: LocaleCode): void {
  try {
    if (typeof document !== 'undefined' && document.documentElement) {
      document.documentElement.lang = getLocaleOption(code).htmlLang;
    }
  } catch {
    // Ignore non-DOM environments.
  }
}

export function getLocaleOption(code: LocaleCode = currentLocale.value): LocaleOption {
  const found = localeRegistry.value.find((opt) => opt.code === code);
  return found ?? BUILTIN_LOCALE_OPTIONS[0]!;
}

export function resolveInitialLocale(): LocaleCode {
  const queryLang = readQueryLang();
  if (queryLang) {
    if (queryLang.trim().toLowerCase() === 'auto') {
      const detected = detectBrowserLocale();
      writeStoredLocale(detected);
      return detected;
    }
    const normalized = normalizeLocale(queryLang);
    if (normalized) {
      writeStoredLocale(normalized);
      return normalized;
    }
  }

  const stored = readStoredLocale();
  if (stored) return stored;

  const fromReferrer = readReferrerLocale();
  if (fromReferrer) return fromReferrer;

  return DEFAULT_LOCALE;
}

export const currentLocale: Ref<LocaleCode> = ref<LocaleCode>(DEFAULT_LOCALE);

export const availableLocales: ComputedRef<LocaleOption[]> = computed(() => [
  ...localeRegistry.value,
]);

export const isZh: ComputedRef<boolean> = computed(() => currentLocale.value === 'zh-CN');
export const isEn: ComputedRef<boolean> = computed(() => currentLocale.value === 'en-US');
export const summaryLanguage: ComputedRef<'zh' | 'en'> = computed(
  () => getLocaleOption(currentLocale.value).summaryLang,
);

export function initLocale(): LocaleCode {
  const resolved = resolveInitialLocale();
  currentLocale.value = resolved;
  syncDocumentLang(resolved);
  return resolved;
}

export function setLocale(next: LocaleCode, options: SetLocaleOptions = {}): LocaleCode {
  const normalized = normalizeLocale(next) ?? DEFAULT_LOCALE;
  currentLocale.value = normalized;
  if (options.persist !== false) {
    writeStoredLocale(normalized);
  }
  syncDocumentLang(normalized);
  if (options.syncUrl) {
    try {
      if (typeof window !== 'undefined' && window.location && window.history?.replaceState) {
        const url = new URL(window.location.href);
        if (url.searchParams.has('lang')) {
          url.searchParams.set('lang', normalized === 'en-US' ? 'en' : normalized === 'zh-CN' ? 'zh' : normalized);
          window.history.replaceState(window.history.state, '', url.toString());
        }
      }
    } catch {
      // Ignore history API errors in sandboxed contexts.
    }
  }
  return normalized;
}

export function toggleLocale(options: SetLocaleOptions = {}): LocaleCode {
  const list = localeRegistry.value;
  const idx = list.findIndex((opt) => opt.code === currentLocale.value);
  const next = list[(idx + 1) % list.length]?.code ?? DEFAULT_LOCALE;
  return setLocale(next, options);
}

/**
 * Registers an additional locale at runtime (for future language packs beyond zh-CN and en-US).
 * Missing keys automatically fall back to en-US and then zh-CN.
 */
export function registerLocale(
  option: LocaleOption,
  messages: Partial<Record<MessageKey, string>>,
): void {
  const existingIdx = localeRegistry.value.findIndex((item) => item.code === option.code);
  if (existingIdx >= 0) {
    localeRegistry.value[existingIdx] = option;
  } else {
    localeRegistry.value = [...localeRegistry.value, option];
  }
  const merged: MessageDictionary = { ...(messageRegistry[option.code] ?? {}) };
  for (const [k, v] of Object.entries(messages)) {
    if (typeof v === 'string') merged[k] = v;
  }
  messageRegistry[option.code] = merged;
  registryRevision.value += 1;
}

const INTERPOLATION_RE = /\{([a-zA-Z0-9_]+)\}/g;

function interpolate(template: string, params?: MessageParams): string {
  if (!params) return template;
  return template.replace(INTERPOLATION_RE, (token, name: string) => {
    if (!Object.prototype.hasOwnProperty.call(params, name)) return token;
    const val = params[name];
    return val === undefined ? token : String(val);
  });
}

export function t(key: MessageKey, params?: MessageParams): string {
  void registryRevision.value;
  const active = currentLocale.value;
  const activeDict = messageRegistry[active];
  const raw =
    activeDict?.[key] ??
    (active !== FALLBACK_LOCALE ? messageRegistry[FALLBACK_LOCALE]?.[key] : undefined) ??
    messageRegistry[DEFAULT_LOCALE]?.[key] ??
    key;
  return interpolate(raw, params);
}

export function intlLocale(): string {
  return getLocaleOption(currentLocale.value).intlLocale;
}

function toValidDate(value: string | number | Date | null | undefined): Date | null {
  if (value === null || value === undefined || value === '') return null;
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

export function formatDateTime(
  value: string | number | Date | null | undefined,
  options?: Intl.DateTimeFormatOptions,
  fallback = '',
): string {
  const date = toValidDate(value);
  if (!date) return fallback;
  const loc = intlLocale();
  return options
    ? new Intl.DateTimeFormat(loc, options).format(date)
    : date.toLocaleString(loc);
}

export function formatDate(
  value: string | number | Date | null | undefined,
  options?: Intl.DateTimeFormatOptions,
  fallback = '',
): string {
  const date = toValidDate(value);
  if (!date) return fallback;
  const loc = intlLocale();
  return options
    ? new Intl.DateTimeFormat(loc, options).format(date)
    : date.toLocaleDateString(loc);
}

export function formatTime(
  value: string | number | Date | null | undefined,
  options?: Intl.DateTimeFormatOptions,
  fallback = '',
): string {
  const date = toValidDate(value);
  if (!date) return fallback;
  const loc = intlLocale();
  return options
    ? new Intl.DateTimeFormat(loc, options).format(date)
    : date.toLocaleTimeString(loc);
}

export function formatNumber(value: number, options?: Intl.NumberFormatOptions): string {
  return new Intl.NumberFormat(intlLocale(), options).format(value);
}

export function compareLocaleText(a: string, b: string): number {
  return a.localeCompare(b, intlLocale());
}

export function listSeparator(): string {
  return currentLocale.value === 'zh-CN' ? '、' : ', ';
}

function normalizeSubPath(subPath: string): string {
  return subPath.replace(/^\/+/, '');
}

export function landingUrl(locale: LocaleCode = currentLocale.value): string {
  return locale === 'zh-CN' ? '/' : '/en/';
}

export function docsUrl(subPath = '', locale: LocaleCode = currentLocale.value): string {
  const prefix = locale === 'zh-CN' ? '/docs/' : '/en/docs/';
  const clean = normalizeSubPath(subPath);
  return clean ? `${prefix}${clean}` : prefix;
}

export function blogUrl(subPath = '', locale: LocaleCode = currentLocale.value): string {
  const prefix = locale === 'zh-CN' ? '/blog/' : '/en/blog/';
  const clean = normalizeSubPath(subPath);
  return clean ? `${prefix}${clean}` : prefix;
}

export function templatesUrl(subPath = '', locale: LocaleCode = currentLocale.value): string {
  const prefix = locale === 'zh-CN' ? '/templates/' : '/en/templates/';
  const clean = normalizeSubPath(subPath);
  return clean ? `${prefix}${clean}` : prefix;
}

export function withLangQuery(url: string, locale: LocaleCode = currentLocale.value): string {
  const code = locale === 'zh-CN' ? 'zh' : locale === 'en-US' ? 'en' : locale;
  const [withoutHash = '', hash = ''] = url.split('#');
  const sep = withoutHash.includes('?') ? '&' : '?';
  return `${withoutHash}${sep}lang=${encodeURIComponent(code)}${hash ? `#${hash}` : ''}`;
}

export function getMessagesForLocale(code: LocaleCode): Readonly<MessageDictionary> {
  return messageRegistry[code] ?? {};
}

export function useI18n() {
  return {
    locale: currentLocale,
    isZh,
    isEn,
    summaryLanguage,
    availableLocales,
    setLocale,
    toggleLocale,
    t,
    intlLocale,
    formatDateTime,
    formatDate,
    formatTime,
    formatNumber,
    compareLocaleText,
    listSeparator,
    landingUrl,
    docsUrl,
    blogUrl,
    templatesUrl,
    withLangQuery,
  };
}

initLocale();
