<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { NSelect } from 'naive-ui';
import { agentsApi } from '../api/agents';
import { allPages } from '../api/capabilities';
import type { WorkScope } from '../api/work-items';
import { t } from '../i18n';
const props = defineProps<{
  workspace: string;
  employee: string;
  scope?: WorkScope | undefined;
  receiver?: boolean;
  disabled?: boolean;
}>();
const emit = defineEmits<{ update: [scope: WorkScope] }>();
const agents = ref<{ label: string; value: string }[]>([]),
  error = ref('');
const modes = computed(() => [
  ...(props.receiver
    ? [{ label: t('tasks.scopeFields.mode.all'), value: 'all' }]
    : [{ label: t('tasks.scopeFields.mode.inherit'), value: 'inherit' }]),
  { label: t('tasks.scopeFields.mode.allowlist'), value: 'allowlist' },
  { label: t('tasks.scopeFields.mode.denylist'), value: 'denylist' },
]);
watch(
  () => [props.workspace, props.employee],
  async (_, __, cleanup) => {
    const controller = new AbortController();
    cleanup(() => controller.abort());
    agents.value = [];
    error.value = '';
    try {
      const list = await allPages((n) => agentsApi.list(props.workspace, n, controller.signal));
      if (!controller.signal.aborted)
        agents.value = list
          .filter((a) => a.id !== props.employee)
          .map((a) => ({ label: a.name, value: a.id }));
    } catch (e) {
      if (!controller.signal.aborted) error.value = e instanceof Error ? e.message : t('tasks.scopeFields.error.loadAgents');
    }
  },
  { immediate: true },
);
</script>
<template>
  <fieldset>
    <legend>{{ receiver ? t('tasks.scopeFields.legend.receiver') : t('tasks.scopeFields.legend.capability') }}</legend>
    <NSelect
      :value="scope?.mode || (receiver ? 'all' : 'inherit')"
      :disabled="disabled"
      :options="modes"
      :aria-label="t('tasks.scopeFields.aria.mode')"
      @update:value="(mode) => emit('update', { mode, employee_ids: [] })"
    />
    <NSelect
      v-if="scope?.mode === 'allowlist' || scope?.mode === 'denylist'"
      multiple
      filterable
      :value="scope.employee_ids || []"
      :disabled="disabled"
      :options="agents"
      :placeholder="t('tasks.scopeFields.placeholder.selectAgents')"
      @update:value="(ids) => scope && emit('update', { ...scope, employee_ids: ids })"
    />
    <p v-if="error" role="alert">{{ error }}</p>
  </fieldset>
</template>
<style scoped>
fieldset {
  display: grid;
  gap: 10px;
  margin: 0;
  padding: 12px;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  min-width: 0;
}
legend {
  padding: 0 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
}
</style>
