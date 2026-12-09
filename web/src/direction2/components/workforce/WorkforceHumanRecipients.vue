<script setup lang="ts">
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NInput, NModal, NSkeleton } from 'naive-ui';
import { humanRequestsApi, type HumanRecipient, type HumanRecipients } from '../../api/human-requests';
import { selectorKey, type SelectionCandidate } from '../../api/selectors';
import { t } from '../../i18n';
import D2ChannelLogo from '../D2ChannelLogo.vue';
import PlatformIdentityPicker from '../PlatformIdentityPicker.vue';

const props = defineProps<{ workspace: string; employeeId: string }>();
const emit = defineEmits<{ loaded: [count: number] }>();
const saved = ref<HumanRecipients>();
const draft = ref<HumanRecipient[]>([]);
const picking = ref<'specialist' | 'default' | null>(null);
const loading = ref(false);
const saving = ref(false);
const error = ref('');
const savedNotice = ref(false);
let controller = new AbortController();

const dirty = computed(() => !!saved.value && JSON.stringify(saved.value.recipients) !== JSON.stringify(draft.value));
const defaultRecipient = computed(() => draft.value.find(recipient => recipient.is_default));
const specialists = computed(() => draft.value.filter(recipient => !recipient.is_default));
const valid = computed(() => specialists.value.every(recipient => recipient.scope.trim()) && draft.value.length <= 40);
function apply(value: HumanRecipients) {
  saved.value = value;
  draft.value = value.recipients.map(recipient => ({ ...recipient }));
  emit('loaded', value.recipients.length);
}
function discard() {
  if (saved.value) apply(saved.value);
  picking.value = null;
  error.value = '';
  savedNotice.value = false;
}
async function load() {
  controller.abort();
  controller = new AbortController();
  const { signal } = controller;
  saved.value = undefined;
  draft.value = [];
  picking.value = null;
  loading.value = true;
  saving.value = false;
  error.value = '';
  savedNotice.value = false;
  try {
    const value = await humanRequestsApi.recipients(props.workspace, props.employeeId, signal);
    if (!signal.aborted) apply(value);
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : t('workforce.human.recipients.loadFailed');
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}
function remove(recipient: HumanRecipient) {
  draft.value = draft.value.filter(item => item !== recipient);
}
function clearDefault() {
  const recipient = defaultRecipient.value;
  if (!recipient) return;
  if (recipient.scope.trim()) delete recipient.is_default;
  else remove(recipient);
}
function add(candidate: SelectionCandidate) {
  const existing = draft.value.find(recipient => selectorKey(recipient.ref) === selectorKey(candidate.ref));
  if (existing) {
    existing.ref = candidate.ref;
    existing.name = candidate.display_name || candidate.ref.external_id;
  }
  if (picking.value === 'default' && (!existing || existing !== defaultRecipient.value)) {
    if (!existing && draft.value.length >= 40 && (!defaultRecipient.value || defaultRecipient.value.scope.trim())) {
      error.value = t('workforce.human.recipients.maxError');
      return;
    }
    clearDefault();
    const selected: HumanRecipient = existing ?? { ref: candidate.ref, name: candidate.display_name || candidate.ref.external_id, scope: '' };
    selected.is_default = true;
    if (!existing) draft.value.push(selected);
  } else if (picking.value === 'specialist' && !existing) {
    draft.value.push({ ref: candidate.ref, name: candidate.display_name || candidate.ref.external_id, scope: '' });
  }
  error.value = '';
  picking.value = null;
}
async function save() {
  if (!saved.value || !dirty.value || saving.value || !valid.value) return !dirty.value;
  saving.value = true;
  error.value = '';
  savedNotice.value = false;
  const { signal } = controller;
  try {
    const value = await humanRequestsApi.saveRecipients(props.workspace, props.employeeId, { version: saved.value.version, recipients: draft.value }, signal);
    if (signal.aborted) return false;
    apply(value);
    savedNotice.value = true;
    return true;
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : t('workforce.human.recipients.saveFailed');
    return false;
  } finally {
    if (!signal.aborted) saving.value = false;
  }
}
const guard = { hasUnsaved: () => dirty.value, save, discard, getLabel: () => t('workforce.human.recipients.guardLabel') };
const draftGuard = inject<{ register: (value: typeof guard) => void; unregister: (value: typeof guard) => void }>('d2DraftGuard');
draftGuard?.register(guard);
watch(() => [props.workspace, props.employeeId], load, { immediate: true });
onUnmounted(() => { controller.abort(); draftGuard?.unregister(guard); });
</script>

<template>
  <section class="form-block" :class="{ 'is-dirty-card': dirty }" aria-labelledby="workforce-human-recipients-title">
    <div class="card-edit-header">
      <h4 id="workforce-human-recipients-title" class="fb-title">{{ t('workforce.human.recipients.title') }}</h4>
      <div v-if="saved" class="card-edit-actions">
        <span v-if="dirty" class="card-dirty-pill">{{ t('workforce.common.unsaved') }}</span>
        <NButton size="tiny" :disabled="saving || draft.length >= 40" @click="picking='specialist'">{{ t('workforce.human.recipients.add') }}</NButton>
        <template v-if="dirty">
          <NButton size="tiny" :disabled="saving" @click="discard">{{ t('common.action.cancel') }}</NButton>
          <NButton size="tiny" type="primary" :disabled="!valid" :loading="saving" @click="save">{{ t('common.action.save') }}</NButton>
        </template>
      </div>
    </div>
    <p class="fb-sub">{{ t('workforce.human.recipients.desc') }}</p>
    <p v-if="savedNotice && !dirty" class="tr-receipt-msg" role="status">{{ t('workforce.human.recipients.saved') }}</p>
    <p v-if="dirty && !valid" class="field-note text-warning" role="status">{{ t('workforce.human.recipients.scopeRequired') }}</p>
    <NAlert v-if="error" type="error">
      {{ error }}
      <NButton v-if="!saved" size="tiny" @click="load">{{ t('common.action.retry') }}</NButton>
    </NAlert>
    <NSkeleton v-if="loading" text :repeat="2" />
    <p v-else-if="saved && !draft.length" class="fb-sub">{{ t('workforce.human.recipients.empty') }}</p>
    <div v-if="saved" class="default-recipient">
      <div>
        <strong>{{ t('workforce.human.recipients.defaultTitle') }}</strong>
        <p class="fb-sub">{{ t('workforce.human.recipients.defaultDesc') }}</p>
      </div>
      <NButton size="small" :disabled="saving" @click="picking='default'">{{ defaultRecipient ? t('workforce.human.recipients.changeDefault') : t('workforce.human.recipients.selectDefault') }}</NButton>
      <div v-if="defaultRecipient" class="recipient default-recipient-row">
        <strong class="recipient-name"><D2ChannelLogo :platform="defaultRecipient.ref.provider" :size="16" show-label />{{ defaultRecipient.name }}</strong>
        <NInput v-model:value="defaultRecipient.scope" :disabled="saving" maxlength="1000" :aria-label="t('workforce.human.recipients.defaultScopeAria')" :placeholder="t('workforce.human.recipients.defaultScopePlaceholder')" />
        <NButton tertiary size="small" :disabled="saving" @click="clearDefault">{{ t('workforce.human.recipients.clearDefault') }}</NButton>
      </div>
    </div>
    <div v-for="recipient in specialists" :key="selectorKey(recipient.ref)" class="recipient">
      <strong class="recipient-name"><D2ChannelLogo :platform="recipient.ref.provider" :size="16" show-label />{{ recipient.name }}</strong>
      <NInput v-model:value="recipient.scope" :disabled="saving" maxlength="1000"
        :aria-label="t('workforce.human.recipients.scopeAria', { name: recipient.name ?? '' })" :placeholder="t('workforce.human.recipients.scopePlaceholder')" />
      <NButton tertiary size="small" :disabled="saving" @click="remove(recipient)">{{ t('common.action.remove') }}</NButton>
    </div>
    <NModal :show="picking !== null" @update:show="show => { if (!show) picking = null }" preset="card" :title="picking === 'default' ? t('workforce.human.recipients.selectDefault') : t('workforce.human.recipients.selectTitle')" style="width: min(620px, 94vw)">
      <PlatformIdentityPicker v-if="picking" :workspace="workspace" :employee-id="employeeId"
        kind="people" purpose="confirmation" @pick="add" />
    </NModal>
    <div v-if="$slots.default" class="delivery-tools"><slot /></div>
  </section>
</template>

<style scoped>
@import './workforce-shared.css';
.delivery-tools { margin-top: 16px; border-top: 1px solid var(--id-border-subtle); }
.recipient { display: grid; grid-template-columns: minmax(6rem, 12rem) 1fr auto; align-items: center; gap: 12px; margin-top: 12px; }
.recipient-name { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; overflow-wrap: anywhere; }
.default-recipient { display: grid; grid-template-columns: 1fr auto; align-items: start; gap: 8px 12px; margin-top: 12px; }
.default-recipient-row { grid-column: 1 / -1; margin-top: 0; }
@media (max-width: 620px) {
  .recipient { grid-template-columns: 1fr auto; }
  .recipient :deep(.n-input) { grid-column: 1 / -1; grid-row: 2; }
}
</style>
