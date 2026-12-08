<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { NButton, NInput } from 'naive-ui';
import { taskApi, type WebCardComment } from '../api/tasks';
import { D2ApiError } from '../api/client';

const props = defineProps<{ workspace: string; taskId: string; version: string; edition: number; waiting?: boolean }>();
const emit = defineEmits<{ submitted: [] }>();
const items = ref<WebCardComment[]>([]);
const allowed = ref(false);
const loaded = ref(false);
const canStop = ref(false);
const restartEdition = ref<number>();
const stopPending = ref(false);
let poll: ReturnType<typeof setTimeout> | undefined;
const body = ref('');
const busy = ref(false);
const error = ref('');
const notice = ref('');
let controller = new AbortController();
let revision = 0;
let retry: { body: string; key: string; restartEdition: number | undefined } | null = null;
const text = computed(() => body.value.trim());
const stamp = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
function timeLabel(value: string) { return stamp.format(new Date(value)); }
async function refresh() {
  clearTimeout(poll);
  controller.abort();
  controller = new AbortController();
  const mine = ++revision;
  try {
    const data = await taskApi.comments(props.workspace, props.taskId, controller.signal);
    if (mine !== revision) return;
    items.value = data.items;
    allowed.value = data.can_comment;
    canStop.value = data.can_stop;
    restartEdition.value = data.restart_edition;
    stopPending.value = !!data.stop_pending;
    if (stopPending.value) poll = setTimeout(() => void refresh(), 2500);
    loaded.value = true;
  } catch (cause) {
    if (mine !== revision) return;
    if (cause instanceof D2ApiError && [401, 403, 404].includes(cause.status)) {
      allowed.value = false;
      canStop.value = false;
      restartEdition.value = undefined;
      stopPending.value = false;
      items.value = [];
      loaded.value = false;
    } else error.value = cause instanceof Error ? cause.message : '评论暂时无法加载';
  }
}
async function send() {
  if ((!allowed.value && !restartEdition.value) || busy.value || !text.value) return;
  const submitted = text.value;
  retry = retry?.body === submitted ? retry : { body: submitted, key: crypto.randomUUID(), restartEdition: restartEdition.value };
  const edition = retry.restartEdition;
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    const v = await taskApi.comment(props.workspace, props.taskId, retry.key, submitted, edition);
    body.value = '';
    retry = null;
    notice.value = edition ? '新一轮已受理。' : v.waiting_confirmation ? '评论已记录，任务仍在等待确认。' : '评论已发送。';
    await refresh();
    emit('submitted');
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '评论未发送';
    if (cause instanceof D2ApiError && [401, 403, 404].includes(cause.status)) await refresh();
  } finally {
    busy.value = false;
  }
}
async function stop() {
  if (!canStop.value || busy.value) return;
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    await taskApi.decide(props.workspace, props.taskId, props.edition, 'stopped');
    notice.value = '已提交停止请求。';
    await refresh();
    emit('submitted');
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '停止未提交';
    await refresh();
  } finally { busy.value = false; }
}
watch(() => props.version, () => void refresh(), { immediate: true });
onBeforeUnmount(() => { revision++; clearTimeout(poll); controller.abort(); });
</script>

<template>
  <section v-if="loaded || error" class="card-comments" aria-label="评论">
    <header class="actions"><h3>评论</h3>
      <NButton v-if="canStop" size="small" secondary type="error" :disabled="busy" @click="stop">停止任务</NButton>
    </header>
    <ol v-if="items.length" class="thread" aria-label="任务评论">
      <li v-for="comment in items" :key="comment.id">
        <div class="attribution"><strong>{{ comment.author }}</strong><time :datetime="comment.created_at">{{ timeLabel(comment.created_at) }}</time></div>
        <p class="message">{{ comment.text }}</p>
        <small v-if="comment.status === 'waiting_confirmation'">已记录，未推进任务</small>
        <small v-else-if="comment.status === 'not_delivered'">已记录，未交给经办人处理</small>
      </li>
    </ol>
    <p v-else-if="loaded" class="hint">还没有评论</p>
    <p v-if="stopPending" class="hint">还不能开始新一轮，请等待停稳或核对执行结果。</p>
    <form v-if="allowed || restartEdition" class="compose" @submit.prevent="send">
      <NInput v-model:value="body" type="textarea" :aria-label="restartEdition ? '填写新一轮的要求' : '写评论'" :placeholder="restartEdition ? '填写新一轮的要求…' : '写评论…'" :maxlength="16000" :disabled="busy" :autosize="{ minRows: 2, maxRows: 6 }" />
      <div class="actions">
        <span class="hint">{{ restartEdition ? '在同一张任务卡上开启新一轮。' : waiting ? '任务正在等待确认，评论只会记录。' : '评论会作为补充信息发给当前经办人。' }}</span>
        <NButton type="primary" size="small" attr-type="submit" :loading="busy" :disabled="busy || !text">{{ restartEdition ? '开始新一轮' : '发表评论' }}</NButton>
      </div>
    </form>
    <p v-if="error" class="failure" role="alert">{{ error }}</p>
    <p v-else-if="notice" class="hint" role="status">{{ notice }}</p>
  </section>
</template>

<style scoped>
.card-comments{margin-block:12px;padding:14px 16px;border:1px solid var(--id-border-subtle);border-radius:12px;background:var(--id-bg-surface);min-width:0}
h3{margin:0;font-size:14px;font-weight:650}
.thread{list-style:none;margin:0;padding:0;max-height:26rem;overflow:auto}
.thread li{padding:10px 0;border-bottom:1px solid var(--id-border-subtle);overflow-wrap:anywhere}
.attribution,.actions{display:flex;gap:8px;align-items:center;flex-wrap:wrap}
.attribution time,.hint,small{color:var(--id-text-secondary);font-size:12px}
.message{margin:4px 0;white-space:pre-wrap;font-size:13px}
.compose{display:grid;gap:8px;margin-top:12px}
.actions{justify-content:space-between}
.hint,.failure{margin:8px 0 0}
.actions .hint{margin:0}
.failure{color:var(--id-danger,#b42318);font-size:13px}
</style>
