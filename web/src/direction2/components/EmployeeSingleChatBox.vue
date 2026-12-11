<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { NButton, NInput, NSkeleton, useMessage, type InputInst } from 'naive-ui';
import D2EmployeeAvatar from './D2EmployeeAvatar.vue';
import D2ChannelLogo from './D2ChannelLogo.vue';
import ConversationControlIcon from './ConversationControlIcon.vue';
import { chatApi, getOrCreateActionIdempotencyKey, clearActionIdempotencyKey } from '../api';
import { useI18n, type MessageKey } from '../i18n';
import { getEmployeeStatusMeta, getExecutionEngineMeta, getTaskStatusMeta } from '../utils/presentation';
import type { DigitalEmployee, EmployeeConversationSession } from '../types';

const { t } = useI18n();

const props = defineProps<{
  employee: DigitalEmployee;
}>();

const emit = defineEmits<{
  turnCompleted: [session: EmployeeConversationSession];
  backToList: [];
}>();

const message = useMessage();
const messagesScrollRef = ref<HTMLElement | null>(null);
const chatInputRef = ref<InputInst | null>(null);
const isScrolled = ref(false);
const atBottom = ref(true);

function scrollToBottom(smooth = false) {
  void nextTick(() => {
    const el = messagesScrollRef.value;
    if (el) {
      if (smooth && typeof el.scrollTo === 'function') {
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
      } else {
        el.scrollTop = el.scrollHeight;
      }
      isScrolled.value = el.scrollTop > 12;
      atBottom.value = true;
    }
  });
}

function handleMessagesScroll() {
  const el = messagesScrollRef.value;
  if (!el) return;
  isScrolled.value = el.scrollTop > 12;
  atBottom.value = el.scrollHeight - el.scrollTop - el.clientHeight <= 80;
}

// 严格一对一唯一持久会话：一个用户 <-> 一个 AI 员工仅存在唯一的持久对话窗口
const session = ref<EmployeeConversationSession>({
  id: `sess-${props.employee.id}`,
  employeeId: props.employee.id,
  title: t('chat.single.defaultTitle', { name: props.employee.name }),
  createdAt: t('chat.single.today'),
  updatedAt: t('chat.single.loadingShort'),
  messages: [],
  sessionTasks: []
});

const chatInputText = ref('');
const isGenerating = ref(false);
const activeExecutionId = ref<string | null>(null);
const activeExecutionStatus = ref<'accepted' | 'running' | 'completed' | 'interrupted' | 'failed' | null>(null);
const activeThinkingKey = ref<MessageKey | ''>('');
const activeThinkingRaw = ref('');
const activeThinkingText = computed(() => activeThinkingRaw.value || (activeThinkingKey.value ? t(activeThinkingKey.value) : ''));
function clearActiveThinking() {
  activeThinkingKey.value = '';
  activeThinkingRaw.value = '';
}
const showInSessionTasks = ref(false);
const simulateSendError = ref(false);
const lastFailedUserMessage = ref<string | null>(null);
const loadingOlder = ref(false);
const isInterrupting = ref(false);
const isLoadingSession = ref(false);
const hasLoadedSession = ref(false);
const sessionLoadErrorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const sessionLoadError = computed<string | null>(() =>
  !sessionLoadErrorState.value ? null : 'key' in sessionLoadErrorState.value ? t(sessionLoadErrorState.value.key) : sessionLoadErrorState.value.raw
);
const expandedThinkingIds = ref<Record<string, boolean>>({});
let execPollTimer: ReturnType<typeof setInterval> | null = null;
let chatRequestSeq = 0;
let pollSeq = 0;

function tagToneClass(type: 'info' | 'warning' | 'success' | 'error' | 'default'): 'info' | 'warning' | 'success' | 'danger' | 'neutral' {
  if (type === 'error') return 'danger';
  if (type === 'default') return 'neutral';
  return type;
}

function toggleThinking(msgId: string) {
  expandedThinkingIds.value[msgId] = !expandedThinkingIds.value[msgId];
}

function stopExecutionPoll() {
  pollSeq += 1;
  if (execPollTimer) {
    clearInterval(execPollTimer);
    execPollTimer = null;
  }
}

function startExecutionPoll(empId: string, executionId: string, expectedSeq = chatRequestSeq) {
  stopExecutionPoll();
  const token = pollSeq;
  activeExecutionId.value = executionId;
  execPollTimer = setInterval(async () => {
    if (
      token !== pollSeq ||
      expectedSeq !== chatRequestSeq ||
      props.employee.id !== empId ||
      activeExecutionId.value !== executionId
    ) {
      stopExecutionPoll();
      return;
    }
    try {
      const exec = await chatApi.getExecutionStatus(empId, executionId);
      if (
        token !== pollSeq ||
        expectedSeq !== chatRequestSeq ||
        props.employee.id !== empId ||
        activeExecutionId.value !== executionId
      ) {
        stopExecutionPoll();
        return;
      }
      activeExecutionStatus.value = exec.status;
      if (exec.thinking) {
        activeThinkingRaw.value = exec.thinking;
        activeThinkingKey.value = '';
      }
      if (exec.status === 'completed' || exec.status === 'interrupted' || exec.status === 'failed') {
        stopExecutionPoll();
        const fresh = await chatApi.getEmployeeConversation(empId, { limit: 30 });
        if (expectedSeq !== chatRequestSeq || props.employee.id !== empId) return;
        isGenerating.value = false;
        activeExecutionId.value = null;
        clearActiveThinking();
        session.value = fresh;
        emit('turnCompleted', fresh);
        if (exec.status === 'failed') {
          message.error(exec.errorMessage || t('chat.single.error.executionFailed'));
        }
      }
    } catch {
      // ignore transient poll hiccup
    }
  }, 350);
}

