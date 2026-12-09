<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  NButton, NCheckbox, NCheckboxGroup, NDrawer, NDrawerContent,
  NForm, NFormItem, NInput, NModal, NRadio, NRadioGroup, NSelect, NSpace, NSwitch, NTag, useMessage
} from 'naive-ui';
import D2ChannelLogo from '../D2ChannelLogo.vue';
import {
  buildPrincipalRefsFromIds,
  buildUnifiedMemberAndDeptOptions,
  resolveMemberKeyToCanonicalKey
} from '../../utils/workforce';
import { t } from '../../i18n';
import type {
  CapabilityPackageBinding, ChannelDirectoryDepartment, ChannelDirectoryUser,
  DigitalEmployee, McpServerEndpoint, WorkspaceSkill
} from '../../types';

const props = defineProps<{
  employee: DigitalEmployee;
  employees: DigitalEmployee[];
  catalogPackages: CapabilityPackageBinding[];
  workspaceSkillsCatalog: WorkspaceSkill[];
  workspaceMcpCatalog: McpServerEndpoint[];
  directoryUsers: ChannelDirectoryUser[];
  directoryDepartments: ChannelDirectoryDepartment[];
  syncModuleField: <K extends keyof DigitalEmployee>(field: K, value: DigitalEmployee[K]) => Promise<boolean>;
}>();

const message = useMessage();

const showBindCatalogModal = ref(false);
const showPackageEditorDrawer = ref(false);
const editingPackage = ref<CapabilityPackageBinding | null>(null);

const unifiedMemberAndDeptOptions = computed(() =>
  buildUnifiedMemberAndDeptOptions(
    props.employee,
    props.directoryUsers,
    props.directoryDepartments,
    [
      ...(editingPackage.value?.scope?.userScope?.whitelistTargets || []),
      ...(editingPackage.value?.scope?.userScope?.blacklistTargets || [])
    ],
    [
      ...(editingPackage.value?.scope?.userScope?.whitelistMemberIds || []),
      ...(editingPackage.value?.scope?.userScope?.blacklistMemberIds || [])
    ]
  )
);

function openBindCatalogModal() {
  showBindCatalogModal.value = true;
}

const isSavingPackages = ref(false);

async function persistPackages(nextPkgs: CapabilityPackageBinding[], successMsg: string): Promise<boolean> {
  if (isSavingPackages.value) return false;
  isSavingPackages.value = true;
  try {
    const sanitized = JSON.parse(JSON.stringify(nextPkgs)) as CapabilityPackageBinding[];
    for (const pkg of sanitized) {
      if (pkg.scope?.userScope) {
        pkg.scope.userScope.whitelistTargets = buildPrincipalRefsFromIds(
          pkg.scope.userScope.whitelistMemberIds || [],
          pkg.scope.userScope.whitelistTargets || [],
          props.directoryUsers,
          props.directoryDepartments
        );
        pkg.scope.userScope.blacklistTargets = buildPrincipalRefsFromIds(
          pkg.scope.userScope.blacklistMemberIds || [],
          pkg.scope.userScope.blacklistTargets || [],
          props.directoryUsers,
          props.directoryDepartments
        );
      }
    }
    const ok = await props.syncModuleField('capabilityPackages', sanitized);
    if (ok) {
      message.success(successMsg);
    }
    return ok;
  } finally {
    isSavingPackages.value = false;
  }
}

async function copyPackageFromTemplate(catalogPkg: CapabilityPackageBinding) {
  const newBinding: CapabilityPackageBinding = JSON.parse(JSON.stringify(catalogPkg));
  newBinding.id = `pkg-custom-${Date.now()}`;
  newBinding.name = catalogPkg.name;
  newBinding.isBound = true;
  newBinding.enabled = true;
  const nextPkgs = [...props.employee.capabilityPackages, newBinding];
  const ok = await persistPackages(nextPkgs, t('workforce.packages.boundSuccess', { name: catalogPkg.name }));
  if (ok) {
    showBindCatalogModal.value = false;
  }
}

