import zhMarket from '../i18n/locales/zh-CN/market';

export const MAX_TEMPLATE_TAGS = 5;
export const MIN_PUBLISH_TEMPLATE_TAGS = 2;
export const MIN_PUBLISH_TAG_DIMENSIONS = 2;

export type MarketTagDimensionKey = 'capability' | 'collaboration' | 'ecosystem';
export type MarketIndustryGroup = 'core' | 'extended';

export interface MarketSubcategoryDef {
  key: string;
  industryKey: string;
  labelKey: `market.${keyof typeof zhMarket}`;
}

export interface MarketIndustryDef {
  key: string;
  group: MarketIndustryGroup;
  labelKey: `market.${keyof typeof zhMarket}`;
  subcategories: readonly MarketSubcategoryDef[];
}

export interface MarketTagDef {
  value: string;
  dimension: MarketTagDimensionKey;
  labelKey: `market.${keyof typeof zhMarket}`;
}

export interface MarketTagDimensionDef {
  key: MarketTagDimensionKey;
  labelKey: `market.${keyof typeof zhMarket}`;
  tags: readonly MarketTagDef[];
}

function sub(industryKey: string, key: string, labelKey: keyof typeof zhMarket): MarketSubcategoryDef {
  return { key, industryKey, labelKey: `market.${labelKey}` };
}

function tag(dimension: MarketTagDimensionKey, key: keyof typeof zhMarket): MarketTagDef {
  return {
    value: zhMarket[key],
    dimension,
    labelKey: `market.${key}`,
  };
}

export const MARKET_INDUSTRIES: readonly MarketIndustryDef[] = [
  {
    key: 'ecommerce',
    group: 'core',
    labelKey: 'market.industry.ecommerce',
    subcategories: [
      sub('ecommerce', 'ecommerce_visual_design', 'subcategory.ecommerce_visual_design'),
      sub('ecommerce', 'ecommerce_operations', 'subcategory.ecommerce_operations'),
      sub('ecommerce', 'ecommerce_growth', 'subcategory.ecommerce_growth'),
      sub('ecommerce', 'ecommerce_support', 'subcategory.ecommerce_support'),
      sub('ecommerce', 'ecommerce_supply_chain', 'subcategory.ecommerce_supply_chain'),
    ],
  },
  {
    key: 'software',
    group: 'core',
    labelKey: 'market.industry.software',
    subcategories: [
      sub('software', 'software_fullstack', 'subcategory.software_fullstack'),
      sub('software', 'software_delivery', 'subcategory.software_delivery'),
      sub('software', 'software_product', 'subcategory.software_product'),
      sub('software', 'software_qa', 'subcategory.software_qa'),
      sub('software', 'software_devops', 'subcategory.software_devops'),
    ],
  },
  {
    key: 'content_marketing',
    group: 'core',
    labelKey: 'market.industry.contentMarketing',
    subcategories: [
      sub('content_marketing', 'marketing_content', 'subcategory.marketing_content'),
      sub('content_marketing', 'marketing_brand', 'subcategory.marketing_brand'),
      sub('content_marketing', 'marketing_video', 'subcategory.marketing_video'),
      sub('content_marketing', 'marketing_growth', 'subcategory.marketing_growth'),
    ],
  },
  {
    key: 'enterprise_service',
    group: 'core',
    labelKey: 'market.industry.enterpriseService',
    subcategories: [
      sub('enterprise_service', 'enterprise_sales', 'subcategory.enterprise_sales'),
      sub('enterprise_service', 'enterprise_cs', 'subcategory.enterprise_cs'),
      sub('enterprise_service', 'enterprise_presales', 'subcategory.enterprise_presales'),
      sub('enterprise_service', 'enterprise_delivery', 'subcategory.enterprise_delivery'),
    ],
  },
  {
    key: 'finance',
    group: 'core',
    labelKey: 'market.industry.finance',
    subcategories: [
      sub('finance', 'finance_market', 'subcategory.finance_market'),
      sub('finance', 'finance_research', 'subcategory.finance_research'),
      sub('finance', 'finance_reconciliation', 'subcategory.finance_reconciliation'),
      sub('finance', 'finance_compliance', 'subcategory.finance_compliance'),
    ],
  },
  {
    key: 'general',
    group: 'core',
    labelKey: 'market.industry.general',
    subcategories: [
      sub('general', 'general_meeting', 'subcategory.general_meeting'),
      sub('general', 'general_analytics', 'subcategory.general_analytics'),
      sub('general', 'general_hr_admin', 'subcategory.general_hr_admin'),
      sub('general', 'general_legal_doc', 'subcategory.general_legal_doc'),
    ],
  },
  {
    key: 'manufacturing',
    group: 'extended',
    labelKey: 'market.industry.manufacturing',
    subcategories: [
      sub('manufacturing', 'manufacturing_production', 'subcategory.manufacturing_production'),
      sub('manufacturing', 'manufacturing_quality', 'subcategory.manufacturing_quality'),
      sub('manufacturing', 'manufacturing_supply', 'subcategory.manufacturing_supply'),
    ],
  },
  {
    key: 'healthcare',
    group: 'extended',
    labelKey: 'market.industry.healthcare',
    subcategories: [
      sub('healthcare', 'healthcare_service', 'subcategory.healthcare_service'),
      sub('healthcare', 'healthcare_research', 'subcategory.healthcare_research'),
      sub('healthcare', 'healthcare_ops', 'subcategory.healthcare_ops'),
    ],
  },
  {
    key: 'education',
    group: 'extended',
    labelKey: 'market.industry.education',
    subcategories: [
      sub('education', 'education_teaching', 'subcategory.education_teaching'),
      sub('education', 'education_counseling', 'subcategory.education_counseling'),
      sub('education', 'education_enrollment', 'subcategory.education_enrollment'),
    ],
  },
];