async function loadConversation(empId: string) {
  const seq = ++chatRequestSeq;
  stopExecutionPoll();
  isLoadingSession.value = true;
  sessionLoadErrorState.value = null;
  try {
    const loaded = await chatApi.getEmployeeConversation(empId, { limit: 30 });
    if (seq !== chatRequestSeq || props.employee.id !== empId) return;
    session.value = loaded;
    hasLoadedSession.value = true;
    if (loaded.activeExecutionId) {
      isGenerating.value = true;
      activeExecutionStatus.value = 'running';
      activeThinkingKey.value = 'chat.single.thinking.resuming';
      activeThinkingRaw.value = '';
      startExecutionPoll(empId, loaded.activeExecutionId, seq);
    } else {
      isGenerating.value = false;
      activeExecutionId.value = null;
      activeExecutionStatus.value = null;
      clearActiveThinking();
    }
  } catch (err) {
    if (seq !== chatRequestSeq || props.employee.id !== empId) return;
    sessionLoadErrorState.value = err instanceof Error ? { raw: err.message } : { key: 'chat.single.error.loadContextFailed' };
    if (hasLoadedSession.value && sessionLoadError.value) {
      message.error(sessionLoadError.value);
    }
  } finally {
    if (seq === chatRequestSeq && props.employee.id === empId) {
      isLoadingSession.value = false;
    }
  }
}

async function loadOlderMessages() {
  if (!session.value.hasMoreMessages || !session.value.nextBeforeCursor || loadingOlder.value) return;
  loadingOlder.value = true;
  const empId = props.employee.id;
  const seq = chatRequestSeq;
  try {
    const older = await chatApi.getEmployeeConversation(empId, {
      limit: 20,
      before: session.value.nextBeforeCursor
    });
    if (seq !== chatRequestSeq || props.employee.id !== empId) return;
    session.value = {
      ...session.value,
      messages: [...older.messages, ...session.value.messages],
      hasMoreMessages: older.hasMoreMessages,
      nextBeforeCursor: older.nextBeforeCursor
    };
  } catch (err) {
    if (seq !== chatRequestSeq || props.employee.id !== empId) return;
    message.error(err instanceof Error ? err.message : t('chat.single.error.loadHistoryFailed'));
  } finally {
    loadingOlder.value = false;
  }
}

watch(
  () => props.employee.id,
  empId => {
    chatRequestSeq += 1;
    stopExecutionPoll();
    isInterrupting.value = false;
    lastFailedUserMessage.value = null;
    chatInputText.value = '';
    isGenerating.value = false;
    activeExecutionId.value = null;
    activeExecutionStatus.value = null;
    clearActiveThinking();
    hasLoadedSession.value = false;
    sessionLoadErrorState.value = null;
    expandedThinkingIds.value = {};
    showInSessionTasks.value = false;
    loadConversation(empId);
  }
);

watch(
  () => [session.value.messages.length, isGenerating.value],
  ([newLen, generating], [oldLen]) => {
    if (loadingOlder.value) return;
    if (generating || (typeof oldLen === 'number' && typeof newLen === 'number' && newLen > oldLen)) {
      scrollToBottom();
    }
  }
);

onMounted(() => {
  loadConversation(props.employee.id);
});

onUnmounted(() => {
  chatRequestSeq += 1;
  stopExecutionPoll();
});

async function sendChatMessage(retryText?: string) {
  const userText = retryText || chatInputText.value.trim();
  if (!userText || isGenerating.value) return;
  if (!retryText) chatInputText.value = '';

  const targetEmp = props.employee;
  if (targetEmp.status === 'disabled') {
    message.error(t('chat.single.error.employeeDisabled'));
    return;
  }

  if (simulateSendError.value || userText.includes('/fail')) {
    lastFailedUserMessage.value = userText;
    message.error(t('chat.single.error.simulatedSend'));
    return;
  }
  lastFailedUserMessage.value = null;

  const seq = ++chatRequestSeq;
  const chatPayload = { content: userText };
  const idemKey = getOrCreateActionIdempotencyKey('chat_turn', targetEmp.id, 'chat', chatPayload);
  isGenerating.value = true;
  activeExecutionStatus.value = 'accepted';
  activeThinkingKey.value = 'chat.single.thinking.understanding';
  activeThinkingRaw.value = '';

  try {
    const submitted = await chatApi.sendTurn(targetEmp.id, userText, {
      clientMessageId: `cmsg-${idemKey}`,
      idempotencyKey: idemKey
    });
    clearActionIdempotencyKey('chat_turn', targetEmp.id, 'chat', chatPayload);
    if (seq !== chatRequestSeq || props.employee.id !== targetEmp.id) return;
    session.value = submitted.session;
    activeExecutionId.value = submitted.executionId;
    activeExecutionStatus.value = submitted.status;
    startExecutionPoll(targetEmp.id, submitted.executionId, seq);
  } catch (err) {
    if (seq !== chatRequestSeq || props.employee.id !== targetEmp.id) return;
    isGenerating.value = false;
    activeExecutionStatus.value = 'failed';
    clearActiveThinking();
    lastFailedUserMessage.value = userText;
    message.error(err instanceof Error ? err.message : t('chat.single.error.sendFailed'));
  }
}

function retryLastMessage() {
  if (lastFailedUserMessage.value) {
    const cleanText = lastFailedUserMessage.value.replace('/fail', '').trim() || t('chat.single.retryDefaultText');
    simulateSendError.value = false;
    sendChatMessage(cleanText);
  }
}

