<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { NButton, NEmpty, NInput, NSkeleton, useMessage } from 'naive-ui';
import D2EmployeeAvatar from '../components/D2EmployeeAvatar.vue';
import D2ChannelLogo from '../components/D2ChannelLogo.vue';
import EmployeeSingleChatBox from '../components/EmployeeSingleChatBox.vue';
import { chatApi } from '../api';
import { useI18n, type MessageKey } from '../i18n';
import type { DigitalEmployee, EmployeeConversationSession, ChatEmployeeSummaryItem } from '../types';

const { t } = useI18n();

const props = defineProps<{
  selectedEmployeeId?: string | undefined;
}>();

const emit = defineEmits<{
  navigate: [target: string, param?: string, targetId?: string];
}>();

const message = useMessage();
const searchQuery = ref('');
const chatEntries = ref<ChatEmployeeSummaryItem[]>([]);
const activeEmployeeId = ref<string>(props.selectedEmployeeId || '');
const mobileActivePane = ref<'list' | 'chat'>(props.selectedEmployeeId ? 'chat' : 'list');
const isLoading = ref(false);
const hasLoadedOnce = ref(false);
const loadErrorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const loadError = computed<string | null>(() => !loadErrorState.value ? null : 'key' in loadErrorState.value ? t(loadErrorState.value.key) : loadErrorState.value.raw);

async function loadChatDirectory() {
  isLoading.value = true;
  loadErrorState.value = null;
  try {
    const list = await chatApi.listChatEmployeesSummary();
    chatEntries.value = list;
    if (props.selectedEmployeeId && list.some(item => item.employee.id === props.selectedEmployeeId)) {
      activeEmployeeId.value = props.selectedEmployeeId;
      mobileActivePane.value = 'chat';
    } else if (!activeEmployeeId.value && list.length > 0) {
      activeEmployeeId.value = list[0]!.employee.id;
    }
    hasLoadedOnce.value = true;
  } catch (err) {
    loadErrorState.value = err instanceof Error ? { raw: err.message } : { key: 'chat.conversations.error.loadDirectoryFailed' };
    if (hasLoadedOnce.value && loadError.value) {
      message.error(loadError.value);
    }
  } finally {
    isLoading.value = false;
  }
}

onMounted(loadChatDirectory);

watch(
  () => props.selectedEmployeeId,
  id => {
    if (id) {
      activeEmployeeId.value = id;
      mobileActivePane.value = 'chat';
    }
  },
  { immediate: true }
);

const employees = computed(() => chatEntries.value.map(item => item.employee));

const filteredEmployees = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return employees.value;
  return employees.value.filter(
    e => e.name.toLowerCase().includes(q) || e.role.toLowerCase().includes(q)
  );
});

const selectedEmployee = computed<DigitalEmployee | undefined>(() => {
  return (
    employees.value.find(e => e.id === activeEmployeeId.value) ||
    employees.value[0]
  );
});

function selectEmployee(emp: DigitalEmployee) {
  activeEmployeeId.value = emp.id;
  mobileActivePane.value = 'chat';
}

function getLastMessage(empId: string): string {
  const summary = chatEntries.value.find(item => item.employee.id === empId)?.sessionSummary;
  return summary?.lastMessagePreview || t('chat.conversations.lastMessageFallback');
}

function getLastTime(empId: string): string {
  const summary = chatEntries.value.find(item => item.employee.id === empId)?.sessionSummary;
  return summary?.lastMessageTime || summary?.updatedAt || '';
}

function onTurnCompleted(updatedSession: EmployeeConversationSession) {
  const idx = chatEntries.value.findIndex(item => item.employee.id === updatedSession.employeeId);
  if (idx >= 0) {
    const last = updatedSession.messages[updatedSession.messages.length - 1];
    chatEntries.value[idx]!.sessionSummary = {
      id: updatedSession.id,
      employeeId: updatedSession.employeeId,
      title: updatedSession.title,
      updatedAt: updatedSession.updatedAt,
      lastMessagePreview: last?.content || '',
      lastMessageTime: last?.time || updatedSession.updatedAt,
      totalMessages: updatedSession.totalMessages ?? updatedSession.messages.length,
      sessionTasksCount: updatedSession.sessionTasks.length,
      activeExecutionId: updatedSession.activeExecutionId
    };
  }
}
</script>

