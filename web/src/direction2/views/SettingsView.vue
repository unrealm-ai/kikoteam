<script setup lang="ts">
import D2PageHeader from '../components/D2PageHeader.vue';
import { copyText } from '../utils/clipboard';
import { ref, computed, watch, inject, markRaw, onMounted, onUnmounted } from 'vue';
import {
  NTabs, NTabPane, NButton, NInput,
  NPagination, NModal, NAlert, NForm, NFormItem, NSelect, NEmpty, NSkeleton, useMessage
} from 'naive-ui';
import { settingsApi } from '../api';
import { D2ApiError } from '../api/client';
import WorkspaceInvitations from '../components/WorkspaceInvitations.vue';
import {workspaceSettings, memberFromWire} from '../api/workspace-settings';
import {realPlatform, type WorkspaceWire} from '../api/platform';
import type {UserProfile} from '../types';
import type { WorkspaceMember } from '../types';
import { t } from '../i18n';

const props = defineProps<{
  initialTab?: string | undefined;
  workspaceId: string;
  user: UserProfile | null;
}>();

type SettingsTab = 'workspace' | 'members';
const emit = defineEmits<{
  (e: 'open-workspace-mcp'): void;
  (e: 'renamed', ws: WorkspaceWire): void;
  (e: 'tab-changed', tab: SettingsTab): void;
}>();
const workspace = ref<WorkspaceWire|null>(null);
const owner = computed(() => workspace.value?.role === 'owner');
const canManage = computed(() => !realPlatform || owner.value || workspace.value?.role === 'admin');
const controller = new AbortController();
const signal = controller.signal;
const message = useMessage();
function visibleTab(tab: string | number | undefined): SettingsTab {
  return tab === 'members' ? 'members' : 'workspace';
}
const activeTab = ref<SettingsTab>(visibleTab(props.initialTab));
watch(() => props.initialTab, tab => { activeTab.value = visibleTab(tab); });
function selectTab(tab: string | number) {
  const next = visibleTab(tab);
  activeTab.value = next;
  emit('tab-changed', next);
}

// 1. 工作区设置状态
const wsName = ref('');
const wsDesc = ref('');
const isSavingSettings = ref(false);

// 2. 成员与权限状态
type MemberRow = WorkspaceMember & {version?: number};
const members = ref<MemberRow[]>([]);
const memberPage = ref(1);
const memberTotal = ref(0);
const memberError = ref('');
const memberLoading = ref(false);
const memberOptions = computed(() => [
  { label: t('common.role.admin'), value: 'admin' },
  { label: t('settings.shared.roleMember'), value: 'member' },
]);
const statusOptions = computed(() => [
  { label: t('common.action.enable'), value: 'active' },
  { label: t('common.action.disable'), value: 'disabled' },
]);
const mockInviteRoleOptions = computed(() => [
  { label: t('settings.workspace.mockInviteRoleAdmin'), value: 'admin' },
  { label: t('settings.workspace.mockInviteRoleMember'), value: 'member' },
]);
const canEdit = (m: MemberRow) => m.role !== 'owner' && (!realPlatform || (canManage.value && m.id !== props.user?.id && (owner.value || m.role === 'member')));
let memberRequest = 0;
async function loadMembers() {
  const seq = ++memberRequest;
  memberError.value = ''; memberLoading.value = true;
  try {
    const result = await workspaceSettings.members(props.workspaceId, memberPage.value, signal);
    if (seq !== memberRequest || signal.aborted) return;
    members.value = result.items.map(memberFromWire);
    memberTotal.value = result.total;
  } catch (e) {
    if (seq === memberRequest && !signal.aborted) memberError.value = e instanceof Error ? e.message : t('settings.workspace.loadMembersFailed');
  } finally { if (seq === memberRequest) memberLoading.value = false; }
}
watch([activeTab, workspace, memberPage], () => {
  if (realPlatform && workspace.value && activeTab.value === 'members') void loadMembers();
});
const showInviteModal = ref(false);
const inviteEmail = ref('');
const inviteRole = ref<'admin' | 'member'>('member');
const generatedInviteLink = ref('');