async function interruptGeneration() {
  if (!isGenerating.value || isInterrupting.value) return;
  const targetEmpId = props.employee.id;
  const targetExecId = activeExecutionId.value;
  const seq = chatRequestSeq;
  isInterrupting.value = true;
  try {
    if (targetExecId) {
      const res = await chatApi.interruptExecution(targetEmpId, targetExecId);
      if (seq !== chatRequestSeq || props.employee.id !== targetEmpId) return;
      session.value = res.session;
      activeExecutionStatus.value = res.execution.status;
      if (res.execution.status === 'interrupted' || res.execution.status === 'completed' || res.execution.status === 'failed') {
        stopExecutionPoll();
        isGenerating.value = false;
        activeExecutionId.value = null;
        clearActiveThinking();
        if (res.execution.status === 'interrupted') {
          message.warning(t('chat.single.notice.interrupted'));
        }
      }
    } else {
      const updated = await chatApi.interruptConversation(targetEmpId);
      if (seq !== chatRequestSeq || props.employee.id !== targetEmpId) return;
      stopExecutionPoll();
      session.value = updated;
      isGenerating.value = false;
      activeExecutionId.value = null;
      activeExecutionStatus.value = 'interrupted';
      clearActiveThinking();
      message.warning(t('chat.single.notice.interrupted'));
    }
  } catch (err) {
    if (seq !== chatRequestSeq || props.employee.id !== targetEmpId) return;
    message.error(err instanceof Error ? t('chat.single.error.interruptWithReason', { reason: err.message }) : t('chat.single.error.interruptFailed'));
    // 真实回查服务端执行与会话状态，禁止在中断失败后伪造“已中断”
    try {
      const [exec, fresh] = await Promise.all([
        targetExecId ? chatApi.getExecutionStatus(targetEmpId, targetExecId).catch(() => null) : Promise.resolve(null),
        chatApi.getEmployeeConversation(targetEmpId, { limit: 30 })
      ]);
      if (seq !== chatRequestSeq || props.employee.id !== targetEmpId) return;
      session.value = fresh;
      if (exec) {
        activeExecutionStatus.value = exec.status;
        if (exec.status === 'completed' || exec.status === 'interrupted' || exec.status === 'failed') {
          stopExecutionPoll();
          isGenerating.value = false;
          activeExecutionId.value = null;
          clearActiveThinking();
        } else {
          isGenerating.value = true;
          activeExecutionId.value = exec.executionId;
          startExecutionPoll(targetEmpId, exec.executionId, seq);
        }
      }
    } catch {
      // 无法核对状态时保持未确认中断前的服务端推断状态
    }
  } finally {
    if (seq === chatRequestSeq && props.employee.id === targetEmpId) {
      isInterrupting.value = false;
    }
  }
}

function insertNewlineAtCursor(target: HTMLTextAreaElement) {
  const start = target.selectionStart ?? chatInputText.value.length;
  const end = target.selectionEnd ?? start;
  const current = chatInputText.value;
  chatInputText.value = `${current.slice(0, start)}\n${current.slice(end)}`;
  void nextTick(() => {
    const nextPos = start + 1;
    target.setSelectionRange(nextPos, nextPos);
    if (end === current.length) {
      target.scrollTop = target.scrollHeight;
    }
  });
}

function handleChatInputKeydown(e: KeyboardEvent) {
  if (e.key !== 'Enter') return;
  if (e.isComposing || e.keyCode === 229) return;

  // Control + Enter 插入换行（同时保留 Shift + Enter 原生换行）
  if (e.ctrlKey) {
    e.preventDefault();
    const textareaEl = e.target instanceof HTMLTextAreaElement ? e.target : chatInputRef.value?.textareaElRef;
    if (textareaEl) {
      insertNewlineAtCursor(textareaEl);
    } else {
      chatInputText.value += '\n';
    }
    return;
  }

  if (e.shiftKey || e.metaKey || e.altKey) return;

  e.preventDefault();
  void sendChatMessage();
}

const annotatedMessages = computed(() => {
  const list = session.value.messages;
  return list.map((msg, idx) => {
    const prev = idx > 0 ? list[idx - 1] : null;
    const next = idx < list.length - 1 ? list[idx + 1] : null;
    const continuedPrev = !!prev && prev.sender === msg.sender;
    const continuedNext = !!next && next.sender === msg.sender;
    return {
      msg,
      continuedPrev,
      continuedNext,
      isRunStart: !continuedPrev,
      isRunEnd: !continuedNext
    };
  });
});
</script>

