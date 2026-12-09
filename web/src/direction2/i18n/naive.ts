import { computed, type ComputedRef } from 'vue';
import { dateEnUS, dateZhCN, enUS, zhCN, type NDateLocale, type NLocale } from 'naive-ui';
import { currentLocale, type LocaleCode } from './index';

const naiveLocaleMap: Record<string, { locale: NLocale; dateLocale: NDateLocale }> = {
  'zh-CN': { locale: zhCN, dateLocale: dateZhCN },
  'en-US': { locale: enUS, dateLocale: dateEnUS },
};

export function registerNaiveLocale(
  code: LocaleCode,
  locale: NLocale,
  dateLocale: NDateLocale,
): void {
  naiveLocaleMap[code] = { locale, dateLocale };
}

export const naiveLocale: ComputedRef<NLocale> = computed(
  () => naiveLocaleMap[currentLocale.value]?.locale ?? enUS,
);

export const naiveDateLocale: ComputedRef<NDateLocale> = computed(
  () => naiveLocaleMap[currentLocale.value]?.dateLocale ?? dateEnUS,
);