// 加载、错误与局部异步提交状态
const isLoading = ref(true);
const hasLoadedOnce = ref(false);
const loadError = ref('');

async function loadAllSettingsData() {
  isLoading.value = true;
  loadError.value = '';
  try {
    if (realPlatform) {
      const info = await workspaceSettings.get(props.workspaceId, signal);
      if (signal.aborted) return;
      workspace.value = info;
      resetFields();
      hasLoadedOnce.value = true;
      return;
    }
    const [settings, memberList] = await Promise.all([
      settingsApi.getSettings(),
      settingsApi.listMembers()
    ]);
    wsName.value = settings.name;
    wsDesc.value = settings.desc;
    members.value = memberList;
    hasLoadedOnce.value = true;
  } catch (err) {
    if (signal.aborted) return;
    const msg = err instanceof Error ? err.message : t('settings.workspace.loadFailed');
    loadError.value = msg;
    message.error(msg);
  } finally {
    isLoading.value = false;
  }
}

onMounted(loadAllSettingsData);
onUnmounted(() => controller.abort());

const dirty = computed(() => !!workspace.value && (wsName.value.trim() !== workspace.value.name || wsDesc.value !== (workspace.value.description || '')));
const validFields = computed(() => !!wsName.value.trim() && [...wsName.value.trim()].length <= 100 && [...wsDesc.value].length <= 2000);
const conflict = ref(false);
function resetFields() {
  wsName.value = workspace.value?.name || '';
  wsDesc.value = workspace.value?.description || '';
  conflict.value = false;
}
async function refreshConflict() {
  try { workspace.value = await workspaceSettings.get(props.workspaceId, signal); conflict.value = true; }
  catch (e) { if (!signal.aborted) message.error(e instanceof Error ? e.message : t('settings.workspace.loadLatestFailed')); }
}
async function saveWorkspaceSettings() {
  if (isSavingSettings.value || (realPlatform && (!workspace.value || !validFields.value || !canManage.value))) return false;
  isSavingSettings.value = true;
  try {
    if (realPlatform && workspace.value) {
      const result = await workspaceSettings.save(props.workspaceId, wsName.value.trim(), wsDesc.value, workspace.value.version, signal);
      if (signal.aborted) return false;
      workspace.value = result;
      resetFields();
      emit('renamed',result);
      message.success(t('settings.workspace.saved'));
      return true;
    }
    await settingsApi.saveSettings({name: wsName.value, desc: wsDesc.value});
    message.success(t('settings.workspace.saved'));
    return true;
  } catch (err) {
    if (signal.aborted) return false;
    if (err instanceof D2ApiError && err.status === 409) await refreshConflict();
    message.error(err instanceof Error ? err.message : t('settings.workspace.saveFailed'));
    return false;
  } finally {
    isSavingSettings.value = false;
  }
}

const draft = markRaw({
  hasUnsaved: () => dirty.value,
  getLabel: () => t('settings.workspace.tabWorkspace'),
  save: () => saveWorkspaceSettings(),
  discard: () => resetFields(),
});
const guard = inject<{register:(value:typeof draft)=>void;unregister:(value:typeof draft)=>void}>('d2DraftGuard');
if (realPlatform) guard?.register(draft);
onUnmounted(() => { if (realPlatform) guard?.unregister(draft); });

function openInviteModal() {
  inviteEmail.value = '';
  inviteRole.value = 'member';
  generatedInviteLink.value = '';
  showInviteModal.value = true;
}

const isGeneratingInvite = ref(false);