<template>
  <div class="single-chat-shell">
    <div class="chat-viewport-card">
      <div class="chat-header-bar" :class="{ 'is-scrolled': isScrolled }">
        <div class="ch-leading">
          <button
            type="button"
            class="mobile-back-list-btn"
            :aria-label="t('chat.single.backToListAria')"
            @click="emit('backToList')"
          >
            {{ t('chat.single.backToList') }}
          </button>
        </div>

        <div class="ch-center-pill" :class="{ 'is-elevated': isScrolled }" :title="employee.role">
          <D2EmployeeAvatar :name="employee.name" :preset="employee.avatar" :identity-key="employee.id" size="xs" />
          <div class="ch-info-meta">
            <div class="ch-title-line">
              <strong class="ch-emp-name">{{ employee.name }}</strong>
              <span class="status-pill" :class="tagToneClass(getEmployeeStatusMeta(employee.status).tagType)">
                <span class="status-dot" />
                {{ getEmployeeStatusMeta(employee.status).label }}
              </span>
              <span
                class="ch-model-txt"
                :title="t('chat.single.modelTooltip', { engine: getExecutionEngineMeta(employee.executionEngine).label, model: employee.modelName })"
              >
                {{ getExecutionEngineMeta(employee.executionEngine).shortLabel }} · {{ employee.modelName.replace(/\s*\(.*?\)\s*/g, '') }}
              </span>
              <div v-if="employee.channels.length" class="ch-channels-strip">
                <D2ChannelLogo
                  v-for="ch in employee.channels"
                  :key="ch.platform"
                  :platform="ch.platform"
                  :size="13"
                  :title="`${ch.platformName} (${ch.statusText})`"
                />
              </div>
            </div>
            <div class="ch-sub-line">{{ employee.role }}</div>
          </div>
        </div>

        <div class="ch-actions">
          <button
            type="button"
            class="gb-tasks-toggle-btn"
            :class="{ active: showInSessionTasks }"
            @click="showInSessionTasks = !showInSessionTasks"
          >
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/></svg>
            <span>{{ showInSessionTasks ? t('chat.platform.drawer.collapseTasksAria') : t('chat.platform.drawer.tasksTab', { count: session.sessionTasks.length }) }}</span>
          </button>
        </div>
      </div>

      <div ref="messagesScrollRef" class="chat-messages-scroll" @scroll="handleMessagesScroll">
        <div v-if="isLoadingSession && !hasLoadedSession" class="chat-messages-inner chat-skeleton-list">
          <div class="skeleton-msg left">
            <NSkeleton text style="width: 68%; height: 58px; border-radius: 18px;" />
          </div>
          <div class="skeleton-msg right">
            <NSkeleton text style="width: 44%; height: 42px; border-radius: 18px;" />
          </div>
          <div class="skeleton-msg left">
            <NSkeleton text style="width: 62%; height: 70px; border-radius: 18px;" />
          </div>
        </div>

        <div v-else-if="sessionLoadError && !hasLoadedSession" class="session-error-card">
          <div class="session-error-title">{{ t('chat.single.error.loadSessionTitle', { name: employee.name }) }}</div>
          <div class="session-error-desc">{{ sessionLoadError }}</div>
          <NButton type="primary" round size="small" :loading="isLoadingSession" @click="loadConversation(employee.id)">
            {{ t('chat.single.error.reloadSession') }}
          </NButton>
        </div>

        <div v-else class="chat-messages-inner">
          <div v-if="session.hasMoreMessages" class="load-older-bar">
            <NButton size="small" round secondary :loading="loadingOlder" @click="loadOlderMessages">
              {{ t('chat.session.loadOlder') }}
            </NButton>
          </div>

          <div v-if="session.messages.length === 0 && !isGenerating" class="chat-empty-stage">
            <div class="empty-avatar-halo">
              <D2EmployeeAvatar :name="employee.name" :preset="employee.avatar" :identity-key="employee.id" size="lg" />
            </div>
            <h3>{{ t('chat.single.emptyTitle', { name: employee.name }) }}</h3>
            <p class="chat-empty-hint">
              {{ employee.role ? t('chat.single.emptyHintWithRole', { role: employee.role, name: employee.name }) : t('chat.single.emptyHint', { name: employee.name }) }}
            </p>
          </div>

          <div
            v-for="{ msg, continuedPrev, continuedNext, isRunStart, isRunEnd } in annotatedMessages"
            :key="msg.id"
            class="chat-msg-row"
            :class="[msg.sender, { 'continued-prev': continuedPrev, 'continued-next': continuedNext }]"
          >
            <div v-if="msg.sender === 'assistant'" class="gb-avatar-gutter">
              <D2EmployeeAvatar v-if="isRunEnd" :name="employee.name" :preset="employee.avatar" :identity-key="employee.id" size="xs" />
            </div>
            <div class="gb-msg-col" :class="msg.sender">
              <div v-if="msg.sender === 'assistant' && isRunStart" class="gb-sender-row">
                <strong>{{ employee.name }}</strong>
                <span class="msg-time">{{ msg.time }}</span>
              </div>
              <div v-if="msg.thinking" class="msg-thinking-box">
                <button
                  type="button"
                  class="thinking-toggle-btn"
                  @click="toggleThinking(msg.id)"
                >
                  <span class="th-label">{{ t('chat.session.thinking.badge') }}</span>
                  <span class="th-chevron">{{ expandedThinkingIds[msg.id] ? t('chat.single.thinking.collapse') : t('chat.single.thinking.expand') }}</span>
                </button>
                <p v-if="expandedThinkingIds[msg.id]" class="thinking-content">{{ msg.thinking }}</p>
              </div>
              <div
                class="msg-bubble"
                :class="{ 'is-continued-prev': continuedPrev, 'is-continued-next': continuedNext }"
              >
                <div class="msg-content">{{ msg.content }}</div>
                <div v-if="msg.generatedTaskId" class="msg-task-pill">
                  <span>{{ t('chat.single.linkedTask') }}<code>{{ msg.generatedTaskId }}</code></span>
                </div>
              </div>
              <span v-if="msg.sender === 'user'" class="msg-time user-time">{{ msg.time }}</span>
            </div>
          </div>

          <div v-if="isGenerating" class="chat-msg-row assistant generating">
            <div class="gb-avatar-gutter">
              <D2EmployeeAvatar :name="employee.name" :preset="employee.avatar" :identity-key="employee.id" size="xs" />
            </div>
            <div class="gb-msg-col assistant">
              <div class="msg-bubble generating-bubble">
                <div class="msg-thinking-box active">
                  <span class="th-label">
                    {{ activeExecutionStatus === 'accepted' ? t('chat.single.status.starting') : t('chat.single.status.processing') }}
                  </span>
                  <p class="thinking-content">{{ activeThinkingText }}</p>
                </div>
                <div class="generating-footer">
                  <div class="generating-dots">
                    <span></span><span></span><span></span>
                  </div>
                  <NButton
                    size="tiny"
                    round
                    type="error"
                    secondary
                    :loading="isInterrupting"
                    :disabled="isInterrupting"
                    @click="interruptGeneration"
                  >
                    {{ t('chat.single.interruptButton') }}
                  </NButton>
                </div>
              </div>
            </div>
          </div>

          <div v-if="lastFailedUserMessage" class="chat-msg-row user error-row">
            <div class="gb-msg-col user">
              <div class="msg-bubble error-bubble">
                <div class="msg-content">{{ lastFailedUserMessage }}</div>
                <div class="error-retry-pill">
                  <span>{{ t('chat.single.error.retryHint') }}</span>
                  <NButton size="tiny" round type="error" @click="retryLastMessage">{{ t('chat.session.send.retry') }}</NButton>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="chat-input-bar">
        <button
          v-if="!atBottom && session.messages.length > 0"
          type="button"
          class="gb-scroll-bottom-btn"
          :aria-label="t('chat.session.scrollToBottom')"
          :title="t('chat.session.scrollToBottom')"
          @click="scrollToBottom(true)"
        >
          <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 4.5v10.5M5.75 11l4.25 4.25L14.25 11" /></svg>
        </button>

        <div class="gb-composer-wrap">
          <div v-if="employee.status === 'disabled'" class="chat-disabled-banner">
            {{ t('chat.single.disabledBanner') }}
          </div>
          <div v-else class="gb-composer-island">
            <NInput
              ref="chatInputRef"
              v-model:value="chatInputText"
              type="textarea"
              :autosize="{ minRows: 1, maxRows: 6 }"
              :placeholder="t('chat.single.inputPlaceholder', { name: employee.name })"
              :disabled="isGenerating"
              @keydown="handleChatInputKeydown"
            />
            <div class="input-actions-bar">
              <span class="composer-hint">{{ t('chat.single.composerHint') }}</span>
              <div class="input-actions-col">
                <NButton
                  v-if="isGenerating"
                  size="small"
                  circle
                  type="error"
                  class="gb-circle-cta is-stop"
                  :loading="isInterrupting"
                  :disabled="isInterrupting"
                  :title="t('chat.single.interruptButton')"
                  :aria-label="t('chat.single.interruptButton')"
                  @click="interruptGeneration"
                >
                  <template #icon><ConversationControlIcon kind="stop" /></template>
                </NButton>
                <NButton
                  type="primary"
                  size="small"
                  circle
                  class="gb-circle-cta is-send"
                  :loading="isGenerating"
                  :disabled="!chatInputText.trim()"
                  :title="t('chat.single.sendButton')"
                  :aria-label="t('chat.single.sendButton')"
                  @click="sendChatMessage()"
                >
                  <template #icon><ConversationControlIcon kind="send" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <div v-if="showInSessionTasks" class="session-tasks-panel">
      <div class="stp-header">
        <strong>{{ t('chat.single.tasksPanel.title', { count: session.sessionTasks.length }) }}</strong>
        <button type="button" class="close-btn" :title="t('chat.single.tasksPanel.closeTitle')" @click="showInSessionTasks = false">›</button>
      </div>
      <div class="stp-list">
        <div
          v-for="task in session.sessionTasks"
          :key="task.id"
          class="stp-task-card"
        >
          <div class="stp-title-row">
            <code class="stp-task-code">{{ task.taskId }}</code>
            <span class="status-pill" :class="tagToneClass(getTaskStatusMeta(task.status).tagType)">
              <span class="status-dot" />
              {{ getTaskStatusMeta(task.status).label }}
            </span>
          </div>
          <p class="stp-tool">{{ t('chat.single.tasksPanel.tool', { tool: task.toolUsed }) }}</p>
          <p class="stp-artifact">{{ task.outputArtifact || t('chat.single.tasksPanel.noArtifact') }}</p>
          <div class="stp-logs">
            <span v-for="(log, idx) in task.logs" :key="idx">{{ log }}</span>
            <span v-if="!task.logs?.length" class="stp-no-logs">{{ t('chat.single.tasksPanel.noLogs') }}</span>
          </div>
        </div>
        <div v-if="!session.sessionTasks.length" class="empty-note">
          {{ t('chat.single.tasksPanel.empty') }}
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.single-chat-shell {
  display: flex;
  gap: 0;
  height: 100%;
  min-height: 520px;
  min-width: 0;
  background: var(--gb-bg-pane);
}
.chat-viewport-card {
  position: relative;
  flex: 1;
  min-width: 0;
  border: 0;
  border-radius: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--gb-bg-pane);
}