function openCreateAndBindPackage() {
  editingPackage.value = {
    id: `pkg-${Date.now()}`,
    name: '',
    description: '',
    enabled: true,
    isBound: true,
    resources: {
      skills: ['skill-fe-diagnose'],
      skillVersionPins: { 'skill-fe-diagnose': 'latest' },
      mcp: ['mcp-gitlab'],
      mcpTools: ['get_diff'],
      bash: false,
      sandboxNetwork: false,
      sandboxFilesystem: 'readonly'
    },
    scope: {
      userScope: {
        mode: 'inherit_with_blacklist',
        whitelistMemberIds: [],
        blacklistMemberIds: []
      },
      channelPolicies: [
        { platform: 'feishu', enabled: true, allowPrivate: true, allowGroup: true },
        { platform: 'wecom', enabled: true, allowPrivate: true, allowGroup: true },
        { platform: 'dingtalk', enabled: true, allowPrivate: true, allowGroup: true }
      ],
      conversationKinds: ['private', 'group'],
      triggerUsageScope: { mode: 'all', allowTriggerIds: [], denyTriggerIds: [] },
      handoffUsageScope: {
        mode: 'inherit_with_blacklist',
        allowEmployeeIds: [],
        denyEmployeeIds: []
      }
    }
  };
  showPackageEditorDrawer.value = true;
}

function openEditPackage(pkg: CapabilityPackageBinding) {
  const cloned = JSON.parse(JSON.stringify(pkg)) as CapabilityPackageBinding;
  if (!cloned.resources.skillVersionPins) cloned.resources.skillVersionPins = {};
  if (!cloned.resources.mcpTools) cloned.resources.mcpTools = [];
  if (cloned.resources.sandboxNetwork === undefined) cloned.resources.sandboxNetwork = false;
  if (!cloned.resources.sandboxFilesystem) cloned.resources.sandboxFilesystem = 'readonly';
  if (!cloned.scope.triggerUsageScope) {
    cloned.scope.triggerUsageScope = { mode: 'all', allowTriggerIds: [], denyTriggerIds: [] };
  } else if (!cloned.scope.triggerUsageScope.denyTriggerIds) {
    cloned.scope.triggerUsageScope.denyTriggerIds = [];
  }
  const trigger = cloned.scope.triggerUsageScope;
  if (trigger.mode === 'allowlist') {
    trigger.allowTriggerIds = trigger.allowTriggerIds.filter(id => !trigger.denyTriggerIds?.includes(id));
    trigger.denyTriggerIds = [];
  } else {
    trigger.mode = 'all';
    trigger.allowTriggerIds = [];
  }
  if (!cloned.scope.userScope) {
    cloned.scope.userScope = {
      mode: cloned.scope.userMode === 'custom_whitelist' ? 'whitelist_with_blacklist' : 'inherit_with_blacklist',
      whitelistMemberIds: cloned.scope.allowedMemberIds || [],
      blacklistMemberIds: []
    };
  }
  if (!cloned.scope.handoffUsageScope) {
    cloned.scope.handoffUsageScope = {
      mode: 'inherit_with_blacklist',
      allowEmployeeIds: [],
      denyEmployeeIds: []
    };
  } else if ((cloned.scope.handoffUsageScope.mode as string) === 'inherit') {
    cloned.scope.handoffUsageScope.mode = 'inherit_with_blacklist';
  } else if ((cloned.scope.handoffUsageScope.mode as string) === 'custom') {
    cloned.scope.handoffUsageScope.mode = 'whitelist';
  }
  editingPackage.value = cloned;
  showPackageEditorDrawer.value = true;
}

async function togglePackageBinding(pkg: CapabilityPackageBinding) {
  const nextPkgs = JSON.parse(JSON.stringify(props.employee.capabilityPackages)) as CapabilityPackageBinding[];
  const target = nextPkgs.find(p => p.id === pkg.id);
  if (!target) return;
  target.isBound = !target.isBound;
  await persistPackages(
    nextPkgs,
    target.isBound
      ? t('workforce.packages.reboundSuccess', { name: target.name })
      : t('workforce.packages.unboundSuccess', { name: target.name })
  );
}