async function generateInviteLink() {
  const email = inviteEmail.value.trim();
  if (!email || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
    message.warning(t('settings.workspace.invalidEmail'));
    return;
  }
  isGeneratingInvite.value = true;
  try {
    const res = await settingsApi.inviteMember({
      email,
      role: inviteRole.value
    });
    generatedInviteLink.value = res.inviteLink;
    members.value.push(res.member);
    message.success(t('settings.workspace.inviteLinkGenerated'));
  } catch (err) {
    message.error(err instanceof Error ? err.message : t('settings.workspace.inviteGenerateFailed'));
  } finally {
    isGeneratingInvite.value = false;
  }
}

async function copyWorkspaceId() {
  try {
    await copyText(props.workspaceId);
    message.success(t('settings.workspace.idCopied'));
  } catch {
    message.error(t('settings.workspace.idCopyFailed'));
  }
}

async function copyInviteLink() {
  try {
    await copyText(generatedInviteLink.value);
    message.success(t('settings.workspace.inviteLinkCopied'));
  } catch {
    message.error(t('settings.workspace.inviteLinkCopyFailed'));
  }
}

const showMemberConfirmModal = ref(false);
const isUpdatingMember = ref(false);
const pendingMemberAction = ref<{
  kind: 'status' | 'role';
  member: MemberRow;
  nextStatus: 'active' | 'disabled';
  nextRole: 'owner' | 'admin' | 'member';
} | null>(null);

function toggleMemberStatus(m: MemberRow) {
  const nextStatus = m.status === 'active' ? 'disabled' : 'active';
  pendingMemberAction.value = {
    kind: 'status',
    member: m,
    nextRole: m.role, nextStatus
  };
  showMemberConfirmModal.value = true;
}

function onRoleChange(m: MemberRow, newRole: 'owner' | 'admin' | 'member') {
  if (m.role === newRole) return;
  pendingMemberAction.value = {
    kind: 'role',
    member: m,
    nextStatus: m.status, nextRole: newRole
  };
  showMemberConfirmModal.value = true;
}

async function confirmMemberAction() {
  const act = pendingMemberAction.value;
  if (!act || isUpdatingMember.value) return;
  isUpdatingMember.value = true;
  try {
    if (realPlatform) {
      if (!canEdit(act.member) || act.member.version === undefined) return;
      if (act.nextRole === act.member.role && act.nextStatus === act.member.status) return;
      const changes = {
        version:act.member.version,
        ...(act.nextRole && act.nextRole !== act.member.role ? {role:act.nextRole} : {}),
        ...(act.nextStatus && act.nextStatus !== act.member.status ? {status:act.nextStatus} : {})
      };
      const updated = await workspaceSettings.member(props.workspaceId, act.member.id, changes, signal);
      if (signal.aborted) return;
      members.value = members.value.map(row => row.id === updated.id ? memberFromWire(updated) : row);
      message.success(t('settings.workspace.memberSaved'));
    } else if (act.kind === 'status' && act.nextStatus) {
      const updated = await settingsApi.updateMember(act.member.id, { status: act.nextStatus });
      act.member.status = updated.status;
      message.info(act.member.status === 'active'
        ? t('settings.workspace.memberRestored', { name: act.member.name })
        : t('settings.workspace.memberDisabled', { name: act.member.name }));
    } else if (act.kind === 'role' && act.nextRole) {
      const updated = await settingsApi.updateMember(act.member.id, { role: act.nextRole });
      act.member.role = updated.role;
      message.success(t('settings.workspace.memberRoleUpdated', {
        name: act.member.name,
        role: act.nextRole === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember'),
      }));
    }
    showMemberConfirmModal.value = false;
    pendingMemberAction.value = null;
  } catch (err) {
    if (signal.aborted) return;
    if (realPlatform && err instanceof D2ApiError && err.status === 409) {
      showMemberConfirmModal.value = false;
      await loadMembers();
    }
    message.error(err instanceof Error ? err.message : t('settings.workspace.memberUpdateFailed'));
  } finally {
    isUpdatingMember.value = false;
  }
}

</script>