/* 1. Grok Bot Floating Header Bar */
.chat-header-bar {
  position: absolute;
  top: 0;
  inset-inline: 0;
  z-index: 12;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, auto) minmax(max-content, 1fr);
  align-items: center;
  gap: 8px;
  min-height: 60px;
  padding: 10px 16px;
  background: linear-gradient(to bottom, #FFFFFF 52%, rgba(255, 255, 255, 0.86) 76%, rgba(255, 255, 255, 0));
  pointer-events: none;
}
.ch-leading,
.ch-center-pill,
.ch-actions {
  pointer-events: auto;
}
.ch-leading {
  display: flex;
  align-items: center;
  min-width: 0;
}
.ch-center-pill {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  min-height: 40px;
  max-width: min(460px, 62vw);
  padding: 4px 14px 4px 7px;
  border-radius: 9999px;
  background: rgba(255, 255, 255, 0.92);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  box-shadow: var(--gb-shadow-pill-resting);
  transition: box-shadow 180ms var(--gb-ease-out), background-color 180ms var(--gb-ease-out);
}
.ch-center-pill.is-elevated {
  background: rgba(255, 255, 255, 0.96);
  box-shadow: var(--gb-shadow-pill);
}
.ch-info-meta {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.ch-title-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.ch-emp-name {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--gb-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ch-model-txt {
  font-size: 11px;
  font-family: var(--gb-font-mono);
  color: var(--gb-text-tertiary);
  background: var(--gb-bg-secondary);
  padding: 1px 6px;
  border-radius: 9999px;
  max-width: 140px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.mobile-back-list-btn {
  display: none;
  appearance: none;
  background: var(--gb-bg-elevated);
  border: 0;
  box-shadow: var(--gb-shadow-pill-resting);
  color: var(--gb-text-primary);
  border-radius: 9999px;
  padding: 6px 11px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
}
.mobile-back-list-btn:hover {
  background: var(--gb-bg-elevated-hover);
}
@media (max-width: 960px) {
  .mobile-back-list-btn {
    display: inline-flex;
    align-items: center;
  }
}
.ch-channels-strip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.ch-sub-line {
  font-size: 11.5px;
  line-height: 15px;
  color: var(--gb-text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.ch-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  flex-shrink: 0;
}
.gb-tasks-toggle-btn {
  height: 34px;
  padding: 0 12px;
  border-radius: 9999px;
  border: 0;
  background: rgba(255, 255, 255, 0.90);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  box-shadow: var(--gb-shadow-pill-resting);
  color: var(--gb-text-primary);
  font-size: 12.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  transition: background-color 140ms ease, color 140ms ease, box-shadow 140ms ease;
}
.gb-tasks-toggle-btn:hover {
  background: var(--gb-bg-elevated-hover);
}
.gb-tasks-toggle-btn.active {
  background: var(--gb-bg-primary);
  color: var(--gb-text-on-primary);
  box-shadow: none;
}

/* Status Pill */
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-weight: 500;
  line-height: 1.3;
  padding: 1.5px 7px;
  border-radius: 9999px;
  background: var(--gb-bg-secondary);
  color: var(--gb-text-secondary);
  white-space: nowrap;
  flex-shrink: 0;
}
.status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--gb-text-tertiary);
  flex-shrink: 0;
}
.status-pill.info { background: var(--gb-accent-soft); color: var(--gb-accent-text); }
.status-pill.info .status-dot { background: var(--gb-accent); }
.status-pill.warning { background: var(--gb-warn-soft); color: var(--gb-warn-text); }
.status-pill.warning .status-dot { background: var(--gb-warn); }
.status-pill.success { background: var(--gb-success-soft); color: var(--gb-success-text); }
.status-pill.success .status-dot { background: var(--gb-success); }
.status-pill.danger { background: var(--gb-danger-soft); color: var(--gb-danger-text); }
.status-pill.danger .status-dot { background: var(--gb-danger); }
.status-pill.neutral { background: var(--gb-bg-secondary); color: var(--gb-text-secondary); }

/* 2. Pure White Message Canvas & Signature Bubbles */
.chat-messages-scroll {
  flex: 1;
  padding: 78px clamp(18px, 4vw, 40px) 168px;
  overflow-y: auto;
  background: var(--gb-bg-pane);
  scrollbar-gutter: stable;
}
.chat-messages-inner {
  max-width: 720px;
  width: 100%;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 0;
}
.load-older-bar {
  text-align: center;
  margin-bottom: 14px;
}
.chat-empty-stage {
  margin: 64px auto 24px;
  max-width: 440px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}
.empty-avatar-halo {
  padding: 4px;
  border-radius: 9999px;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-island);
}
.chat-empty-stage h3 {
  margin: 6px 0 0;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--gb-text-primary);
}
.chat-empty-hint {
  margin: 0;
  font-size: 14px;
  line-height: 1.6;
  color: var(--gb-text-tertiary);
}
.chat-skeleton-list {
  gap: 14px;
}
.skeleton-msg { display: flex; }
.skeleton-msg.left { justify-content: flex-start; }
.skeleton-msg.right { justify-content: flex-end; }
.session-error-card {
  max-width: 440px;
  margin: 48px auto;
  background: var(--gb-bg-elevated);
  box-shadow: var(--gb-shadow-island);
  border-radius: 20px;
  padding: 28px 24px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}
