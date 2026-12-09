<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { platformRequest, post } from '../api/platform';
import { formatDateTime, t } from '../i18n';

const props = defineProps<{ kind: 'image' | 'video' }>();
interface Entry {
  generation_id: string;
  operation?: string;
  status?: string;
  billing_status?: string;
  error_code?: string;
  started_at?: string;
  agent_name?: string;
  credits_per_image?: string;
  charged_credits?: string | null;
}
const video = computed(() => props.kind === 'video');
const records = ref<Entry[]>([]),
  loaded = ref(false),
  cursor = ref(''),
  selected = ref(''),
  reason = ref('');
const busy = ref(false),
  error = ref('');
const lifetime = new AbortController();
const labels = computed<Record<string, string>>(() => ({
  admitted: t('settings.genRecords.status.admitted'),
  dispatched: t('settings.genRecords.status.dispatched'),
  ready: t('common.state.saved'),
  failed: t('common.state.failed'),
  pending_review: t('settings.genRecords.status.pendingReview'),
  settled: t('settings.genRecords.status.settled'),
  pending: t('settings.genRecords.status.pending'),
  no_charge: t('settings.genRecords.status.noCharge'),
}));
async function refresh(more = false) {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const q = new URLSearchParams({ scope: 'all', limit: '20' });
    if (more) q.set('cursor', cursor.value);
    const path = video.value
      ? '/platform/default-plugins/video-generation/reviews'
      : '/image-generations?' + q;
    const result = await platformRequest<{ items: Entry[]; next_cursor?: string }>(path, {
      signal: AbortSignal.any([lifetime.signal, AbortSignal.timeout(20000)]),
    });
    if (lifetime.signal.aborted) return;
    if (more && result.next_cursor && result.next_cursor === cursor.value)
      throw new Error(t('settings.genRecords.cursorStuck'));
    records.value = more ? [...records.value, ...result.items] : result.items;
    cursor.value = result.next_cursor || '';
    loaded.value = true;
  } catch (e) {
    if (!lifetime.signal.aborted) error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function resolve(action: 'reconcile' | 'close_no_charge') {
  if (!selected.value || !reason.value.trim() || busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const id = encodeURIComponent(selected.value);
    const path = video.value
      ? '/platform/default-plugins/video-generation/reviews/' + id
      : '/image-generations/' + id + '/resolve';
    await platformRequest(path, {
      ...post({ action, reason: reason.value.trim() }),
      signal: AbortSignal.any([lifetime.signal, AbortSignal.timeout(20000)]),
    });
    selected.value = reason.value = '';
  } catch (e) {
    if (!lifetime.signal.aborted) error.value = String(e);
    return;
  } finally {
    busy.value = false;
  }
  if (!lifetime.signal.aborted) await refresh();
}
onMounted(() => {
  void refresh();
});
onUnmounted(() => lifetime.abort());
</script>

<template>
  <section class="records">
    <header>
      <h3>{{ video ? t('settings.genRecords.titleVideo') : t('settings.genRecords.titleImage') }}</h3>
      <span v-if="video && loaded && !error" class="count">{{
        records.length === 100 ? '100+' : records.length
      }}</span>
      <button type="button" class="refresh" :disabled="busy" :aria-label="t('settings.genRecords.refreshAria')" @click="refresh()">
        {{ t('common.action.refresh') }}
      </button>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-else-if="!loaded" class="empty">{{ t('settings.shared.loadingRecords') }}</p>
    <p v-else-if="!records.length" class="empty">{{ video ? t('settings.genRecords.emptyVideo') : t('settings.genRecords.emptyImage') }}</p>
    <div v-if="records.length" class="list">
      <article v-for="item in records" :key="item.generation_id">
        <template v-if="!video"
          ><strong>{{ item.agent_name }}</strong> · {{ item.operation === 'edit' ? t('settings.shared.imageToImage') : t('settings.shared.textToImage') }} · {{ labels[item.status || ''] }} ·
          {{ labels[item.billing_status || ''] }}
          <p>
            {{ t('settings.genRecords.imageMeta', {
              time: formatDateTime(item.started_at),
              unitPrice: item.credits_per_image ?? '',
              charged: item.charged_credits ?? t('settings.genRecords.pendingCharge'),
            }) }}
          </p></template
        >
        <code>{{ item.generation_id }}</code>
        <p v-if="video">{{ item.error_code }}</p>
        <button
          v-if="video || item.status === 'pending_review'"
          type="button"
          :disabled="busy"
          @click="
            selected = item.generation_id;
            reason = '';
          "
        >
          {{ t('settings.genRecords.resolveButton') }}
        </button>
        <div v-if="selected === item.generation_id" class="resolve">
          <input v-model="reason" :aria-label="t('settings.genRecords.reasonAria')" :placeholder="t('settings.genRecords.reasonPlaceholder')" maxlength="1024" />
          <button type="button" :disabled="busy || !reason.trim()" @click="resolve('reconcile')">
            {{ video ? t('settings.genRecords.reconcileVideo') : t('settings.genRecords.reconcileImage') }}
          </button>
          <button type="button" :disabled="busy || !reason.trim()" @click="resolve('close_no_charge')">
            {{ t('settings.genRecords.closeNoCharge') }}
          </button>
        </div>
      </article>
      <button v-if="cursor" type="button" :disabled="busy" @click="refresh(true)">{{ t('settings.shared.loadMore') }}</button>
    </div>
  </section>
</template>
<style scoped>
.records {
  padding: 20px;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: 10px;
  min-width: 0;
}
header,
.resolve {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
h3 {
  margin: 0;
  font-size: 16px;
}
.count {
  border-radius: 1em;
  background: var(--id-bg-muted);
  padding: 0 7px;
  font-size: 12px;
}
button {
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  color: var(--id-accent-primary);
  background: none;
  padding: 3px 0;
  border: 0;
}
button:disabled {
  opacity: 0.5;
  cursor: default;
}
.refresh {
  margin-left: auto;
}
.empty {
  text-align: center;
  color: var(--id-text-muted);
  padding: 20px 0 10px;
}
.list {
  max-height: 22rem;
  overflow: auto;
}
article {
  border-top: 1px solid var(--id-border-subtle);
  padding: 12px 0;
  margin-top: 12px;
  font-size: 13px;
}
code,
p {
  overflow-wrap: anywhere;
}
article p {
  color: var(--id-text-secondary);
  margin: 4px 0;
}
.resolve input {
  width: 100%;
  min-width: 0;
  font: inherit;
  padding: 6px;
  border: 1px solid var(--id-border-subtle);
  border-radius: 5px;
}
[role='alert'] {
  color: var(--id-status-danger);
}
</style>