<template>
  <div class="d2-settings">
    <D2PageHeader :title="t('settings.workspace.pageTitle')">
      <template #actions>
      <div class="settings-context-pills">
        <template v-if="workspace">
          <span
            class="role-badge"
            :class="owner ? 'role-badge--owner' : workspace.role === 'admin' ? 'role-badge--admin' : 'role-badge--member'"
          >
            {{ owner ? t('common.role.owner') : workspace.role === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember') }}
          </span>
          <span class="mono-pill tabular-num">{{ t('settings.shared.versionVLabel', { version: workspace.version }) }}</span>
        </template>
      </div>
      </template>
    </D2PageHeader>

    <!-- Initial loading skeleton -->
    <div v-if="isLoading && !hasLoadedOnce" class="settings-skeleton">
      <div class="sk-card">
        <NSkeleton text style="width: 160px; height: 18px;" />
        <div class="sk-grid-2">
          <NSkeleton style="height: 36px; border-radius: 6px;" />
          <NSkeleton style="height: 36px; border-radius: 6px;" />
        </div>
        <NSkeleton style="height: 36px; border-radius: 6px;" />
      </div>
      <div class="sk-card">
        <NSkeleton text style="width: 240px; height: 18px;" />
        <NSkeleton v-for="n in 3" :key="'set-sk-' + n" style="height: 52px; border-radius: 6px;" />
      </div>
    </div>

    <!-- Initial load failure recovery card -->
    <div v-else-if="!hasLoadedOnce && loadError" class="settings-error-card">
      <div class="err-copy">
        <strong>{{ t('settings.workspace.loadErrorTitle') }}</strong>
        <span>{{ loadError }}</span>
      </div>
      <NButton size="small" type="primary" @click="loadAllSettingsData">{{ t('common.action.retry') }}</NButton>
    </div>

    <!-- Main settings tabs -->
    <NTabs v-else :value="activeTab" @update:value="selectTab" type="line" class="settings-main-tabs">
      <!-- 1. Workspace settings -->
      <NTabPane name="workspace" :tab="t('settings.workspace.tabWorkspace')">
        <div class="tab-panel-body">
          <div v-if="loadError" class="stale-banner">
            <span>{{ t('settings.workspace.staleBanner', { error: loadError }) }}</span>
            <NButton size="tiny" secondary @click="loadAllSettingsData">{{ t('settings.workspace.retryRefresh') }}</NButton>
          </div>

          <section class="settings-card">
            <div class="card-head">
              <h3 class="card-title">{{ t('settings.workspace.basicInfo') }}</h3>
              <span v-if="!canManage" class="card-meta">{{ t('settings.workspace.readOnlyHint') }}</span>
              <span v-else-if="workspace" class="mono-pill tabular-num">{{ t('settings.shared.versionVLabel', { version: workspace.version }) }}</span>
            </div>
            <div class="form-grid">
              <div class="field-item">
                <label>{{ t('settings.workspace.nameLabel') }}</label>
                <NInput v-model:value="wsName" :disabled="!canManage || isSavingSettings" :placeholder="t('settings.workspace.namePlaceholder')" />
              </div>
              <div class="field-item">
                <label>{{ t('settings.workspace.idLabel') }}</label>
                <div class="inline-input-copy">
                  <NInput :value="workspaceId" disabled class="mono-input" />
                  <NButton size="small" secondary @click="copyWorkspaceId">{{ t('settings.workspace.copyId') }}</NButton>
                </div>
              </div>
              <div class="field-item full-width">
                <label>{{ t('settings.workspace.descLabel') }}</label>
                <NInput v-model:value="wsDesc" :type="realPlatform ? 'textarea' : 'text'" :autosize="{minRows:2,maxRows:8}" :disabled="!canManage || isSavingSettings" :placeholder="t('settings.workspace.descPlaceholder')" />
              </div>
            </div>
          </section>

          <section v-if="realPlatform" class="settings-card">
            <div class="card-head"><div><h3 class="card-title">{{ t('settings.workspace.mcpTitle') }}</h3><p>{{ t('settings.workspace.mcpDesc') }}</p></div><NButton secondary @click="emit('open-workspace-mcp')">{{ t('settings.workspace.mcpAction') }}</NButton></div>
          </section>

          <NAlert v-if="realPlatform && canManage && !validFields" type="warning">{{ t('settings.workspace.validationHint') }}</NAlert>
          <NAlert v-if="conflict" type="warning" :title="t('settings.workspace.conflictTitle')">
            <p>{{ t('settings.workspace.conflictServerName', { name: workspace?.name ?? '' }) }}</p><p class="conflict-description">{{ t('settings.workspace.conflictServerDesc', { desc: workspace?.description || t('settings.workspace.emptyValue') }) }}</p>
            <NButton size="small" @click="resetFields">{{ t('settings.workspace.useServerVersion') }}</NButton>
          </NAlert>
          <div v-if="canManage" class="workspace-save-bar">
            <div class="ws-save-info">
              <template v-if="realPlatform">
                <div class="ws-save-status">
                  <span class="status-dot" :class="dirty ? 'dot--warning' : 'dot--success'"></span>
                  <strong>{{ dirty ? t('settings.workspace.statusDirty') : t('settings.workspace.statusSynced') }}</strong>
                </div>
                <span>{{ dirty ? t('settings.workspace.statusDirtyHint') : t('settings.workspace.statusSyncedHint') }}</span>
              </template>
              <template v-else>
                <strong>{{ t('settings.workspace.mockSaveTitle') }}</strong>
                <span>{{ t('settings.workspace.mockSaveHint') }}</span>
              </template>
            </div>
            <div class="ws-save-actions">
              <NButton v-if="realPlatform && dirty" size="small" secondary :disabled="isSavingSettings" @click="resetFields">{{ t('common.confirm.discard') }}</NButton>
              <NButton type="primary" size="small" :disabled="realPlatform && (!dirty || !validFields)" :loading="isSavingSettings" @click="saveWorkspaceSettings">
                {{ conflict ? t('settings.workspace.confirmOverwriteSave') : t('settings.workspace.saveSettings') }}
              </NButton>
            </div>
          </div>
        </div>
      </NTabPane>

      <!-- 2. Team members & permissions -->
      <NTabPane name="members" :tab="t('settings.workspace.tabMembers')">
        <div class="tab-panel-body">
          <div class="scope-notice-strip">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="notice-icon" aria-hidden="true">
              <circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>
            </svg>
            <p class="notice-text">
              {{ t('settings.workspace.membersScopeNotice') }}
            </p>
          </div>

          <div class="panel-top-actions">
            <div class="panel-top-copy">
              <strong>{{ t('settings.workspace.membersListTitle') }}</strong>
              <span class="sub-desc">{{ t('settings.workspace.membersListDesc') }}</span>
            </div>
            <NButton v-if="canManage" type="primary" size="small" @click="openInviteModal">{{ t('settings.workspace.inviteMember') }}</NButton>
          </div>

          <NAlert v-if="memberError" type="error">{{ memberError }} <NButton text @click="loadMembers">{{ t('common.action.retry') }}</NButton></NAlert>
          <div class="members-table-card">
            <table class="custom-d2-table">
              <thead>
                <tr>
                  <th>{{ t('common.role.member') }}</th>
                  <th>{{ t('settings.workspace.colEmail') }}</th>
                  <th>{{ t('settings.shared.colWorkspaceRole') }}</th>
                  <th>{{ t('settings.workspace.colStatus') }}</th>
                  <th>{{ t('settings.workspace.colJoinedAt') }}</th>
                  <th class="col-actions">{{ t('settings.shared.colActions') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="members.length === 0 && !memberError">
                  <td colspan="6" style="padding: 32px 0;">
                    <NEmpty :description="memberLoading ? t('settings.workspace.membersLoading') : t('settings.workspace.membersEmpty')" />
                  </td>
                </tr>
                <tr v-for="m in members" :key="m.id" :class="{ disabled: m.status === 'disabled' }">
                  <td>
                    <div class="member-cell">
                      <span class="member-avatar" aria-hidden="true">{{ (m.name || m.email || '?').slice(0, 1) }}</span>
                      <span class="member-name" :title="m.name">{{ m.name }}</span>
                      <span v-if="m.id === props.user?.id" class="self-tag">{{ t('settings.workspace.selfTag') }}</span>
                    </div>
                  </td>
                  <td><code class="mono-text" :title="m.email">{{ m.email }}</code></td>
                  <td>
                    <span v-if="m.role === 'owner'" class="role-badge role-badge--owner">
                      {{ t('common.role.owner') }}
                    </span>
                    <span
                      v-else-if="realPlatform && (!owner || !canEdit(m))"
                      class="role-badge"
                      :class="m.role === 'admin' ? 'role-badge--admin' : 'role-badge--member'"
                    >
                      {{ m.role === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember') }}
                    </span>
                    <div v-else class="role-select-wrap">
                      <NSelect
                        :value="m.role"
                        size="small"
                        :options="memberOptions"
                        @update:value="(v: any) => onRoleChange(m, v)"
                      />
                    </div>
                  </td>
                  <td>
                    <span class="status-pill" :class="m.status === 'active' ? 'status-pill--success' : 'status-pill--muted'">
                      <span class="status-dot" :class="m.status === 'active' ? 'dot--success' : 'dot--muted'"></span>
                      <span>{{ m.status === 'active' ? t('settings.workspace.statusActive') : t('settings.workspace.statusDisabled') }}</span>
                    </span>
                  </td>
                  <td><span class="mono-text tabular-num muted-text">{{ m.joinedAt }}</span></td>
                  <td class="col-actions">
                    <div class="table-action-btns">
                      <NButton
                        v-if="canEdit(m)"
                        size="small"
                        :type="m.status === 'active' ? 'error' : 'primary'"
                        quaternary
                        @click="toggleMemberStatus(m)"
                      >
                        {{ m.status === 'active' ? t('settings.workspace.disableMember') : t('settings.workspace.restoreMember') }}
                      </NButton>
                      <span v-else class="muted-text">-</span>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <NPagination v-if="memberTotal > 20" v-model:page="memberPage" :page-size="20" :item-count="memberTotal" />
          <WorkspaceInvitations v-if="realPlatform && canManage" v-model:open="showInviteModal" :workspace="workspaceId" :owner="owner" />
        </div>
      </NTabPane>
    </NTabs>

    <!-- Mock invite member modal -->
    <NModal v-if="!realPlatform" v-model:show="showInviteModal" preset="card" :title="t('settings.invitations.modalTitle')" style="width: min(520px, 94vw);">
      <NForm label-placement="top">
        <NFormItem :label="t('settings.workspace.mockInviteEmailLabel')">
          <NInput v-model:value="inviteEmail" placeholder="colleague@example.com" />
        </NFormItem>
        <NFormItem :label="t('settings.invitations.roleLabel')">
          <NSelect
            v-model:value="inviteRole"
            :options="mockInviteRoleOptions"
          />
        </NFormItem>

        <div v-if="generatedInviteLink" class="invite-link-box">
          <span class="il-label">{{ t('settings.workspace.mockInviteLinkLabel') }}</span>
          <code class="il-code">{{ generatedInviteLink }}</code>
          <div style="display: flex; justify-content: flex-end;">
            <NButton size="tiny" type="primary" secondary @click="copyInviteLink">{{ t('settings.invitations.copyLink') }}</NButton>
          </div>
        </div>
      </NForm>
      <template #footer>
        <div class="modal-footer-actions">
          <NButton @click="showInviteModal = false">{{ t('common.action.close') }}</NButton>
          <NButton type="primary" :loading="isGeneratingInvite" @click="generateInviteLink">{{ t('settings.invitations.generateLink') }}</NButton>
        </div>
      </template>
    </NModal>

    <!-- Member role / status change confirmation modal -->
    <NModal
      v-model:show="showMemberConfirmModal"
      preset="card"
      :title="realPlatform ? t('settings.workspace.confirmEditTitle') : pendingMemberAction?.kind === 'status' ? (pendingMemberAction.nextStatus === 'disabled' ? t('settings.workspace.confirmDisableTitle') : t('settings.workspace.confirmRestoreTitle')) : t('settings.workspace.confirmRoleTitle')"
      style="width: min(460px, 94vw);"
    >
      <div v-if="pendingMemberAction" class="modal-body-stack">
        <template v-if="realPlatform">
          <div class="member-confirm-summary">
            <span class="member-avatar" aria-hidden="true">{{ (pendingMemberAction.member.name || pendingMemberAction.member.email || '?').slice(0, 1) }}</span>
            <div class="member-confirm-meta">
              <strong>{{ pendingMemberAction.member.name }}</strong>
              <span class="mono-text">{{ pendingMemberAction.member.email }}</span>
            </div>
            <span class="role-badge" :class="pendingMemberAction.member.role === 'admin' ? 'role-badge--admin' : 'role-badge--member'">
              {{ pendingMemberAction.member.role === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember') }}
            </span>
          </div>
          <NForm label-placement="top">
            <NFormItem v-if="owner" :label="t('settings.shared.colWorkspaceRole')"><NSelect :virtual-scroll="false" v-model:value="pendingMemberAction.nextRole" :options="memberOptions" :disabled="isUpdatingMember" /></NFormItem>
            <NFormItem :label="t('settings.workspace.colStatus')"><NSelect v-model:value="pendingMemberAction.nextStatus" :options="statusOptions" :disabled="isUpdatingMember" /></NFormItem>
          </NForm>
          <NAlert v-if="pendingMemberAction.nextStatus === 'disabled'" type="warning" :show-icon="true">
            {{ t('settings.workspace.disableWarn') }}
          </NAlert>
          <NAlert v-else type="info" :show-icon="true">
            {{ pendingMemberAction.nextRole === 'admin' ? t('settings.workspace.adminRoleInfo') : t('settings.workspace.memberRoleInfo') }}
          </NAlert>
        </template>
        <p v-else class="modal-body-copy">
          <template v-if="pendingMemberAction.kind === 'status'">
            {{ pendingMemberAction.nextStatus === 'disabled'
              ? t('settings.workspace.confirmDisableCopy', { name: pendingMemberAction.member.name, email: pendingMemberAction.member.email })
              : t('settings.workspace.confirmRestoreCopy', { name: pendingMemberAction.member.name, email: pendingMemberAction.member.email }) }}
          </template>
          <template v-else>
            {{ t('settings.workspace.confirmRoleCopy', {
              name: pendingMemberAction.member.name,
              role: pendingMemberAction.nextRole === 'admin' ? t('common.role.admin') : t('settings.shared.roleMember'),
            }) }}
          </template>
        </p>
        <NAlert v-if="!realPlatform"
          :type="pendingMemberAction.kind === 'status' && pendingMemberAction.nextStatus === 'disabled' ? 'warning' : 'info'"
          :show-icon="true"
        >
          <template v-if="pendingMemberAction.kind === 'status' && pendingMemberAction.nextStatus === 'disabled'">
            {{ t('settings.workspace.mockDisableWarn') }}
          </template>
          <template v-else-if="pendingMemberAction.kind === 'status'">
            {{ t('settings.workspace.mockRestoreInfo') }}
          </template>
          <template v-else>
            {{ pendingMemberAction.nextRole === 'admin' ? t('settings.workspace.mockAdminRoleInfo') : t('settings.workspace.mockMemberRoleInfo') }}
          </template>
        </NAlert>
      </div>
      <template #footer>
        <div class="modal-footer-actions">
          <NButton @click="showMemberConfirmModal = false">{{ t('common.action.cancel') }}</NButton>
          <NButton
            :type="pendingMemberAction?.kind === 'status' && pendingMemberAction?.nextStatus === 'disabled' ? 'error' : 'primary'"
            :loading="isUpdatingMember"
            :disabled="realPlatform && pendingMemberAction?.nextRole === pendingMemberAction?.member.role && pendingMemberAction?.nextStatus === pendingMemberAction?.member.status"
            @click="confirmMemberAction"
          >
            {{ t('settings.workspace.confirmAction') }}
          </NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.conflict-description { white-space: pre-wrap; overflow-wrap: anywhere; }

.d2-settings {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.settings-context-pills {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
/* 骨架屏与错误恢复态 */
.settings-skeleton {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.sk-card {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.sk-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.settings-error-card {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-status-danger-border);
  border-radius: var(--id-radius-lg);
  padding: 16px 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 16px;
}
.err-copy {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.err-copy strong {
  font-size: 14px;
  color: var(--id-text-primary);
}
.err-copy span {
  font-size: 13px;
  color: var(--id-status-danger);
}
.stale-banner {
  background: var(--id-status-warning-soft);
  border: 1px solid var(--id-status-warning-border);
  border-radius: var(--id-radius-md);
  padding: 8px 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 13px;
  color: var(--id-status-warning);
}

.tab-panel-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-top: 12px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.field-item {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field-item.full-width {
  grid-column: span 2;
}
.field-item label {
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-secondary);
}
.mono-input :deep(input) {
  font-family: var(--id-font-mono);
}

/* 保存栏 */
.workspace-save-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
  padding: 14px 18px;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
}
.ws-save-info {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.ws-save-status {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ws-save-info strong {
  font-size: 13px;
  color: var(--id-text-primary);
}
.ws-save-info span {
  font-size: 12px;
  color: var(--id-text-muted);
}
.ws-save-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

/* 2. 成员表格 */
.member-cell {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}
.member-avatar {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  color: var(--id-text-primary);
  font-size: 12px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  text-transform: uppercase;
}
.member-name {
  font-weight: 600;
  color: var(--id-text-primary);
}
.self-tag {
  display: inline-flex;
  align-items: center;
  padding: 0 6px;
  height: 18px;
  border-radius: var(--id-radius-sm);
  font-size: 11px;
  font-weight: 500;
  color: var(--id-accent-primary);
  background: var(--id-accent-primary-soft);
  border: 1px solid var(--id-accent-primary-border);
  flex-shrink: 0;
}
.role-select-wrap {
  width: 176px;
  min-width: 176px;
}
.member-confirm-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
}
.member-confirm-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  flex: 1;
  min-width: 0;
}
.member-confirm-meta strong {
  font-size: 13px;
  color: var(--id-text-primary);
}

/* 邀请链接 */
.il-label {
  font-size: 12px;
  color: var(--id-text-primary);
  font-weight: 600;
}
.il-code {
  font-family: var(--id-font-mono);
  font-size: 12px;
  color: var(--id-text-primary);
  word-break: break-all;
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  padding: 6px 8px;
  border-radius: var(--id-radius-sm);
}
@media (max-width: 760px) {
  .form-grid,
  .sk-grid-2 {
    grid-template-columns: 1fr;
  }
  .field-item.full-width {
    grid-column: span 1;
  }
  .settings-error-card,
  .stale-banner {
    flex-direction: column;
    align-items: flex-start;
  }
  .workspace-save-bar {
    flex-direction: column;
    align-items: stretch;
    gap: 12px;
  }
  .ws-save-actions {
    width: 100%;
    justify-content: flex-end;
  }
  .custom-d2-table {
    min-width: 680px;
  }
}
</style>

<style scoped src="../components/workspace-settings-shared.css"></style>
