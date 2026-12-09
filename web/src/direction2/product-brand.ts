import { computed } from 'vue';
import { t } from './i18n';

export const productDescriptor = '企业级AI员工云平台';
export const productName = `KIKO ${productDescriptor}`;

export const localizedProductDescriptor = computed(() => t('common.brand.descriptor'));
export const localizedProductName = computed(() => t('common.brand.name'));

export function getProductDescriptor(): string {
  return t('common.brand.descriptor');
}

export function getProductName(): string {
  return t('common.brand.name');
}
