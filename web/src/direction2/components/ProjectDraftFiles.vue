<script setup lang="ts">
import { ref } from 'vue';
import type { useProjectDraft } from '../composables/useProjectDraft';
import { useI18n } from '../i18n';
const { t } = useI18n();
defineProps<{ draft: ReturnType<typeof useProjectDraft>; disabled: boolean; directory?: string }>();
const picker = ref<HTMLInputElement>();
</script>
<template>
  <div class="attachment-bar">
    <button
      type="button"
      class="pick"
      :aria-label="directory === undefined ? t('chat.draft.addAttachmentAria') : t('chat.draft.uploadFileAria')"
      :title="directory === undefined ? t('chat.draft.addAttachmentAria') : t('chat.draft.uploadToDirTitle', { dir: directory })"
      :disabled="disabled || (directory !== undefined && draft.pending.value)"
      @click="picker?.click()"
    >
      {{ directory === undefined ? t('chat.draft.addAttachmentButton') : t('chat.draft.uploadFileButton') }}
    </button>
    <input
      ref="picker"
      type="file"
      multiple
      hidden
      @change="
        draft.enqueue(Array.from(picker?.files || []), directory);
        if (picker) picker.value = '';
      "
    />
    <div v-for="f in [...draft.items.value, ...draft.uploads.value]" :key="f.key" class="chip" :title="f.path || f.name">
      <span>{{ f.name }}</span>
      <span v-if="f.status === 'reserving'" role="status">{{ t('chat.draft.preparing') }}</span>
      <span v-if="f.status === 'uploading'" role="status">{{ f.percent }}%</span>
      <template v-if="f.status === 'failed'">
        <span role="alert">{{ f.errorKey ? t(f.errorKey) : f.error }}</span>
        <button v-if="!f.terminal" type="button" :disabled="disabled" @click="draft.retry(f)">{{ t('common.action.retry') }}</button>
      </template>
      <button
        v-if="draft.items.value.some((item) => item.key === f.key)"
        type="button"
        :disabled="disabled"
        :aria-label="t('chat.draft.removeAria', { name: f.name })"
        @click="draft.remove(f.key)"
      >
        ×
      </button>
    </div>
  </div>
</template>
<style scoped>
.attachment-bar,
.chip {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.attachment-bar {
  margin: 0;
}
.pick {
  border: 0;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-secondary, var(--id-text-secondary));
  border-radius: 9999px;
  height: 30px;
  padding: 0 11px;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  transition: background-color 140ms ease, color 140ms ease;
}
.pick:hover:not(:disabled) {
  background: var(--gb-bg-secondary-hover, rgba(28, 28, 28, 0.10));
  color: var(--gb-text-primary, #1C1C1C);
}
.pick:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.chip {
  border: 0;
  background: var(--gb-bg-elevated, #FFFFFF);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-secondary, rgba(28, 28, 28, 0.12)), 0 1px 2px rgba(28, 28, 28, 0.04);
  color: var(--gb-text-primary, #1C1C1C);
  border-radius: 10px;
  padding: 4px 9px;
  font-size: 12px;
  font-weight: 500;
  overflow-wrap: anywhere;
}
.chip [role='alert'] {
  color: var(--gb-danger-text, var(--id-status-danger));
}
.chip [role='status'] {
  color: var(--gb-accent-text, var(--id-accent-primary));
  font-family: var(--gb-font-mono, var(--id-font-mono));
  font-variant-numeric: tabular-nums;
}
.chip button {
  background: transparent;
  border: 0;
  color: var(--gb-text-tertiary, var(--id-text-muted));
  cursor: pointer;
  padding: 0 3px;
  border-radius: 9999px;
  transition: background-color 120ms ease, color 120ms ease;
}
.chip button:hover:not(:disabled) {
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-primary, #1C1C1C);
}
</style>