.session-error-title { font-size: 15px; font-weight: 600; color: var(--gb-text-primary); }
.session-error-desc { font-size: 13px; color: var(--gb-text-secondary); }

.chat-msg-row {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  width: 100%;
  margin-top: 14px;
}
.chat-msg-row:first-child { margin-top: 0; }
.chat-msg-row.continued-prev { margin-top: 3px; }
.chat-msg-row.user { justify-content: flex-end; }
.chat-msg-row.assistant { justify-content: flex-start; }
@media (prefers-reduced-motion: no-preference) {
  .chat-msg-row {
    animation: gb-msg-enter 200ms var(--gb-ease-spring) backwards;
  }
}

.gb-avatar-gutter {
  width: 26px;
  flex-shrink: 0;
  display: flex;
  align-items: flex-end;
  justify-content: center;
  padding-bottom: 2px;
}
.gb-msg-col {
  display: flex;
  flex-direction: column;
  min-width: 0;
  max-width: min(82%, 580px);
}
.gb-msg-col.user { align-items: flex-end; }
.gb-msg-col.assistant { align-items: flex-start; }
.gb-sender-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 4px;
  padding-inline-start: 4px;
}
.gb-sender-row strong {
  font-size: 12px;
  font-weight: 500;
  color: var(--gb-text-secondary);
}