<template>
  <div class="d2-conversations-page">
    <div v-if="isLoading && !hasLoadedOnce" class="conversations-layout skeleton-conv-layout">
      <div class="chat-employee-sidebar skeleton-sidebar">
        <div class="sidebar-header">
          <NSkeleton text style="width: 60%; height: 18px;" />
          <NSkeleton text style="width: 100%; height: 30px; border-radius: 999px; margin-top: 8px;" />
        </div>
        <div class="sidebar-emp-list">
          <div v-for="i in 3" :key="i" class="skeleton-emp-item">
            <NSkeleton circle style="width: 36px; height: 36px; flex-shrink: 0;" />
            <div style="flex: 1; display: flex; flex-direction: column; gap: 6px;">
              <NSkeleton text style="width: 65%; height: 14px;" />
              <NSkeleton text style="width: 90%; height: 12px;" />
            </div>
          </div>
        </div>
      </div>
      <div class="conv-main-slot skeleton-chat-slot">
        <div class="skeleton-chat-head">
          <NSkeleton text style="width: 220px; height: 36px; border-radius: 999px; margin: 0 auto;" />
        </div>
        <div class="skeleton-chat-body">
          <NSkeleton text style="width: 56%; height: 54px; border-radius: 18px;" />
          <NSkeleton text style="width: 42%; height: 42px; border-radius: 18px; align-self: flex-end;" />
          <NSkeleton text style="width: 64%; height: 64px; border-radius: 18px;" />
        </div>
      </div>
    </div>

    <div v-else-if="loadError && !hasLoadedOnce" class="error-state-card">
      <div class="error-state-title">{{ t('chat.conversations.error.title') }}</div>
      <div class="error-state-desc">{{ loadError }}</div>
      <NButton type="primary" round size="small" :loading="isLoading" @click="loadChatDirectory()">
        {{ t('chat.conversations.error.retry') }}
      </NButton>
    </div>

    <div v-else class="conversations-layout" :class="`mobile-pane-${mobileActivePane}`">
      <aside class="chat-employee-sidebar">
        <div class="sidebar-header">
          <div class="sh-top">
            <div class="sh-title-group">
              <strong class="sh-title">{{ t('chat.platform.sidebar.title') }}</strong>
              <span class="sidebar-count-pill">{{ filteredEmployees.length }}</span>
            </div>
            <NButton
              v-if="selectedEmployee"
              size="tiny"
              round
              secondary
              class="gb-manage-btn"
              :title="t('chat.conversations.manageCurrentEmployee')"
              @click="emit('navigate', 'employees', 'overview', selectedEmployee?.id)"
            >
              {{ t('chat.conversations.manageShort') }}
            </NButton>
          </div>
          <NInput
            v-model:value="searchQuery"
            size="small"
            round
            class="gb-sidebar-search"
            :placeholder="t('chat.conversations.sidebar.searchPlaceholder')"
            clearable
          />
        </div>

        <div class="sidebar-emp-list">
          <div v-if="filteredEmployees.length === 0" class="sidebar-empty">
            <NEmpty :description="t('chat.conversations.sidebar.empty')" size="small" />
          </div>
          <button
            v-for="emp in filteredEmployees"
            :key="emp.id"
            type="button"
            class="sidebar-emp-item"
            :class="{ active: emp.id === selectedEmployee?.id }"
            @click="selectEmployee(emp)"
          >
            <D2EmployeeAvatar :name="emp.name" :preset="emp.avatar" :identity-key="emp.id" size="sm" />
            <div class="emp-item-main">
              <div class="emp-item-top">
                <span class="emp-item-name">
                  <span class="emp-item-name-text" :title="emp.name">{{ emp.name }}</span>
                  <span class="mini-ai">AI</span>
                </span>
                <span class="emp-item-time">{{ getLastTime(emp.id) }}</span>
              </div>
              <div class="emp-item-channels">
                <D2ChannelLogo
                  v-for="ch in emp.channels"
                  :key="ch.platform"
                  :platform="ch.platform"
                  :size="12"
                  :title="ch.platformName"
                />
                <span class="emp-item-role" :title="emp.role">{{ emp.role }}</span>
              </div>
              <div class="emp-item-msg" :title="getLastMessage(emp.id)">{{ getLastMessage(emp.id) }}</div>
            </div>
          </button>
        </div>
      </aside>

      <div class="conv-main-slot">
        <EmployeeSingleChatBox
          v-if="selectedEmployee"
          :employee="selectedEmployee"
          @turn-completed="onTurnCompleted"
          @back-to-list="mobileActivePane = 'list'"
        />
        <div v-else class="conv-empty-slot">
          <NEmpty :description="t('chat.conversations.emptySlot')">
            <template #extra>
              <NButton type="primary" round size="small" @click="emit('navigate', 'employees', 'create')">
                {{ t('chat.conversations.createEmployee') }}
              </NButton>
            </template>
          </NEmpty>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.d2-conversations-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--gb-bg-pane);
  color: var(--gb-text-primary);
}
.conversations-layout {
  display: flex;
  gap: 0;
  align-items: stretch;
  height: 100%;
  min-height: min(520px, calc(100vh - 156px));
  flex: 1;
  overflow: hidden;
}
.chat-employee-sidebar {
  width: 256px;
  flex-shrink: 0;
  border: 0;
  border-right: 1px solid var(--gb-border-tertiary);
  border-radius: 0;
  display: flex;
  flex-direction: column;
  background: var(--gb-bg-sidebar);
  overflow: hidden;
  height: 100%;
}
@media (max-width: 1180px) {
  .chat-employee-sidebar {
    width: 224px;
  }
}
.sidebar-header {
  padding: 14px 12px 10px;
  background: var(--gb-bg-sidebar);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.sh-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  padding-inline: 2px;
}
.sh-title-group {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.sh-title {
  font-size: 14.5px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--gb-text-primary);
}
.sidebar-count-pill {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  color: var(--gb-text-tertiary);
  background: var(--gb-bg-secondary);
  padding: 1px 7px;
  border-radius: 9999px;
}
.gb-manage-btn {
  --n-color: var(--gb-bg-secondary) !important;
  --n-color-hover: var(--gb-bg-secondary-hover) !important;
  --n-text-color: var(--gb-text-secondary) !important;
  --n-text-color-hover: var(--gb-text-primary) !important;
  --n-border: none !important;
  font-weight: 500 !important;
}
.gb-sidebar-search :deep(.n-input) {
  --n-color: rgba(28, 28, 28, 0.055) !important;
  --n-color-focus: #FFFFFF !important;
  --n-border: 1px solid transparent !important;
  --n-border-hover: 1px solid rgba(28, 28, 28, 0.10) !important;
  --n-border-focus: 1px solid rgba(28, 28, 28, 0.18) !important;
  --n-box-shadow-focus: 0 1px 4px rgba(28, 28, 28, 0.06) !important;
  --n-text-color: var(--gb-text-primary) !important;
  --n-placeholder-color: var(--gb-text-quaternary) !important;
}
.sidebar-emp-list {
  flex: 1;
  overflow-y: auto;
  padding: 4px 10px 20px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.sidebar-empty {
  padding: 36px 12px;
}
.sidebar-emp-item {
  width: 100%;
  text-align: left;
  background: transparent;
  border: 0;
  font: inherit;
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 58px;
  padding: 9px;
  border-radius: 12px;
  cursor: pointer;
  transition: background-color 140ms ease, box-shadow 140ms ease;
}
.sidebar-emp-item:hover {
  background: var(--gb-bg-hover);
}
.sidebar-emp-item:focus-visible {
  outline: 2px solid var(--gb-focus-ring);
  outline-offset: -2px;
}
.sidebar-emp-item.active {
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-active-item);
}
.emp-item-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.emp-item-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}
.emp-item-name {
  font-size: 13.5px;
  font-weight: 500;
  color: var(--gb-text-primary);
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.sidebar-emp-item.active .emp-item-name {
  font-weight: 600;
}
.emp-item-name-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mini-ai {
  font-size: 10px;
  font-family: var(--gb-font-mono);
  font-weight: 600;
  color: var(--gb-text-tertiary);
  background: var(--gb-bg-secondary);
  padding: 0 5px;
  border-radius: 9999px;
  line-height: 16px;
  flex-shrink: 0;
}
.emp-item-time {
  font-variant-numeric: tabular-nums;
  font-size: 11px;
  color: var(--gb-text-quaternary);
  flex-shrink: 0;
}
.emp-item-channels {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.emp-item-role {
  font-size: 11.5px;
  color: var(--gb-text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.emp-item-msg {
  font-size: 12px;
  color: var(--gb-text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.conv-main-slot {
  flex: 1;
  min-width: 0;
  height: 100%;
  background: var(--gb-bg-pane);
}
.conv-empty-slot {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--gb-bg-pane);
}

/* Skeleton & Error States */
.skeleton-emp-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px;
}
.skeleton-chat-slot {
  background: var(--gb-bg-pane);
  display: flex;
  flex-direction: column;
}
.skeleton-chat-head {
  padding: 12px 16px;
  display: flex;
  justify-content: center;
  align-items: center;
}
.skeleton-chat-body {
  flex: 1;
  max-width: 720px;
  width: 100%;
  margin: 0 auto;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.error-state-card {
  max-width: 440px;
  margin: auto;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-island);
  border-radius: 20px;
  padding: 36px 24px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}
.error-state-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--gb-text-primary);
}
.error-state-desc {
  font-size: 13px;
  color: var(--gb-text-secondary);
}

@media (max-width: 960px) {
  .conversations-layout {
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .conversations-layout.mobile-pane-chat .chat-employee-sidebar {
    display: none;
  }
  .conversations-layout.mobile-pane-list .conv-main-slot {
    display: none;
  }
  .chat-employee-sidebar {
    width: 100%;
    height: 100%;
    border-right: 0;
  }
  .conv-main-slot {
    height: 100%;
    min-height: 0;
  }
}
</style>
