<script setup lang="ts">
import { computed } from 'vue';
import D2EmployeeAvatar from './D2EmployeeAvatar.vue';
import type { AgentTemplate } from '../api/templates';
import { localizedTemplateContent } from '../api/template-display';
import { useI18n } from '../i18n';

const props = defineProps<{ template: AgentTemplate; category?: string | undefined; industry?: string | undefined }>();
const { locale, t } = useI18n();
const display = computed(() => localizedTemplateContent(props.template, locale.value));
</script>

<template>
  <div class="identity" :data-category="display.category">
    <D2EmployeeAvatar
      aria-hidden="true"
      :name="display.name"
      :preset="display.avatar"
      :identity-key="template.id"
      size="xl"
    />
    <div class="identity-text">
      <div v-if="category || industry" class="identity-meta">
        <span v-if="category" class="category">{{ category }}</span>
        <span v-if="industry" class="industry">{{ industry }}</span>
      </div>
      <h2>{{ display.name || t('market.identity.unnamed') }}</h2>
    </div>
  </div>
</template>

<style scoped>
.identity {
  --tint: #edf1f6;
  --ink: #425773;
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 20px;
  background: linear-gradient(115deg, var(--tint), #fff 120%);
}
.identity[data-category="analytics"] { --tint: #e3f3ef; --ink: #286454; }
.identity[data-category="office"] { --tint: #eaeefb; --ink: #455e99; }
.identity[data-category="sales"] { --tint: #faeee3; --ink: #82552b; }
.identity[data-category="marketing"] { --tint: #f7e9f1; --ink: #86446f; }
.identity[data-category="engineering"] { --tint: #eeebfa; --ink: #63518d; }
.identity :deep(.d2-emp-avatar) { border: 3px solid white; box-shadow: 0 2px 7px #20364014; }
.identity-text { min-width: 0; }
.identity-meta { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.category { color: var(--ink); font-size: 12px; font-weight: 600; }
.industry {
  font-size: 11px;
  font-weight: 500;
  line-height: 1.2;
  padding: 2px 7px;
  border-radius: 999px;
  color: var(--ink);
  background: rgba(255, 255, 255, 0.72);
  border: 1px solid rgba(15, 23, 42, 0.08);
}
h2 { color: #1d2939; font-size: 20px; line-height: 1.35; margin: 4px 0 0; overflow-wrap: anywhere; }
</style>