.msg-bubble {
  max-width: 100%;
  padding: 8px 14px;
  border-radius: var(--gb-bubble-radius);
  font-size: var(--gb-prose-size);
  line-height: var(--gb-prose-line);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.chat-msg-row.user .msg-bubble {
  background-color: var(--gb-bubble-user-fill);
  background-image: var(--gb-bubble-user-sheen);
  color: var(--gb-bubble-user-text);
}
.chat-msg-row.user .msg-bubble.is-continued-prev {
  border-top-right-radius: var(--gb-bubble-radius-grouped);
}
.chat-msg-row.user .msg-bubble.is-continued-next {
  border-bottom-right-radius: var(--gb-bubble-radius-grouped);
}
.chat-msg-row.assistant .msg-bubble {
  background-color: var(--gb-bubble-agent-fill);
  background-image: var(--gb-bubble-agent-sheen);
  box-shadow: var(--gb-bubble-agent-shadow);
  color: var(--gb-text-primary);
}
.chat-msg-row.assistant .msg-bubble.is-continued-prev {
  border-top-left-radius: var(--gb-bubble-radius-grouped);
}
.chat-msg-row.assistant .msg-bubble.is-continued-next {
  border-bottom-left-radius: var(--gb-bubble-radius-grouped);
}
.msg-content {
  white-space: pre-wrap;
  word-break: break-word;
}
.msg-thinking-box {
  background: var(--gb-bg-quaternary);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-quaternary);
  padding: 6px 11px;
  border-radius: 12px;
  font-size: 12.5px;
  color: var(--gb-text-secondary);
  margin-bottom: 5px;
  max-width: 100%;
}
.msg-thinking-box.active {
  background: var(--gb-bg-elevated);
  box-shadow: inset 0 0 0 0.5px var(--gb-accent-border);
  margin-bottom: 0;
}
.thinking-toggle-btn {
  width: 100%;
  background: transparent;
  border: none;
  padding: 0;
  font: inherit;
  color: var(--gb-text-tertiary);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  cursor: pointer;
  text-align: left;
}
.thinking-toggle-btn:hover { color: var(--gb-text-primary); }
.th-label { font-weight: 500; color: var(--gb-text-secondary); }
.th-chevron { font-size: 11.5px; color: var(--gb-text-quaternary); }
.thinking-content {
  margin: 6px 0 0 0;
  padding-top: 6px;
  border-top: 1px solid var(--gb-border-quaternary);
  white-space: pre-line;
  line-height: 1.55;
  color: var(--gb-text-secondary);
}
.msg-task-pill {
  font-size: 12px;
  background: var(--gb-bg-elevated);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-secondary);
  color: var(--gb-text-primary);
  padding: 5px 10px;
  border-radius: 10px;
}
.msg-task-pill code {
  font-family: var(--gb-font-mono);
  color: var(--gb-accent-text);
}
.msg-time {
  font-variant-numeric: tabular-nums;
  font-size: 11px;
  color: var(--gb-text-quaternary);
}
.user-time {
  margin-top: 4px;
  padding-inline-end: 4px;
}
.error-bubble {
  background: var(--gb-danger-soft) !important;
  background-image: none !important;
  box-shadow: inset 0 0 0 0.5px var(--gb-danger-border) !important;
  color: var(--gb-danger-text) !important;
}
.error-retry-pill {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
  margin-top: 4px;
  padding-top: 6px;
  border-top: 1px dashed var(--gb-danger-border);
}
.generating-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.generating-dots {
  display: inline-flex;
  gap: 4px;
  align-items: center;
  padding: 4px 0;
}
.generating-dots span {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--gb-accent);
  animation: pulse-dot 1.2s infinite ease-in-out;
}
.generating-dots span:nth-child(2) { animation-delay: 0.2s; }
.generating-dots span:nth-child(3) { animation-delay: 0.4s; }
@keyframes pulse-dot {
  0%, 80%, 100% { opacity: 0.3; transform: scale(0.85); }
  40% { opacity: 1; transform: scale(1.1); }
}

