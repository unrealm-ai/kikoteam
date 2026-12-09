<script setup lang="ts">
import { computed } from 'vue';
import { NDrawer, NDrawerContent } from 'naive-ui';
import type { Item } from '../api/resource-catalog';
import { categories, pluginAuthLabel, resourceHighlights, resourceSummary, type SummaryLanguage } from '../api/resource-display';
import { t } from '../i18n';
const props = defineProps<{ item: Item; language: SummaryLanguage }>();
defineEmits<{ close: [] }>();
const highlights = computed(() => resourceHighlights(props.item, props.language));
</script>
<template>
  <NDrawer class="library-drawer" :show="true" width="min(560px,95vw)" @update:show="open => { if (!open) $emit('close') }">
    <NDrawerContent :title="item.name" closable>
      <div class="overview">
        <small>{{ item.scope === 'official' ? t('common.state.official') : t('resources.scope.workspace') }} · {{ categories[item.card?.category ?? ''] || ('auth_type' in item ? t('resources.kind.plugin') : t('resources.kind.skill')) }}</small>
        <p :lang="item.card ? language : undefined">{{ resourceSummary(item, language) || t('resources.card.noSummary') }}</p>
        <section v-if="highlights"><h3>{{ 'auth_type' in item ? t('resources.overview.pluginHighlights') : t('resources.overview.skillHighlights') }}</h3><p>{{ highlights }}</p></section>
        <slot name="connection" />
        <details><summary>{{ t('resources.overview.techInfo') }}</summary><dl v-if="'auth_type' in item"><dt>{{ t('resources.overview.latestVersion') }}</dt><dd>{{ item.definition_version }}</dd><dt>{{ t('resources.overview.transport') }}</dt><dd>MCP · Streamable HTTP</dd><dt>{{ t('resources.common.endpointAddress') }}</dt><dd>{{ item.endpoint }}</dd><dt>{{ t('resources.common.authMethod') }}</dt><dd>{{ pluginAuthLabel(item) }}</dd><template v-if="item.header_name"><dt>{{ t('resources.overview.authHeader') }}</dt><dd>{{ item.header_name }}</dd></template></dl>
          <dl v-else><dt>{{ t('resources.overview.technicalName') }}</dt><dd>{{ item.current_version.technical_name }}</dd><dt>{{ t('resources.overview.latestVersion') }}</dt><dd>{{ item.current_version.sequence }}</dd><dt>{{ t('resources.overview.directoryFiles') }}</dt><dd>{{ item.current_version.manifest.files.length }}</dd></dl>
        </details>
        <div class="overview-actions"><slot /></div>
      </div>
    </NDrawerContent>
  </NDrawer>
</template>
<style scoped>
.overview { display:grid; gap:16px; overflow-wrap:anywhere; color:var(--id-text-primary); }
.overview p { margin:0; line-height:1.7; }
.overview small,dt { color:var(--id-text-secondary); }
.overview h3 { margin:0 0 5px; font-size:14px; }
.overview-actions { display:flex; flex-wrap:wrap; gap:8px; padding-top:12px; border-top:1px solid var(--id-border-subtle); }
summary { cursor:pointer; } dl { display:grid; grid-template-columns:auto 1fr; gap:7px 12px; } dd { margin:0; }
</style>