export const CORE_MARKET_INDUSTRIES = MARKET_INDUSTRIES.filter((ind) => ind.group === 'core');
export const EXTENDED_MARKET_INDUSTRIES = MARKET_INDUSTRIES.filter((ind) => ind.group === 'extended');

export const MARKET_TAG_DIMENSIONS: readonly MarketTagDimensionDef[] = [
  {
    key: 'capability',
    labelKey: 'market.tagDim.capability',
    tags: [
      tag('capability', 'tag.dataAnalysis'),
      tag('capability', 'tag.copywriting'),
      tag('capability', 'tag.visualVideo'),
      tag('capability', 'tag.codingDev'),
      tag('capability', 'tag.researchIntel'),
      tag('capability', 'tag.workflowTracking'),
    ],
  },
  {
    key: 'collaboration',
    labelKey: 'market.tagDim.collaboration',
    tags: [
      tag('collaboration', 'tag.scheduledPatrol'),
      tag('collaboration', 'tag.humanApproval'),
      tag('collaboration', 'tag.multiChannel'),
      tag('collaboration', 'tag.parallelTasks'),
      tag('collaboration', 'tag.knowledgeBase'),
    ],
  },
  {
    key: 'ecosystem',
    labelKey: 'market.tagDim.ecosystem',
    tags: [
      tag('ecosystem', 'tag.readyToUse'),
      tag('ecosystem', 'tag.excelPpt'),
      tag('ecosystem', 'tag.imDocs'),
      tag('ecosystem', 'tag.gitCode'),
      tag('ecosystem', 'tag.crmMaps'),
      tag('ecosystem', 'tag.webMarketData'),
      tag('ecosystem', 'tag.multimodalAi'),
    ],
  },
];

const LEGACY_CATEGORY_LABEL_KEYS: Record<string, `market.${keyof typeof zhMarket}`> = {
  engineering: 'market.category.engineering',
  marketing: 'market.category.marketing',
  sales: 'market.category.sales',
  analytics: 'market.category.analytics',
  office: 'market.category.office',
};

const industryMap = new Map<string, MarketIndustryDef>();
const subcategoryMap = new Map<string, MarketSubcategoryDef>();
const tagByLower = new Map<string, MarketTagDef>();
const tagOrderByLower = new Map<string, number>();

for (const ind of MARKET_INDUSTRIES) {
  industryMap.set(ind.key, ind);
  for (const s of ind.subcategories) {
    subcategoryMap.set(s.key, s);
  }
}

let tagRank = 0;
for (const dim of MARKET_TAG_DIMENSIONS) {
  for (const item of dim.tags) {
    const lower = item.value.toLowerCase();
    tagByLower.set(lower, item);
    tagOrderByLower.set(lower, tagRank++);
  }
}

export function normalizeIndustryKey(industry?: string, category?: string): string {
  const ind = (industry || '').trim();
  const cat = (category || '').trim();
  if (ind === 'retail') return 'ecommerce';
  if (ind === 'internet') {
    if (cat === 'marketing' || cat.startsWith('marketing_')) return 'content_marketing';
    return 'software';
  }
  if (!ind && cat) {
    return subcategoryMap.get(cat)?.industryKey || '';
  }
  return ind;
}

export function getIndustryDef(industry?: string, category?: string): MarketIndustryDef | undefined {
  const key = normalizeIndustryKey(industry, category);
  return key ? industryMap.get(key) : undefined;
}

export function getSubcategoryDef(category?: string): MarketSubcategoryDef | undefined {
  const key = (category || '').trim();
  return key ? subcategoryMap.get(key) : undefined;
}

export function getCategoryLabelKey(category?: string): `market.${keyof typeof zhMarket}` | undefined {
  const key = (category || '').trim();
  if (!key) return undefined;
  return subcategoryMap.get(key)?.labelKey ?? LEGACY_CATEGORY_LABEL_KEYS[key];
}

export function getTagDef(rawTag: string): MarketTagDef | undefined {
  const key = rawTag.trim().toLowerCase();
  return key ? tagByLower.get(key) : undefined;
}

export function getTagDimension(rawTag: string): MarketTagDimensionKey | undefined {
  return getTagDef(rawTag)?.dimension;
}

export function countTagDimensions(tags: readonly string[]): number {
  const dims = new Set<MarketTagDimensionKey>();
  for (const raw of tags) {
    const dim = getTagDimension(raw);
    if (dim) dims.add(dim);
  }
  return dims.size;
}

export function sortCanonicalTags(tags: readonly string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of tags) {
    const def = getTagDef(raw);
    if (!def) continue;
    const key = def.value.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(def.value);
  }
  out.sort((a, b) => (tagOrderByLower.get(a.toLowerCase()) ?? 999) - (tagOrderByLower.get(b.toLowerCase()) ?? 999));
  return out;
}