/* 3. Grok Bot Floating Bottom Prompt Island */
.chat-input-bar {
  position: absolute;
  bottom: 0;
  inset-inline: 0;
  z-index: 12;
  padding: 20px clamp(16px, 4vw, 36px) 16px;
  background: linear-gradient(to top, #FFFFFF 64%, rgba(255, 255, 255, 0.90) 84%, rgba(255, 255, 255, 0));
  pointer-events: none;
}
.gb-scroll-bottom-btn {
  position: absolute;
  top: -26px;
  left: 50%;
  transform: translateX(-50%);
  width: 34px;
  height: 34px;
  border-radius: 9999px;
  border: 0;
  background: var(--gb-bg-elevated);
  color: var(--gb-text-primary);
  box-shadow: var(--gb-shadow-control);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  pointer-events: auto;
  transition: background-color 140ms ease, transform 140ms var(--gb-ease-out);
}
.gb-scroll-bottom-btn:hover {
  background: var(--gb-bg-elevated-hover);
  transform: translateX(-50%) translateY(-1px);
}
.gb-composer-wrap {
  width: 100%;
  max-width: 720px;
  margin: 0 auto;
  pointer-events: auto;
}
.chat-disabled-banner {
  padding: 11px 16px;
  background: var(--gb-warn-soft);
  color: var(--gb-warn-text);
  font-size: 12.5px;
  text-align: center;
  border-radius: 16px;
}
.gb-composer-island {
  width: 100%;
  background: var(--gb-bg-elevated);
  border: 0;
  border-radius: 24px;
  padding: 11px 12px 9px 16px;
  box-shadow: var(--gb-shadow-island);
  transition: box-shadow 180ms var(--gb-ease-out);
}
.gb-composer-island:focus-within {
  box-shadow: var(--gb-shadow-island-focus);
}
.gb-composer-island :deep(.n-input) {
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-focus: none !important;
  --n-box-shadow-focus: none !important;
  --n-color: transparent !important;
  --n-color-focus: transparent !important;
  --n-color-disabled: transparent !important;
  --n-text-color: var(--gb-text-primary) !important;
  --n-placeholder-color: var(--gb-text-quaternary) !important;
  --n-caret-color: var(--gb-text-primary) !important;
  --n-font-size: 15px !important;
}
.gb-composer-island :deep(.n-input__textarea-el) {
  padding: 2px 2px;
  line-height: 22px;
  font-size: 15px;
}
.gb-composer-island :deep(.n-input__textarea-el::placeholder),
.gb-composer-island :deep(.n-input__placeholder) {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.input-actions-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 6px;
}
.composer-hint {
  font-size: 11.5px;
  color: var(--gb-text-quaternary);
}
.input-actions-col {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-left: auto;
}
.gb-circle-cta {
  width: 32px !important;
  height: 32px !important;
}
.gb-circle-cta.is-send {
  --n-color: var(--gb-bg-primary) !important;
  --n-color-hover: var(--gb-bg-primary-hover) !important;
  --n-color-pressed: #000000 !important;
  --n-color-disabled: var(--gb-bg-primary-disabled) !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-disabled: none !important;
  --n-text-color: var(--gb-text-on-primary) !important;
  --n-text-color-disabled: rgba(28, 28, 28, 0.30) !important;
}
.gb-circle-cta.is-stop {
  --n-color: var(--gb-danger) !important;
  --n-color-hover: #C82532 !important;
  --n-border: none !important;
  --n-text-color: #FFFFFF !important;
}

/* 4. Right Info Pane (Tasks) */
.session-tasks-panel {
  width: 320px;
  border: 0;
  border-left: 1px solid var(--gb-border-tertiary);
  background: var(--gb-bg-drawer);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  overflow: hidden;
}
.stp-header {
  height: 60px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 0 14px;
  border-bottom: 1px solid var(--gb-border-quaternary);
  background: var(--gb-bg-drawer);
  font-size: 13.5px;
  color: var(--gb-text-primary);
}
.stp-header strong {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.close-btn {
  width: 28px;
  height: 28px;
  background: transparent;
  border: none;
  cursor: pointer;
  color: var(--gb-text-tertiary);
  font-size: 15px;
  border-radius: 9999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: background-color 140ms ease, color 140ms ease;
}
.close-btn:hover {
  background: var(--gb-bg-hover);
  color: var(--gb-text-primary);
}
.close-btn:focus-visible {
  outline: 2px solid var(--gb-focus-ring);
  outline-offset: 2px;
}
.stp-list {
  flex: 1;
  padding: 12px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.stp-task-card {
  background: var(--gb-bg-elevated);
  border: 0;
  box-shadow: var(--gb-shadow-card);
  border-radius: 14px;
  padding: 11px 13px;
  font-size: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.stp-title-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}
.stp-task-code {
  font-family: var(--gb-font-mono);
  font-variant-numeric: tabular-nums;
  font-size: 12px;
  color: var(--gb-text-primary);
  font-weight: 600;
}
.stp-tool { margin: 0; color: var(--gb-text-secondary); }
.stp-artifact { margin: 0; color: var(--gb-text-primary); font-weight: 500; }
.stp-logs {
  background: #141416;
  color: #E4E4E7;
  padding: 8px 10px;
  border-radius: 10px;
  font-family: var(--gb-font-mono);
  font-size: 11.5px;
  max-height: 88px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 3px;
  line-height: 1.48;
}
.stp-no-logs { color: rgba(255, 255, 255, 0.42); }
.empty-note {
  font-size: 12.5px;
  color: var(--gb-text-tertiary);
  padding: 24px 12px;
  text-align: center;
}

@media (max-width: 1320px) {
  .chat-header-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .ch-leading:empty {
    display: none;
  }
  .ch-center-pill {
    flex: 0 1 auto;
    min-width: 0;
    max-width: min(400px, 58%);
  }
}
@media (max-width: 900px) {
  .single-chat-shell {
    flex-direction: column;
    min-height: 460px;
  }
  .chat-viewport-card { min-height: 420px; }
  .session-tasks-panel {
    width: 100%;
    max-height: 280px;
    border-left: 0;
    border-top: 1px solid var(--gb-border-tertiary);
  }
}
@media (max-width: 760px) {
  .chat-header-bar {
    position: relative;
    top: auto;
    inset-inline: auto;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 0;
    padding: 8px 12px;
    background: var(--gb-bg-pane);
    border-bottom: 1px solid var(--gb-border-quaternary);
    pointer-events: auto;
  }
  .ch-center-pill {
    flex: 1 1 160px;
    max-width: none;
    min-height: 36px;
    padding: 3px 10px 3px 5px;
    box-shadow: none;
    background: var(--gb-bg-quaternary);
  }
  .ch-model-txt,
  .ch-channels-strip,
  .ch-sub-line,
  .composer-hint {
    display: none;
  }
  .chat-messages-scroll {
    padding: 14px 12px 164px;
  }
}
@media (max-width: 640px) {
  .gb-msg-col {
    max-width: 90%;
  }
  .chat-input-bar {
    padding: 16px 10px 12px;
  }
}
</style>