function onPkgScopeMemberIdsChange(field: 'whitelist' | 'blacklist', ids: string[]) {
  if (!editingPackage.value?.scope?.userScope) return;
  const resolved = ids.map(id =>
    resolveMemberKeyToCanonicalKey(
      id,
      field === 'whitelist'
        ? editingPackage.value!.scope.userScope.whitelistTargets
        : editingPackage.value!.scope.userScope.blacklistTargets,
      props.directoryUsers,
      props.directoryDepartments
    )
  );
  if (field === 'whitelist') {
    editingPackage.value.scope.userScope.whitelistMemberIds = resolved;
    editingPackage.value.scope.userScope.whitelistTargets = buildPrincipalRefsFromIds(
      resolved,
      editingPackage.value.scope.userScope.whitelistTargets || [],
      props.directoryUsers,
      props.directoryDepartments
    );
  } else {
    editingPackage.value.scope.userScope.blacklistMemberIds = resolved;
    editingPackage.value.scope.userScope.blacklistTargets = buildPrincipalRefsFromIds(
      resolved,
      editingPackage.value.scope.userScope.blacklistTargets || [],
      props.directoryUsers,
      props.directoryDepartments
    );
  }
}

async function savePackageConfig() {
  if (!editingPackage.value) return;
  if (!editingPackage.value.name.trim()) {
    message.warning(t('workforce.packages.nameRequired'));
    return;
  }
  const clonedPkg = JSON.parse(JSON.stringify(editingPackage.value)) as CapabilityPackageBinding;
  clonedPkg.name = clonedPkg.name.trim();
  const nextPkgs = JSON.parse(JSON.stringify(props.employee.capabilityPackages)) as CapabilityPackageBinding[];
  const idx = nextPkgs.findIndex(p => p.id === clonedPkg.id);
  if (idx >= 0) {
    nextPkgs[idx] = clonedPkg;
  } else {
    nextPkgs.push(clonedPkg);
  }
  const ok = await persistPackages(nextPkgs, t('workforce.packages.savedSuccess', { name: clonedPkg.name }));
  if (ok) {
    showPackageEditorDrawer.value = false;
  }
}
</script>

