<script setup lang="ts">
import D2PageHeader from '../components/D2PageHeader.vue';
import { computed, ref } from 'vue';
import { NButton, NTab, NTabs } from 'naive-ui';
import PlatformTraceReplay from './PlatformTraceReplay.vue';
import PlatformTasksView from './PlatformTasksView.vue';
import PlatformHumanInbox from './PlatformHumanInbox.vue';
import { t } from '../i18n';
const props = defineProps<{
  workspace: string;
  canTrace?: boolean;
  traceTarget?: string | undefined;
  initialTab?: string | undefined;
  selectedTaskId?: string | undefined;
  selectedEmployeeId?: string | undefined;
  selectedApprovalId?: string | undefined;
}>();
const emit = defineEmits<{
  count: [number];
  navigate: [view: string, param?: string, id?: string, type?: string];
}>();
const page = ref<{ refresh: () => void } | null>(null);
const currentTab = computed(() => {
  if (props.selectedApprovalId) return 'approvals';
  if (props.selectedTaskId || props.selectedEmployeeId) return 'tasks';
  const tab = props.initialTab;
  if (tab === 'trace' && props.canTrace) return 'trace';
  if (tab === 'approvals-resolved' || tab === 'approvals-all') return 'approvals';
  return tab === 'approvals' ? tab : 'tasks';
});
function handleModuleTabChange(tab: string) {
  emit('navigate', 'tasks', tab);
}
</script>
<template>
  <div class="d2-tasks-collab">
    <div class="collab-header">
      <D2PageHeader :title="t('tasks.center.title')">
        <template #actions>
          <NButton size="small" secondary @click="page?.refresh()">{{ t('common.action.refresh') }}</NButton>
        </template>
      </D2PageHeader>

      <NTabs
        :value="currentTab"
        type="segment"
        size="small"
        class="module-tabs"
        @update:value="handleModuleTabChange"
      >
        <NTab name="tasks">{{ t('tasks.center.tab.tasks') }}</NTab>
        <NTab name="approvals">{{ t('tasks.center.tab.approvals') }}</NTab>
      </NTabs>
    </div>

    <PlatformTraceReplay v-if="currentTab === 'trace'" ref="page" :workspace="workspace" :target="traceTarget" />
    <PlatformTasksView
      v-else-if="currentTab === 'tasks'"
      ref="page"
      :selected-task-id="selectedTaskId"
      :can-trace="!!canTrace"
      :selected-employee-id="selectedEmployeeId"
      @navigate="(...args) => emit('navigate', ...args)"
    />
    <PlatformHumanInbox
      v-else-if="currentTab === 'approvals'"
      ref="page"
      embedded
      :workspace="workspace"
      :selected-id="selectedApprovalId"
      @count="(n) => emit('count', n)"
    />
  </div>
</template>
<style scoped>
.d2-tasks-collab {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.collab-header {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
/* Segmented Tabs (Neutral Zinc track + elevated surface active pill) */
:deep(.module-tabs.n-tabs) {
  width: fit-content;
  max-width: 100%;
}
:deep(.module-tabs.n-tabs--segment-type .n-tabs-rail) {
  background: var(--id-bg-muted) !important;
  border: 1px solid var(--id-border-subtle);
  padding: 3px;
  border-radius: var(--id-radius-md);
}
:deep(.module-tabs.n-tabs--segment-type .n-tabs-tab) {
  color: var(--id-text-secondary) !important;
  font-weight: 500 !important;
  font-size: 13px !important;
  padding: 5px 14px !important;
  white-space: nowrap;
}
:deep(.module-tabs.n-tabs--segment-type .n-tabs-tab .n-tabs-tab__label) {
  color: var(--id-text-secondary) !important;
  font-weight: 500 !important;
  font-variant-numeric: tabular-nums;
  display: inline-block !important;
  visibility: visible !important;
}
:deep(.module-tabs.n-tabs--segment-type .n-tabs-capsule) {
  background: var(--id-bg-surface) !important;
  border: 1px solid var(--id-border-subtle);
  box-shadow: none !important;
  border-radius: var(--id-radius-sm);
}
:deep(.module-tabs.n-tabs--segment-type .n-tabs-tab.n-tabs-tab--active),
:deep(
  .module-tabs.n-tabs--segment-type
    .n-tabs-tab.n-tabs-tab--active
    .n-tabs-tab__label
) {
  color: var(--id-text-primary) !important;
  font-weight: 600 !important;
}

@media (max-width: 760px) {
  .module-tabs {
    max-width: 100%;
    width: 100%;
  }
  :deep(.module-tabs .n-tabs-rail) {
    flex-wrap: wrap;
    height: auto;
    padding: 4px;
    gap: 4px;
  }
  :deep(.module-tabs .n-tabs-capsule) {
    display: none;
  }
  :deep(.module-tabs .n-tabs-tab-wrapper) {
    flex: 1 1 110px;
  }
  :deep(.module-tabs .n-tabs-tab) {
    padding: 6px 8px;
    border-radius: 6px;
  }
  :deep(.module-tabs .n-tabs-tab--active) {
    background: var(--id-bg-surface);
    box-shadow: var(--id-shadow-sm);
  }
}
</style>
