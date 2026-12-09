<script setup lang="ts">
import { computed } from 'vue';
import { NInput } from 'naive-ui';
import type { SummaryLanguage } from '../api/resource-display';
import { t } from '../i18n';
defineProps<{ kind: 'skill' | 'plugin'; platformAdmin: boolean; total: number; loading: boolean }>();
const scope = defineModel<string>('scope', { required: true });
const query = defineModel<string>('query', { required: true });
const language = defineModel<SummaryLanguage>('language', { required: true });
const sources = computed(() => [
  { key: 'all', label: t('common.state.all') },
  { key: 'official', label: t('common.state.official') },
  { key: 'workspace', label: t('resources.scope.workspace') },
]);
</script>
<template>
  <div class="catalog-toolbar">
    <div class="source-switch" role="group" :aria-label="t('resources.toolbar.sourceAria')">
      <button v-for="source in sources" :key="source.key" type="button" :aria-pressed="scope === source.key" @click="scope = source.key">{{ source.label }}</button>
      <button v-if="platformAdmin" type="button" :aria-pressed="scope === 'manage'" @click="scope = 'manage'">{{ t('resources.toolbar.manageOfficial') }}</button>
    </div>
    <div class="catalog-actions"><label>{{ t('resources.toolbar.summaryLabel') }} <select v-model="language" :aria-label="t('resources.toolbar.summaryLangAria')"><option value="zh">{{ t('resources.toolbar.langZh') }}</option><option value="en">{{ t('resources.toolbar.langEn') }}</option></select></label><slot /></div>
  </div>
  <div class="catalog-toolbar"><small aria-live="polite">{{ loading ? t('resources.toolbar.loading') : kind === 'plugin' ? t('resources.toolbar.countPlugins', { count: total }) : t('resources.toolbar.countSkills', { count: total }) }}</small>
    <NInput v-model:value="query" clearable size="small" :maxlength="200" :placeholder="kind === 'plugin' ? t('resources.toolbar.searchPluginPlaceholder') : t('resources.toolbar.searchSkillPlaceholder')" :input-props="{ 'aria-label': kind === 'plugin' ? t('resources.toolbar.searchPluginAria') : t('resources.toolbar.searchSkillAria') }" />
  </div>
</template>
<style scoped>
.catalog-toolbar,.catalog-actions,.source-switch { display:flex; flex-wrap:wrap; align-items:center; gap:8px; }
.catalog-toolbar { justify-content:space-between; gap:12px; }
.source-switch { padding:3px; gap:2px; border:1px solid var(--id-border-subtle); border-radius:8px; background:var(--id-bg-muted); }
.source-switch button,.catalog-actions select { font:inherit; cursor:pointer; background:transparent; color:var(--id-text-secondary); border:0; padding:4px 9px; border-radius:5px; }
.source-switch button[aria-pressed="true"] { background:var(--id-bg-surface); color:var(--id-text-primary); box-shadow:0 1px 3px #18263820; font-weight:600; }
.catalog-actions label,small { font-size:12px; color:var(--id-text-secondary); }
.catalog-actions select { background:var(--id-bg-surface); border:1px solid var(--id-border-subtle); }
.n-input { width:min(100%,240px); }
</style>