<template>
  <div class="tab-panel-inner">
    <div class="panel-desc-bar">
      <span><strong>{{ t('workforce.packages.bannerTitle') }}</strong>{{ t('workforce.packages.bannerDesc') }}</span>
      <div class="btn-group">
        <NButton size="small" secondary @click="openBindCatalogModal">{{ t('workforce.packages.bindExistingAction') }}</NButton>
        <NButton size="small" type="primary" @click="openCreateAndBindPackage">{{ t('workforce.packages.createNewAction') }}</NButton>
      </div>
    </div>

    <div class="packages-list">
      <div
        v-for="pkg in employee.capabilityPackages"
        :key="pkg.id"
        class="pkg-card"
        :class="{ disabled: !pkg.enabled || !pkg.isBound }"
      >
        <div class="pkg-header">
          <div class="pkg-title-row">
            <h4 class="pkg-name">{{ pkg.name }}</h4>
            <NTag size="tiny" :type="pkg.enabled ? 'success' : 'default'">
              {{ pkg.enabled ? t('common.state.enabled') : t('common.state.disabled') }}
            </NTag>
          </div>
          <div class="pkg-actions">
            <NButton size="tiny" secondary @click="openEditPackage(pkg)">
              {{ t('workforce.packages.editConfigAction') }}
            </NButton>
            <NButton
              size="tiny"
              :type="pkg.isBound ? 'error' : 'primary'"
              quaternary
              :disabled="isSavingPackages"
              @click="togglePackageBinding(pkg)"
            >
              {{ pkg.isBound ? t('workforce.packages.unbindAction') : t('workforce.packages.rebindAction') }}
            </NButton>
          </div>
        </div>
        <p class="pkg-desc">{{ pkg.description }}</p>
        <div class="pkg-chips">
          <span class="chip">{{ t('workforce.packages.chipSkills', { count: pkg.resources.skills.length }) }}</span>
          <span class="chip">{{ t('workforce.packages.chipMcp', { count: pkg.resources.mcp.length, tools: pkg.resources.mcpTools.length }) }}</span>
          <span class="chip" :class="{ 'chip-active': pkg.resources.bash }">{{ t('workforce.packages.chipBash', { state: pkg.resources.bash ? t('workforce.packages.bashOn') : t('workforce.packages.bashOff') }) }}</span>
        </div>
      </div>

      <div v-if="!employee.capabilityPackages.length" class="empty-channel-box">
        <p>{{ t('workforce.packages.emptyDesc') }}</p>
        <NButton type="primary" size="small" @click="openBindCatalogModal">{{ t('workforce.packages.emptyAction') }}</NButton>
      </div>
    </div>

    <!-- 工作区能力包目录绑定弹窗 -->
    <NModal v-model:show="showBindCatalogModal" preset="card" :title="t('workforce.packages.catalogModalTitle')" style="width: min(600px, 94vw);">
      <div class="catalog-modal-list">
        <div
          v-for="catPkg in catalogPackages"
          :key="catPkg.id"
          class="cat-item"
        >
          <div class="cat-left">
            <h4 class="cat-name">{{ catPkg.name }}</h4>
            <p class="cat-desc">{{ catPkg.description }}</p>
            <div class="cat-tags">
              <span>{{ t('workforce.packages.catalogSkills', { count: catPkg.resources.skills.length }) }}</span>
              <span>{{ t('workforce.packages.catalogMcp', { count: catPkg.resources.mcp.length }) }}</span>
              <span v-if="catPkg.resources.bash" class="bash-tag">{{ t('workforce.packages.catalogBash') }}</span>
            </div>
          </div>
          <div class="cat-right">
            <NButton
              v-if="!employee.capabilityPackages.find(p => p.id === catPkg.id && p.isBound)"
              type="primary"
              size="small"
              :loading="isSavingPackages"
              @click="copyPackageFromTemplate(catPkg)"
            >
              {{ t('workforce.packages.catalogBindAction') }}
            </NButton>
            <NTag v-else size="small" type="success">{{ t('workforce.packages.catalogBoundTag') }}</NTag>
          </div>
        </div>
      </div>
    </NModal>

    <!-- 能力包配置与 5 维授权范围抽屉 -->
    <NDrawer v-model:show="showPackageEditorDrawer" :width="'min(640px, 95vw)'" placement="right">
      <NDrawerContent v-if="editingPackage" :title="t('workforce.packages.drawerTitle', { name: editingPackage.name || t('workforce.packages.drawerNewName') })" closable>
        <div class="drawer-inner-flow">
          <div class="flow-section">
            <h4 class="fs-title">{{ t('workforce.packages.sectionBasic') }}</h4>
            <NForm label-placement="top">
              <NFormItem :label="t('workforce.packages.nameLabel')">
                <NInput v-model:value="editingPackage.name" :placeholder="t('workforce.packages.namePlaceholder')" />
              </NFormItem>
              <NFormItem :label="t('workforce.packages.descLabel')">
                <NInput v-model:value="editingPackage.description" :placeholder="t('workforce.packages.descPlaceholder')" />
              </NFormItem>
            </NForm>
          </div>

          <div class="flow-section">
            <h4 class="fs-title">{{ t('workforce.packages.sectionResources') }}</h4>

            <!-- A. Skill 技能与版本锁定 -->
            <div style="margin-bottom: 14px;">
              <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary); display: block; margin-bottom: 6px;">
                {{ t('workforce.packages.skillsHeading') }}
              </label>
              <div style="display: flex; flex-direction: column; gap: 8px;">
                <div
                  v-for="skill in workspaceSkillsCatalog"
                  :key="skill.id"
                  style="border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px; background: var(--id-bg-subtle);"
                >
                  <div style="display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 8px;">
                    <NCheckbox
                      :checked="editingPackage.resources.skills.includes(skill.id)"
                      @update:checked="c => {
                        if (c) {
                          if (!editingPackage!.resources.skills.includes(skill.id)) editingPackage!.resources.skills.push(skill.id);
                          if (!editingPackage!.resources.skillVersionPins) editingPackage!.resources.skillVersionPins = {};
                          if (!editingPackage!.resources.skillVersionPins[skill.id]) editingPackage!.resources.skillVersionPins[skill.id] = 'latest';
                        } else {
                          editingPackage!.resources.skills = editingPackage!.resources.skills.filter(s => s !== skill.id);
                        }
                      }"
                    >
                      <strong style="color: var(--id-text-primary);">{{ skill.name }}</strong>
                      <code style="margin-left: 6px; font-size: 12px; font-family: var(--id-font-mono);">{{ skill.code }}</code>
                      <NTag size="tiny" :type="skill.source === 'git_synced' ? 'info' : skill.source === 'zip_archive' ? 'warning' : 'default'" style="margin-left: 6px;">
                        {{ skill.source === 'git_synced' ? t('workforce.packages.skillSourceGit') : skill.source === 'zip_archive' ? t('workforce.packages.skillSourceZip') : t('workforce.packages.skillSourceBuiltin') }}
                      </NTag>
                    </NCheckbox>

                    <div v-if="editingPackage.resources.skills.includes(skill.id)" style="display: flex; align-items: center; gap: 6px; margin-left: auto; flex-shrink: 0; flex-wrap: wrap;">
                      <span style="font-size: 12px; color: var(--id-text-secondary); white-space: nowrap; flex-shrink: 0;">{{ t('workforce.packages.versionPolicyLabel') }}</span>
                      <NSelect
                        size="tiny"
                        style="width: min(220px, 70vw);"
                        :value="editingPackage.resources.skillVersionPins?.[skill.id] || 'latest'"
                        :options="[
                          { label: t('workforce.packages.versionLatest', { version: skill.version }), value: 'latest' },
                          ...(skill.historyVersions || []).map(hv => ({
                            label: t('workforce.packages.versionPinned', { version: hv.version, source: hv.commitHash ? 'commit ' + hv.commitHash.slice(0, 7) : hv.sourceType }),
                            value: hv.version
                          }))
                        ]"
                        @update:value="v => {
                          if (!editingPackage!.resources.skillVersionPins) editingPackage!.resources.skillVersionPins = {};
                          editingPackage!.resources.skillVersionPins[skill.id] = v;
                        }"
                      />
                    </div>
                  </div>
                  <p style="margin: 4px 0 0 24px; font-size: 12px; color: var(--id-text-secondary);">
                    {{ skill.description }}
                  </p>
                </div>
              </div>
            </div>

            <!-- B. MCP 端点与细粒度工具函数授权 -->
            <div style="margin-bottom: 14px;">
              <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary); display: block; margin-bottom: 6px;">
                {{ t('workforce.packages.mcpHeading') }}
              </label>
              <div style="display: flex; flex-direction: column; gap: 8px;">
                <div
                  v-for="mcp in workspaceMcpCatalog"
                  :key="mcp.id"
                  style="border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px; background: var(--id-bg-subtle);"
                >
                  <div style="display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap;">
                    <NCheckbox
                      :checked="editingPackage.resources.mcp.includes(mcp.id)"
                      @update:checked="c => {
                        if (c) {
                          if (!editingPackage!.resources.mcp.includes(mcp.id)) editingPackage!.resources.mcp.push(mcp.id);
                          mcp.tools.forEach(t => {
                            if (!editingPackage!.resources.mcpTools.includes(t.name)) {
                              editingPackage!.resources.mcpTools.push(t.name);
                            }
                          });
                        } else {
                          editingPackage!.resources.mcp = editingPackage!.resources.mcp.filter(m => m !== mcp.id);
                        }
                      }"
                    >
                      <strong style="color: var(--id-text-primary);">{{ mcp.name }}</strong>
                      <span style="font-size: 12px; color: var(--id-text-secondary); margin-left: 6px;">({{ mcp.endpoint }})</span>
                    </NCheckbox>
                    <NTag size="tiny" :type="mcp.status === 'connected' ? 'success' : 'warning'">
                      {{ mcp.status === 'connected' ? t('workforce.packages.mcpConnected') : t('workforce.packages.mcpPending') }}
                    </NTag>
                  </div>

                  <div v-if="editingPackage.resources.mcp.includes(mcp.id)" style="margin-top: 8px; margin-left: 24px; padding: 8px 10px; background: var(--id-bg-surface); border: 1px dashed var(--id-border-strong); border-radius: var(--id-radius-sm);">
                    <span style="font-size: 12px; color: var(--id-text-secondary); font-weight: 600; display: block; margin-bottom: 6px;">
                      {{ t('workforce.packages.mcpAuthorizedTools') }}
                    </span>
                    <div style="display: flex; flex-wrap: wrap; gap: 10px;">
                      <NCheckbox
                        v-for="tool in mcp.tools"
                        :key="tool.name"
                        :checked="editingPackage.resources.mcpTools.includes(tool.name)"
                        @update:checked="c => {
                          if (c) {
                            if (!editingPackage!.resources.mcpTools.includes(tool.name)) editingPackage!.resources.mcpTools.push(tool.name);
                          } else {
                            editingPackage!.resources.mcpTools = editingPackage!.resources.mcpTools.filter(t => t !== tool.name);
                          }
                        }"
                      >
                        <code>{{ tool.name }}</code>
                        <span style="font-size: 12px; color: var(--id-text-secondary); margin-left: 4px;">({{ tool.description }})</span>
                      </NCheckbox>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            <!-- C. 受控沙箱运行环境与权限 -->
            <div style="border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px; background: var(--id-bg-subtle);">
              <div style="display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap;">
                <NCheckbox v-model:checked="editingPackage.resources.bash">
                  <strong style="color: var(--id-text-primary);">{{ t('workforce.packages.bashTitle') }}</strong>
                </NCheckbox>
                <NTag size="tiny" type="info">{{ t('workforce.packages.bashIsolatedTag') }}</NTag>
              </div>
              <div v-if="editingPackage.resources.bash" style="margin-top: 8px; margin-left: 24px; display: flex; gap: 16px; align-items: center; flex-wrap: wrap;">
                <div style="display: flex; align-items: center; gap: 6px;">
                  <span style="font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.sandboxNetworkLabel') }}</span>
                  <NSwitch
                    size="small"
                    :value="editingPackage.resources.sandboxNetwork ?? false"
                    @update:value="v => editingPackage!.resources.sandboxNetwork = v"
                  />
                  <span style="font-size: 12px; color: var(--id-text-secondary);">{{ editingPackage.resources.sandboxNetwork ? t('workforce.packages.sandboxNetworkOn') : t('workforce.packages.sandboxNetworkOff') }}</span>
                </div>
                <div style="display: flex; align-items: center; gap: 6px;">
                  <span style="font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.sandboxFsLabel') }}</span>
                  <NSelect
                    size="tiny"
                    style="width: 140px;"
                    :value="editingPackage.resources.sandboxFilesystem || 'readonly'"
                    :options="[
                      { label: t('workforce.packages.sandboxFsReadonly'), value: 'readonly' },
                      { label: t('workforce.packages.sandboxFsReadwrite'), value: 'readwrite' }
                    ]"
                    @update:value="v => editingPackage!.resources.sandboxFilesystem = v"
                  />
                </div>
              </div>
            </div>
          </div>

          <div class="flow-section">
            <h4 class="fs-title">{{ t('workforce.packages.sectionScope') }}</h4>
            <div class="scope-fields">
              <div class="scope-block">
                <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary);">{{ t('workforce.packages.scopeUsersHeading') }}</label>
                <div style="margin-top: 6px;">
                  <NRadioGroup v-model:value="editingPackage.scope.userScope.mode">
                    <NSpace vertical>
                      <NRadio value="inherit_with_blacklist">
                        <strong>{{ t('workforce.packages.scopeUsersInherit') }}</strong>
                      </NRadio>
                      <NRadio value="whitelist_with_blacklist">
                        <strong>{{ t('workforce.packages.scopeUsersWhitelist') }}</strong>
                        <span style="font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.scopeUsersWhitelistHint') }}</span>
                      </NRadio>
                    </NSpace>
                  </NRadioGroup>
                </div>

                <div v-if="editingPackage.scope.userScope.mode === 'inherit_with_blacklist'" style="margin-top: 10px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeUsersDenyLabel') }}</label>
                  <NSelect
                    :value="editingPackage.scope.userScope.blacklistMemberIds"
                    multiple
                    filterable
                    :options="unifiedMemberAndDeptOptions"
                    :placeholder="t('workforce.packages.scopeUsersDenyPlaceholder')"
                    @update:value="ids => onPkgScopeMemberIdsChange('blacklist', ids)"
                  />
                </div>

                <div v-else style="margin-top: 10px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeUsersAllowLabel') }}</label>
                  <NSelect
                    :value="editingPackage.scope.userScope.whitelistMemberIds"
                    multiple
                    filterable
                    :options="unifiedMemberAndDeptOptions"
                    :placeholder="t('workforce.packages.scopeUsersAllowPlaceholder')"
                    @update:value="ids => onPkgScopeMemberIdsChange('whitelist', ids)"
                  />
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin: 8px 0 4px 0;">{{ t('workforce.packages.scopeUsersExcludeLabel') }}</label>
                  <NSelect
                    :value="editingPackage.scope.userScope.blacklistMemberIds"
                    multiple
                    filterable
                    :options="unifiedMemberAndDeptOptions"
                    :placeholder="t('workforce.packages.scopeUsersExcludePlaceholder')"
                    @update:value="ids => onPkgScopeMemberIdsChange('blacklist', ids)"
                  />
                </div>
              </div>

              <div style="margin-top: 14px;">
                <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary);">{{ t('workforce.packages.scopeChannelsHeading') }}</label>
                <div class="channel-policies-matrix" style="margin-top: 6px;">
                  <div v-for="cp in editingPackage.scope.channelPolicies" :key="cp.platform" class="cpm-row">
                    <span class="cpm-plat"><D2ChannelLogo :platform="cp.platform" :size="16" show-label /></span>
                    <NSwitch v-model:value="cp.enabled" size="small" />
                    <NCheckbox v-model:checked="cp.allowPrivate" :disabled="!cp.enabled">{{ t('workforce.packages.allowPrivate') }}</NCheckbox>
                    <NCheckbox v-model:checked="cp.allowGroup" :disabled="!cp.enabled">{{ t('workforce.packages.allowGroup') }}</NCheckbox>
                  </div>
                </div>
              </div>

              <div style="margin-top: 14px;">
                <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary);">{{ t('workforce.packages.scopeConversationHeading') }}</label>
                <div style="margin-top: 6px;">
                  <NCheckboxGroup v-model:value="editingPackage.scope.conversationKinds">
                    <NSpace>
                      <NCheckbox value="private">{{ t('workforce.packages.conversationPrivate') }}</NCheckbox>
                      <NCheckbox value="group">{{ t('workforce.packages.conversationGroup') }}</NCheckbox>
                    </NSpace>
                  </NCheckboxGroup>
                </div>
              </div>

              <div style="margin-top: 14px;">
                <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary);">{{ t('workforce.packages.scopeTriggerHeading') }}</label>
                <div style="margin-top: 6px;">
                  <NRadioGroup :value="editingPackage.scope.triggerUsageScope.mode" @update:value="mode => { if (editingPackage && (mode === 'all' || mode === 'allowlist')) editingPackage.scope.triggerUsageScope = { mode, allowTriggerIds: [], denyTriggerIds: [] }; }">
                    <NSpace wrap>
                      <NRadio value="all">{{ t('workforce.packages.scopeTriggerAll') }}</NRadio>
                      <NRadio value="allowlist">{{ t('workforce.packages.scopeTriggerAllowlist') }}</NRadio>
                    </NSpace>
                  </NRadioGroup>
                </div>
                <div v-if="editingPackage.scope.triggerUsageScope.mode === 'allowlist'" style="margin-top: 8px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeTriggerAllowLabel') }}</label>
                  <NSelect
                    v-model:value="editingPackage.scope.triggerUsageScope.allowTriggerIds"
                    multiple
                    :options="employee.triggers.map(t => ({ label: `${t.name} (${t.type === 'schedule' ? 'Cron' : t.type === 'github_issue' ? 'GitHub' : 'Webhook'})`, value: t.id }))"
                    :placeholder="t('workforce.packages.scopeTriggerAllowPlaceholder')"
                  />
                </div>
                <div v-else style="margin-top: 8px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeTriggerDenyLabel') }}</label>
                  <NSelect
                    v-model:value="editingPackage.scope.triggerUsageScope.denyTriggerIds"
                    multiple
                    :options="employee.triggers.map(t => ({ label: `${t.name} (${t.type === 'schedule' ? 'Cron' : t.type === 'github_issue' ? 'GitHub' : 'Webhook'})`, value: t.id }))"
                    :placeholder="t('workforce.packages.scopeTriggerDenyPlaceholder')"
                  />
                </div>
              </div>

              <div style="margin-top: 14px;">
                <label style="font-weight: 600; font-size: 13px; color: var(--id-text-primary);">{{ t('workforce.packages.scopeHandoffHeading') }}</label>
                <div style="margin-top: 6px;">
                  <NRadioGroup v-model:value="editingPackage.scope.handoffUsageScope.mode">
                    <NSpace vertical>
                      <NRadio value="inherit_with_blacklist">
                        <strong>{{ t('workforce.packages.scopeHandoffInherit') }}</strong>
                        <span style="font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.scopeHandoffInheritHint') }}</span>
                      </NRadio>
                      <NRadio value="whitelist">
                        <strong>{{ t('workforce.packages.scopeHandoffWhitelist') }}</strong>
                        <span style="font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.scopeHandoffWhitelistHint') }}</span>
                      </NRadio>
                    </NSpace>
                  </NRadioGroup>
                </div>

                <div v-if="editingPackage.scope.handoffUsageScope.mode === 'inherit_with_blacklist'" style="margin-top: 8px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeHandoffDenyLabel') }}</label>
                  <NSelect
                    v-model:value="editingPackage.scope.handoffUsageScope.denyEmployeeIds"
                    multiple
                    :options="employees.filter(e => e.id !== employee.id).map(e => ({ label: `${e.avatar} ${e.name} (${e.code})`, value: e.id }))"
                    :placeholder="t('workforce.packages.scopeHandoffDenyPlaceholder')"
                  />
                </div>
                <div v-else style="margin-top: 8px; background: var(--id-bg-subtle); border: 1px solid var(--id-border-subtle); border-radius: var(--id-radius-md); padding: 10px 12px;">
                  <label style="font-size: 12px; color: var(--id-text-secondary); display: block; margin-bottom: 4px;">{{ t('workforce.packages.scopeHandoffAllowLabel') }}</label>
                  <NSelect
                    v-model:value="editingPackage.scope.handoffUsageScope.allowEmployeeIds"
                    multiple
                    :options="employees.filter(e => e.id !== employee.id).map(e => ({ label: `${e.avatar} ${e.name} (${e.code})`, value: e.id }))"
                    :placeholder="t('workforce.packages.scopeHandoffAllowPlaceholder')"
                  />
                  <p style="margin: 4px 0 0 0; font-size: 12px; color: var(--id-text-secondary);">{{ t('workforce.packages.scopeHandoffAllowNote') }}</p>
                </div>
              </div>
            </div>
          </div>

          <div class="drawer-actions">
            <NButton :disabled="isSavingPackages" @click="showPackageEditorDrawer = false">{{ t('common.action.cancel') }}</NButton>
            <NButton type="primary" :loading="isSavingPackages" @click="savePackageConfig">{{ t('workforce.packages.saveAndApply') }}</NButton>
          </div>
        </div>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
