<script setup lang="ts">
import { copyText } from '../utils/clipboard';
import {computed, onMounted, onUnmounted, ref, watch} from 'vue';
import {NAlert, NButton, NEmpty, NForm, NFormItem, NInput, NInputNumber, NModal, NPagination, NSelect, useMessage} from 'naive-ui';
import {platformAuth} from '../api/platform';
import {workspaceSettings, type WorkspaceInvitation} from '../api/workspace-settings';
import {formatDateTime, t} from '../i18n';
const props = defineProps<{workspace: string; owner: boolean}>();
const open = defineModel<boolean>('open', {required:true});
const toast = useMessage();
const controller = new AbortController();
const signal = controller.signal;
const inviteBoxRef = ref<HTMLElement | null>(null);
const copiedLink = ref(false);
let copiedTimer: ReturnType<typeof setTimeout> | undefined;
onUnmounted(() => {
  clearTimeout(copiedTimer);
  controller.abort();
});
const mailEnabled = ref(false);
onMounted(async () => {
  try { mailEnabled.value = (await platformAuth.getConfig()).email_code_enabled === true; }
  catch { mailEnabled.value = false; }
});
const addresses = ref('');
const emails = computed(() => [...new Set(addresses.value.trim().toLowerCase().split(/[\s,;\uff0c\uff1b]+/).filter(Boolean))]);
const targeted = computed(() => mailEnabled.value && addresses.value.trim() !== '');
const validEmails = computed(() => (!targeted.value || emails.value.length > 0) && emails.value.every(e => e.length <= 254 && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e)));
const role = ref('member');
const roles = computed(() => [
  {label: t('common.role.admin'), value: 'admin'},
  {label: t('settings.shared.roleMember'), value: 'member'},
]);
const days = ref<number|null>(7);
const created = ref<WorkspaceInvitation|null>(null);
const busy = ref(false);
const modalError = ref('');
const rows = ref<WorkspaceInvitation[]>([]);
const page = ref(1), total = ref(0);
const listError = ref(''), loading = ref(false);
const retryTarget = ref<WorkspaceInvitation|null>(null);
const sharedRevoke = ref<WorkspaceInvitation|null>(null);
const delivery = computed<Record<string,string>>(() => ({
  pending: t('settings.invitations.delivery.pending'),
  sending: t('settings.invitations.delivery.sending'),
  sent: t('settings.invitations.delivery.sent'),
  failed: t('settings.invitations.delivery.failed'),
  unknown: t('settings.invitations.delivery.unknown'),
  cancelled: t('settings.invitations.delivery.cancelled'),
  not_applicable: t('settings.invitations.delivery.notApplicable'),
}));
const status = computed<Record<string,string>>(() => ({
  pending: t('settings.invitations.status.pending'),
  valid: t('settings.invitations.status.pending'),
  revoked: t('settings.invitations.status.revoked'),
  expired: t('settings.invitations.status.expired'),
  accepted: t('settings.invitations.status.accepted'),
}));
const statusClass = (value: string) => {
  if (value === 'accepted') return 'success';
  if (value === 'pending' || value === 'valid') return 'info';
  if (value === 'revoked') return 'error';
  return 'muted';
};
const deliveryClass = (item: WorkspaceInvitation) => {
  if (item.kind === 'link') return 'muted';
  if (item.delivery_status === 'sent') return 'success';
  if (item.delivery_status === 'pending' || item.delivery_status === 'sending') return 'warning';
  if (item.delivery_status === 'failed' || item.delivery_status === 'unknown') return 'error';
  return 'muted';
};
const errorText = (e: unknown) => e instanceof Error ? e.message : t('settings.invitations.requestFailed');
const canAct = (i: WorkspaceInvitation) => ['valid','pending'].includes(i.status) && (props.owner || i.role === 'member');
watch(open, value => {
  if (!value) return;
  addresses.value = ''; role.value = 'member'; days.value = 7; created.value = null; modalError.value = ''; copiedLink.value = false;
});
let request = 0;
async function load() {
  const seq = ++request;
  listError.value = ''; loading.value = true;
  try {
    const result = await workspaceSettings.invitations(props.workspace, page.value, signal);
    if (seq === request && !signal.aborted) { rows.value = result.items; total.value = result.total; }
  } catch (e) { if (seq === request && !signal.aborted) listError.value = errorText(e); }
  finally { if (seq === request) loading.value = false; }
}
watch(page, load, {immediate:true});
const valid = computed(() => validEmails.value && days.value !== null && Number.isInteger(days.value) && days.value >= 1 && days.value <= 180);
async function generate() {
  if (!valid.value || busy.value || created.value) return;
  busy.value = true; modalError.value = '';
  try {
    created.value = await workspaceSettings.invite(props.workspace, {
      kind: targeted.value ? 'email' : 'link', role: targeted.value && props.owner ? role.value : 'member',
      expires_in_days: days.value!, ...(targeted.value ? {emails: emails.value} : {})
    }, signal);
    if (page.value === 1) await load(); else page.value = 1;
  } catch (e) { if (!signal.aborted) modalError.value = errorText(e); }
  finally { busy.value = false; }
}
function selectInviteInput() {
  const inputEl = inviteBoxRef.value?.querySelector('input') ?? null;
  if (!inputEl) return;
  inputEl.focus({ preventScroll: true });
  inputEl.select();
  inputEl.setSelectionRange?.(0, inputEl.value.length);
}
async function copy() {
  const link = created.value?.link || '';
  if (!link) return;
  const inputEl = inviteBoxRef.value?.querySelector('input') ?? null;
  try {
    await copyText(link, inputEl);
    copiedLink.value = true;
    clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => { copiedLink.value = false; }, 2400);
    toast.success(t('settings.invitations.linkCopied'));
  } catch {
    selectInviteInput();
    toast.warning(t('settings.invitations.copyManual'));
  }
}
async function update(i: WorkspaceInvitation, action: 'retry'|'revoke') {
  if (busy.value) return;
  busy.value = true;
  try {
    if (action === 'retry') await workspaceSettings.retry(props.workspace, i.id, i.delivery_status === 'unknown', signal);
    else await workspaceSettings.revoke(props.workspace, i.id, signal);
    retryTarget.value = null; sharedRevoke.value = null;
    toast.success(action === 'retry' ? t('settings.invitations.retrySubmitted') : t('settings.invitations.revokedToast'));
    await load();
  } catch (e) { if (!signal.aborted) toast.error(errorText(e)); }
  finally { busy.value = false; }
}
</script>
<template>
  <div class="panel-top-actions">
    <div class="panel-top-copy">
      <strong>{{ t('settings.invitations.title') }}</strong>
      <span class="sub-desc">{{ t('settings.invitations.desc') }}</span>
    </div>
    <NButton size="small" secondary :loading="loading" @click="load">{{ t('settings.invitations.refreshStatus') }}</NButton>
  </div>
  <NAlert v-if="listError" type="error">{{ listError }} <NButton text @click="load">{{ t('common.action.retry') }}</NButton></NAlert>
  <div class="members-table-card">
    <table class="custom-d2-table">
      <thead><tr><th>{{ t('settings.invitations.colTarget') }}</th><th>{{ t('settings.shared.colWorkspaceRole') }}</th><th>{{ t('settings.invitations.colStatus') }}</th><th>{{ t('settings.invitations.colExpiresAt') }}</th><th>{{ t('settings.invitations.colEmailStatus') }}</th><th class="col-actions">{{ t('settings.shared.colActions') }}</th></tr></thead>
      <tbody>
        <tr v-if="!rows.length && !listError"><td colspan="6" style="padding: 32px 0;"><NEmpty :description="loading ? t('settings.invitations.loading') : t('settings.invitations.empty')" /></td></tr>
        <tr v-for="i in rows" :key="i.id">
          <td>
            <div class="invite-target-cell">
              <code v-if="i.email" class="mono-text">{{ i.email }}</code>
              <span v-else class="neutral-pill">{{ t('settings.invitations.kindLink') }}</span>
              <span v-if="i.email" class="neutral-pill">{{ t('settings.invitations.kindEmail') }}</span>
            </div>
          </td>
          <td>
            <span class="role-badge" :class="i.role === 'admin' ? 'role-badge--admin' : 'role-badge--member'">
              {{ i.role === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember') }}
            </span>
          </td>
          <td>
            <span class="status-pill" :class="'status-pill--' + statusClass(i.status)">
              <span class="status-dot" :class="'dot--' + statusClass(i.status)"></span>
              <span>{{ status[i.status] || i.status }}</span>
            </span>
          </td>
          <td><span class="mono-text tabular-num muted-text">{{ formatDateTime(i.expires_at, undefined, i.expires_at) }}</span></td>
          <td>
            <div class="delivery-cell">
              <span class="status-pill" :class="'status-pill--' + deliveryClass(i)">
                <span class="status-dot" :class="'dot--' + deliveryClass(i)"></span>
                <span>{{ i.kind === 'link' ? t('settings.invitations.delivery.noEmail') : delivery[i.delivery_status] || i.delivery_status }}</span>
              </span>
              <small v-if="i.kind === 'email' && !mailEnabled" class="muted-text">{{ t('settings.invitations.mailDisabledTag') }}</small>
            </div>
          </td>
          <td class="col-actions">
            <div class="table-action-btns">
              <NButton v-if="mailEnabled && canAct(i) && ['unknown','failed'].includes(i.delivery_status)" size="tiny" secondary :disabled="busy" @click="retryTarget = i">{{ t('settings.invitations.retrySend') }}</NButton>
              <NButton v-if="canAct(i)" size="tiny" type="error" quaternary :disabled="busy" @click="i.shared ? sharedRevoke = i : update(i,'revoke')">{{ t('settings.invitations.revoke') }}</NButton>
              <span v-if="!canAct(i)" class="muted-text">-</span>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
  <NPagination v-if="total > 20" v-model:page="page" :item-count="total" :page-size="20" />
  <NModal :show="open" @update:show="v => { if (!busy) open = v }" preset="card" :title="t('settings.invitations.modalTitle')" style="width:min(520px,94vw)">
    <NForm label-placement="top">
      <NFormItem v-if="mailEnabled" :label="t('settings.invitations.emailsLabel')">
        <NInput v-model:value="addresses" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" :disabled="busy || !!created" :placeholder="t('settings.invitations.emailsPlaceholder')" />
      </NFormItem>
      <div class="scope-notice-strip scope-notice-strip--subtle" style="margin-bottom: 14px;">
        <p class="notice-text">{{ targeted ? t('settings.invitations.targetedHint') : t('settings.invitations.linkHint') }}</p>
      </div>
      <NFormItem v-if="targeted && owner" :label="t('settings.invitations.roleLabel')"><NSelect v-model:value="role" :options="roles" :disabled="busy || !!created" /></NFormItem>
      <NFormItem :label="t('settings.invitations.expiresLabel')"><NInputNumber v-model:value="days" :min="1" :max="180" :precision="0" :disabled="busy || !!created" style="width: 100%;" /></NFormItem>
      <NAlert v-if="!validEmails" type="warning">{{ t('settings.invitations.invalidEmails') }}</NAlert>
      <NAlert v-if="modalError" type="error">{{ modalError }}</NAlert>
      <div v-if="created" ref="inviteBoxRef" class="invite-link-box">
        <p>{{ created.kind === 'email' ? t('settings.invitations.createdEmailHint') : t('settings.invitations.createdLinkHint') }}</p>
        <div class="inline-input-copy">
          <NInput :value="created.link || ''" readonly @click="selectInviteInput" />
          <NButton size="small" type="primary" secondary @click="copy">{{ copiedLink ? t('common.action.copied') : t('settings.invitations.copyLink') }}</NButton>
        </div>
      </div>
    </NForm>
    <template #footer>
      <div class="modal-footer-actions">
        <NButton :disabled="busy" @click="open = false">{{ t('common.action.close') }}</NButton>
        <NButton v-if="!created" type="primary" :disabled="!valid" :loading="busy" @click="generate">{{ t('settings.invitations.generateLink') }}</NButton>
      </div>
    </template>
  </NModal>
  <NModal :show="!!retryTarget" @update:show="v => {if (!v && !busy) retryTarget = null}" preset="card" :title="t('settings.invitations.retryModalTitle')" style="width:min(460px,94vw)">
    <div class="modal-body-stack">
      <div class="scope-notice-strip scope-notice-strip--subtle">
        <code class="mono-text">{{ retryTarget?.email }}</code>
      </div>
      <p class="modal-body-copy">{{ retryTarget?.delivery_status === 'unknown' ? t('settings.invitations.retryUnknownWarn') : t('settings.invitations.retryConfirmCopy') }}</p>
    </div>
    <template #footer>
      <div class="modal-footer-actions">
        <NButton :disabled="busy" @click="retryTarget = null">{{ t('common.action.cancel') }}</NButton>
        <NButton type="primary" :loading="busy" @click="retryTarget && update(retryTarget,'retry')">{{ t('settings.invitations.confirmRetry') }}</NButton>
      </div>
    </template>
  </NModal>
  <NModal :show="!!sharedRevoke" @update:show="v => {if (!v && !busy) sharedRevoke = null}" preset="card" :title="t('settings.invitations.revokeSharedTitle')" style="width:min(460px,94vw)">
    <div class="modal-body-stack">
      <p class="modal-body-copy">{{ t('settings.invitations.revokeSharedCopy') }}</p>
    </div>
    <template #footer>
      <div class="modal-footer-actions">
        <NButton :disabled="busy" @click="sharedRevoke = null">{{ t('common.action.cancel') }}</NButton>
        <NButton type="error" :loading="busy" @click="sharedRevoke && update(sharedRevoke,'revoke')">{{ t('settings.invitations.revokeSharedTitle') }}</NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.invite-target-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.delivery-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
@media (max-width: 760px) {
  .custom-d2-table {
    min-width: 680px;
  }
}
</style>

<style scoped src="./workspace-settings-shared.css"></style>
