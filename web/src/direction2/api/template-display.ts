import { currentLocale, getMessagesForLocale, normalizeLocale, type LocaleCode } from '../i18n';
import { getTagDef } from '../constants/market-taxonomy';
import type {
  AgentTemplate,
  Content,
  Example,
  Parameter,
  PresetPackage,
  TemplateLocaleCopy,
} from './templates';

export function resolveTemplateLocaleCopy(
  template: AgentTemplate,
  locale: LocaleCode = currentLocale.value,
): TemplateLocaleCopy | null {
  const normalized = locale.trim();
  if (!normalized) return null;
  const lower = normalized.toLowerCase();
  if (lower === 'zh-cn' || lower === 'zh') return null;

  const locales = template.card?.locales;
  if (!locales) return null;

  const exact = locales[normalized] ?? locales[lower];
  if (exact) return exact;

  const short = lower.split('-')[0];
  if (short && short !== 'zh') {
    const byShort = locales[short];
    if (byShort) return byShort;
  }
  return null;
}

export function localizedTemplateContent(
  template: AgentTemplate,
  locale: LocaleCode = currentLocale.value,
): Content {
  const copy = resolveTemplateLocaleCopy(template, locale);
  if (!copy) return template.content;

  const base = template.content;
  const parameters: Parameter[] = copy.parameters
    ? base.parameters.map((param) => {
        const paramCopy = copy.parameters?.[param.key];
        if (!paramCopy) return param;
        return {
          ...param,
          label: paramCopy.label || param.label,
          description: paramCopy.description || param.description,
          ...(paramCopy.default !== undefined ? { default: paramCopy.default } : {}),
          ...(paramCopy.options !== undefined ? { options: [...paramCopy.options] } : {}),
        };
      })
    : base.parameters;

  const packages: PresetPackage[] = copy.packages
    ? base.packages.map((pkg) => {
        const pkgCopy = copy.packages?.[pkg.package_key];
        if (!pkgCopy) return pkg;
        return {
          ...pkg,
          name: pkgCopy.name || pkg.name,
          description: pkgCopy.description || pkg.description,
        };
      })
    : base.packages;

  const examples: Example[] = copy.examples
    ? base.examples.map((ex) => {
        const exCopy = copy.examples?.[ex.key];
        if (!exCopy) return ex;
        return {
          ...ex,
          title: exCopy.title || ex.title,
          text: exCopy.text || ex.text,
          output: exCopy.output || ex.output,
        };
      })
    : base.examples;

  return {
    ...base,
    name: copy.name || base.name,
    role: copy.role || base.role,
    ...(copy.tags !== undefined ? { tags: [...copy.tags] } : {}),
    audience: copy.audience || base.audience,
    deliverables: copy.deliverables || base.deliverables,
    model_requirements: copy.model_requirements || base.model_requirements,
    instruction_template: copy.instruction_template || base.instruction_template,
    parameters,
    packages,
    examples,
  };
}

function matchTagInTemplate(
  tag: string,
  targetLower: string,
  template: AgentTemplate,
  locale: LocaleCode,
): string | null {
  const copy = resolveTemplateLocaleCopy(template, locale);
  const rawTags = template.content.tags;
  if (!copy?.tags?.length || !rawTags?.length) return null;
  const idx = rawTags.findIndex((item) => item === tag || item.toLowerCase() === targetLower);
  if (idx < 0) return null;
  const translated = copy.tags[idx];
  return translated || null;
}

export function localizedTemplateTag(
  tag: string,
  templates: readonly AgentTemplate[],
  locale: LocaleCode = currentLocale.value,
): string {
  const lower = locale.trim().toLowerCase();
  const canonical = getTagDef(tag);
  if (!lower || lower === 'zh-cn' || lower === 'zh') {
    return canonical ? canonical.value : tag;
  }
  if (canonical) {
    const resolvedLocale = normalizeLocale(locale) ?? 'en-US';
    const localized = getMessagesForLocale(resolvedLocale)[canonical.labelKey];
    if (localized) return localized;
  }

  const targetLower = tag.toLowerCase();
  for (const tpl of templates) {
    if (tpl.scope !== 'official') continue;
    const hit = matchTagInTemplate(tag, targetLower, tpl, locale);
    if (hit) return hit;
  }
  for (const tpl of templates) {
    if (tpl.scope === 'official') continue;
    const hit = matchTagInTemplate(tag, targetLower, tpl, locale);
    if (hit) return hit;
  }
  return tag;
}
