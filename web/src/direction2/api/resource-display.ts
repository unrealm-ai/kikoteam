import { t } from '../i18n';
import type { Plugin } from './capabilities';
import type { Item } from './resource-catalog';

export type SummaryLanguage = 'zh' | 'en';

export const categories: Record<string, string> = {
  get office() { return t('resources.category.office'); },
  get market() { return t('resources.category.market'); },
  get dev() { return t('resources.category.dev'); },
  get research() { return t('resources.category.research'); },
  get sales() { return t('resources.category.sales'); },
  get editor() { return t('resources.category.editor'); },
};

export function resourceSummary(item: Item, language: SummaryLanguage) {
  return (language === 'en' ? item.card?.summary_en : item.card?.summary_zh) || item.description;
}

export function resourceHighlights(item: Item, language: SummaryLanguage) {
  return (language === 'en' ? item.card?.highlights_en : item.card?.highlights) || item.card?.highlights || '';
}

export function pluginConnectionLabel(item: Plugin) {
  if (item.auth_type === 'none') return t('resources.connection.noAuth');
  switch (item.shared_connection_state) {
    case 'connected': return t('resources.connection.sharedConnected');
    case 'missing': return t('resources.connection.sharedMissing');
    case 'revoked': return t('resources.connection.sharedRevoked');
    case 'unvalidated': return t('resources.connection.sharedUnvalidated');
    default: return t('resources.connection.authRequired');
  }
}

export function pluginAuthLabel(item: Plugin) {
  const labels = {
    none: t('resources.connection.noAuth'),
    bearer: 'Bearer Token',
    api_key: 'API Key',
    oauth: 'OAuth 2.0',
  };
  const methods = item.supported_auth_methods ?? [item.auth_type];
  return methods.map(method => method === 'bearer' && methods.length > 1 ? t('resources.auth.pat') : labels[method]).join(' / ');
}