@import './workforce-shared.css';

.packages-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pkg-card {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  transition: border-color var(--id-transition-fast);
}

.pkg-card:hover {
  border-color: var(--id-border-strong);
}

.pkg-card.disabled {
  opacity: 0.68;
  background: var(--id-bg-subtle);
}

.pkg-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.pkg-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pkg-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--id-text-primary);
  margin: 0;
}

.pkg-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.pkg-desc {
  font-size: 12px;
  color: var(--id-text-secondary);
  margin: 0;
  line-height: 1.5;
}

.pkg-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 2px;
}

.chip {
  font-size: 12px;
  font-family: var(--id-font-mono);
  font-variant-numeric: tabular-nums;
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  color: var(--id-text-secondary);
  padding: 3px 9px;
  border-radius: var(--id-radius-sm);
  font-weight: 500;
}

.chip.chip-active {
  background: var(--id-accent-primary-soft);
  border-color: var(--id-accent-primary-border);
  color: var(--id-accent-primary);
}

.catalog-modal-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.cat-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 12px 14px;
}

.cat-left {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.cat-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--id-text-primary);
  margin: 0;
}

.cat-desc {
  font-size: 12px;
  color: var(--id-text-secondary);
  margin: 0;
}

.cat-tags {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--id-text-secondary);
}

.bash-tag {
  color: var(--id-status-warning);
  font-weight: 600;
}

.scope-fields {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.scope-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.cpm-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  padding: 4px 0;
  font-size: 12px;
}

.cpm-plat {
  width: 105px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
}
</style>
