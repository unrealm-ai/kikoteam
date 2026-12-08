<script setup lang="ts">
import { inject, markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NDrawer, NDrawerContent, NEmpty, NForm, NFormItem, NInput, NModal, NPagination, NPopconfirm, NTag } from 'naive-ui';
import D2PageHeader from '../components/D2PageHeader.vue';
import { platformRequest } from '../api/platform';
import { D2ApiError } from '../api/client';
import { creditsApi, type Settings } from '../api/credits';
import OfficialModelsView from './OfficialModelsView.vue';
import MyCreditsView from './MyCreditsView.vue';
import PlatformMailSettings from './PlatformMailSettings.vue';
import PlatformGithubOAuthSettings from './PlatformGithubOAuthSettings.vue';
import PlatformReferralSettings from './PlatformReferralSettings.vue';
import PlatformWechatDraftSettings from './PlatformWechatDraftSettings.vue';
import PlatformTaskLinkSettings from './PlatformTaskLinkSettings.vue';
import PlatformChannelDownloadSettings from './PlatformChannelDownloadSettings.vue';
import PlatformTimezoneSettings from './PlatformTimezoneSettings.vue';
import PlatformLandingPageSettings from './PlatformLandingPageSettings.vue';
import PlatformOnboardingSettings from './PlatformOnboardingSettings.vue';


interface Account { id:string; name:string; email:string; is_platform_admin:boolean; platform_admin_version:number; credit_balance:string }
import PlatformGenerationSettings from './PlatformGenerationSettings.vue';
const imageEditor = ref<InstanceType<typeof PlatformGenerationSettings>>();
const videoEditor = ref<InstanceType<typeof PlatformGenerationSettings>>();
const imagesOpened = ref(false), videosOpened = ref(false);
const generationTab = ref<'image' | 'video'>('image');
function selectGeneration(kind: 'image' | 'video') {
  generationTab.value = kind;
  if (kind === 'video') videosOpened.value = true;
}
type AdminSection = 'users' | 'registration' | 'images' | 'models' | 'sharing' | 'integrations' | 'scheduling' | 'landing' | 'onboarding';
const validSections = new Set<AdminSection>(['users', 'registration', 'models', 'sharing', 'integrations', 'images', 'scheduling', 'landing', 'onboarding']);
function normalizeSection(section?: string): AdminSection {
  return section && validSections.has(section as AdminSection) ? (section as AdminSection) : 'users';
}
const props = defineProps<{ initialSection?: string | undefined }>();
const emit = defineEmits<{ (e: 'section-changed', section: AdminSection): void }>();
const tab = ref<AdminSection>(normalizeSection(props.initialSection));
const registrationOpened = ref(false), integrationsOpened = ref(false), sharingOpened = ref(false);
let usersLoaded = false;
const mailEditor = ref<InstanceType<typeof PlatformMailSettings>>();
const githubEditor = ref<InstanceType<typeof PlatformGithubOAuthSettings>>();
const downloadsEditor = ref<InstanceType<typeof PlatformChannelDownloadSettings>>();
const schedulingOpened = ref(false), timezoneEditor = ref<InstanceType<typeof PlatformTimezoneSettings>>();
const landingOpened = ref(false), landingEditor = ref<InstanceType<typeof PlatformLandingPageSettings>>();
const wechatDraftEditor = ref<InstanceType<typeof PlatformWechatDraftSettings>>();
const onboardingOpened = ref(false);
const taskLinksEditor = ref<InstanceType<typeof PlatformTaskLinkSettings>>();
function openSection(section: AdminSection) {
  if (section === 'users' && !usersLoaded) {
    usersLoaded = true;
    void load();
  }
  if (section === 'registration' && !registrationOpened.value) {
    registrationOpened.value = true;
    void readSettings();
  }
  if (section === 'integrations') integrationsOpened.value = true;
  if (section === 'sharing') sharingOpened.value = true;
  if (section === 'scheduling') schedulingOpened.value = true;
  if (section === 'landing') landingOpened.value = true;
  if (section === 'onboarding') onboardingOpened.value = true;
  if (section === 'images') imagesOpened.value = true;
}
function selectSection(section: AdminSection) {
  openSection(section);
  if (tab.value !== section) {
    tab.value = section;
    emit('section-changed', section);
  }
}
watch(() => props.initialSection, section => {
  const next = normalizeSection(section);
  openSection(next);
  tab.value = next;
});
const hasUnsaved = () => mailEditor.value?.dirty === true || githubEditor.value?.dirty === true || downloadsEditor.value?.dirty === true || wechatDraftEditor.value?.dirty === true || taskLinksEditor.value?.dirty === true || videoEditor.value?.dirty === true || imageEditor.value?.dirty === true || timezoneEditor.value?.dirty === true || landingEditor.value?.dirty === true;
async function save() {
  const entries: Array<{ editor: { dirty?: boolean; save: () => Promise<boolean> } | undefined; section: AdminSection; generation?: 'image' | 'video' }> = [
    { editor: mailEditor.value, section: 'registration' },
    { editor: githubEditor.value, section: 'integrations' },
    { editor: downloadsEditor.value, section: 'sharing' },
    { editor: taskLinksEditor.value, section: 'sharing' },
    { editor: wechatDraftEditor.value, section: 'sharing' },
    { editor: imageEditor.value, section: 'images', generation: 'image' },
    { editor: videoEditor.value, section: 'images', generation: 'video' },
    { editor: timezoneEditor.value, section: 'scheduling' },
    { editor: landingEditor.value, section: 'landing' },
  ];
  for (const entry of entries) {
    if (entry.editor?.dirty && !await entry.editor.save()) {
      selectSection(entry.section);
      if (entry.generation) selectGeneration(entry.generation);
      return false;
    }
  }
  return true;
}
function discard() {
  mailEditor.value?.discard();
  githubEditor.value?.discard();
  downloadsEditor.value?.discard();
  taskLinksEditor.value?.discard();
  wechatDraftEditor.value?.discard();
  imageEditor.value?.discard();
  videoEditor.value?.discard();
  timezoneEditor.value?.discard();
  landingEditor.value?.discard();
}
const draft = markRaw({
  hasUnsaved,
  getLabel: () => '平台管理',
  save,
  discard,
});
const guard = inject<{ register: (value: typeof draft) => void; unregister: (value: typeof draft) => void } | undefined>('d2DraftGuard', undefined);
guard?.register(draft);
defineExpose({ hasUnsaved, save, discard });
const items = ref<Account[]>([]), page = ref(1), total = ref(0), q = ref('');
const busy = ref(false), loading = ref(false), error = ref('');
const settings = ref<Settings>(), settingsError = ref(''), settingsNotice = ref('');
const bill = ref<Account>(), grant = ref<Account>(), amount = ref(''), reason = ref(''), grantError = ref('');
let grantKey: string|undefined;
let controller: AbortController|undefined;
let mounted = true;
watch([amount,reason], () => {grantKey=undefined;});

async function load() {
  controller?.abort();
  const request = controller = new AbortController();
  error.value=''; loading.value=true;
  try {
    const result = await platformRequest<{items:Account[];total:number}>(`/accounts?page=${page.value}&page_size=20&q=${encodeURIComponent(q.value)}`, {signal:request.signal});
    if (request.signal.aborted) return;
    items.value=result.items;total.value=result.total;
  } catch(e) { if (!request.signal.aborted) error.value=e instanceof Error?e.message:'读取用户失败'; }
  finally { if (!request.signal.aborted) loading.value=false; }
}
async function readSettings() {
  settingsError.value='';
  try { const result=await creditsApi.settings(); if (mounted) settings.value=result; }
  catch(e) { if (mounted) settingsError.value=e instanceof Error?e.message:'读取设置失败'; }
}
async function set(a: Account) {
  if (busy.value) return;
  busy.value=true;
  try {
    await platformRequest(`/accounts/${a.id}/platform-admin`, {method:'PATCH',body:JSON.stringify({version:a.platform_admin_version,is_platform_admin:!a.is_platform_admin})});
    if (mounted) await load();
  } catch(e) {
    error.value=e instanceof D2ApiError && e.code==='platform_admin_password_required'
      ? '不能撤销此账号的平台管理员权限。邮件已关闭，请先设立另一位可用密码登录的平台管理员。'
      : e instanceof Error ? e.message : '授权失败';
  }
  finally { busy.value=false; }
}
async function saveSettings() {
  if (!settings.value || busy.value) return;
  busy.value=true;settingsError.value=settingsNotice.value='';
  try { settings.value=await creditsApi.saveSettings(settings.value);settingsNotice.value='注册赠送已保存'; }
  catch(e) { settingsError.value=e instanceof Error?e.message:'保存失败'; }
  finally { busy.value=false; }
}
function openGrant(a: Account) {
  grant.value=a;amount.value=reason.value=grantError.value='';grantKey=undefined;
}
async function sendGrant() {
  const a=grant.value;
  if (!a || busy.value) return;
  if (!reason.value.trim() || !/^\d+(\.\d{1,6})?$/.test(amount.value) || Number(amount.value)<=0) {
    grantError.value='请填写正数积分和赠送原因。';
    return;
  }
  busy.value=true;grantError.value='';
  try {
    grantKey ??= Array.from(crypto.getRandomValues(new Uint8Array(16)),v=>v.toString(16).padStart(2,'0')).join('');
    await creditsApi.grant(a.id,amount.value,reason.value.trim(),grantKey);
    if (mounted) {grant.value=undefined;await load();}
  } catch(e) { grantError.value=e instanceof Error?e.message:'赠送失败'; }
  finally { busy.value=false; }
}
onMounted(() => { openSection(tab.value); });
onUnmounted(() => { guard?.unregister(draft); mounted = false; controller?.abort(); });
</script>

<template>
  <section class="accounts">
    <div class="platform-admin-header">
      <D2PageHeader title="平台管理">
        <template #actions>
          <span class="role-badge role-badge--admin">平台管理员 · 全局配置</span>
        </template>
      </D2PageHeader>
      <nav class="admin-subnav" aria-label="平台管理分区">
        <NButton size="small" :aria-pressed="tab==='users'" :quaternary="tab !== 'users'" :type="tab==='users'?'primary':'default'" @click="selectSection('users')">用户管理</NButton>
        <NButton size="small" :aria-pressed="tab==='registration'" :quaternary="tab !== 'registration'" :type="tab==='registration'?'primary':'default'" :class="{ 'has-unsaved-dot': mailEditor?.dirty }" @click="selectSection('registration')">注册与邀请</NButton>
        <NButton size="small" :aria-pressed="tab==='models'" :quaternary="tab !== 'models'" :type="tab==='models'?'primary':'default'" @click="selectSection('models')">官方模型</NButton>
        <NButton size="small" :aria-pressed="tab==='sharing'" :quaternary="tab !== 'sharing'" :type="tab==='sharing'?'primary':'default'" :class="{ 'has-unsaved-dot': downloadsEditor?.dirty || taskLinksEditor?.dirty || wechatDraftEditor?.dirty }" @click="selectSection('sharing')">任务分享与附件</NButton>
        <NButton size="small" :aria-pressed="tab==='integrations'" :quaternary="tab !== 'integrations'" :type="tab==='integrations'?'primary':'default'" :class="{ 'has-unsaved-dot': githubEditor?.dirty }" @click="selectSection('integrations')">插件集成</NButton>
        <NButton size="small" :aria-pressed="tab==='images'" :quaternary="tab !== 'images'" :type="tab==='images'?'primary':'default'" :class="{ 'has-unsaved-dot': imageEditor?.dirty || videoEditor?.dirty }" @click="selectSection('images')">默认插件</NButton>
        <NButton size="small" :aria-pressed="tab==='scheduling'" :quaternary="tab !== 'scheduling'" :type="tab==='scheduling'?'primary':'default'" :class="{ 'has-unsaved-dot': timezoneEditor?.dirty }" @click="selectSection('scheduling')">定时设置</NButton>
        <NButton size="small" :aria-pressed="tab==='landing'" :quaternary="tab !== 'landing'" :type="tab==='landing'?'primary':'default'" :class="{ 'has-unsaved-dot': landingEditor?.dirty }" @click="selectSection('landing')">落地页</NButton>
        <NButton size="small" :aria-pressed="tab==='onboarding'" :quaternary="tab !== 'onboarding'" :type="tab==='onboarding'?'primary':'default'" @click="selectSection('onboarding')">体验引导</NButton>
      </nav>
    </div>

    <PlatformTimezoneSettings v-if="schedulingOpened" v-show="tab==='scheduling'" ref="timezoneEditor" />
    <PlatformLandingPageSettings v-if="landingOpened" v-show="tab==='landing'" ref="landingEditor" />
    <PlatformOnboardingSettings v-if="onboardingOpened" v-show="tab==='onboarding'" />
    <OfficialModelsView v-if="tab==='models'"/>
    <nav v-if="tab==='images'" class="account-subnav" aria-label="默认插件类型">
      <NButton size="small" :aria-pressed="generationTab==='image'" :type="generationTab==='image'?'primary':'default'" :class="{ 'has-unsaved-dot': imageEditor?.dirty }" @click="selectGeneration('image')">文生图</NButton>
      <NButton size="small" :aria-pressed="generationTab==='video'" :type="generationTab==='video'?'primary':'default'" :class="{ 'has-unsaved-dot': videoEditor?.dirty }" @click="selectGeneration('video')">文生视频</NButton>
    </nav>
    <PlatformGenerationSettings v-if="imagesOpened" v-show="tab==='images' && generationTab==='image'" kind="image" ref="imageEditor" />
    <PlatformGenerationSettings v-if="videosOpened" v-show="tab==='images' && generationTab==='video'" kind="video" ref="videoEditor" />
    <div v-if="sharingOpened" v-show="tab==='sharing'" class="accounts-panel-stack">
      <PlatformTaskLinkSettings ref="taskLinksEditor" />
      <PlatformWechatDraftSettings ref="wechatDraftEditor" />
      <PlatformChannelDownloadSettings ref="downloadsEditor" />
    </div>
    <PlatformGithubOAuthSettings v-if="integrationsOpened" v-show="tab==='integrations'" ref="githubEditor" />

    <section v-if="registrationOpened" v-show="tab==='registration'" class="accounts-panel-stack registration-panel">
      <form v-if="settings" class="registration-setting-card" @submit.prevent="saveSettings">
        <div class="signup-bonus-copy">
          <label for="signup-bonus">新用户注册赠送积分</label>
          <span class="sub-desc">新用户首次注册成功后自动发放的官方模型初始积分额度</span>
        </div>
        <div class="signup-bonus-control">
          <NInput v-model:value="settings.signup_bonus" size="small" :input-props="{id:'signup-bonus'}" :disabled="busy" placeholder="0" />
          <span class="unit-label">积分</span>
          <NButton attr-type="submit" type="primary" size="small" :loading="busy">保存设置</NButton>
        </div>
      </form>
      <NAlert v-if="settingsError" type="error">{{settingsError}} <NButton text @click="readSettings">重新读取设置</NButton></NAlert>
      <NAlert v-if="settingsNotice" type="success">{{settingsNotice}}</NAlert>

      <PlatformReferralSettings />
      <PlatformMailSettings ref="mailEditor" />
    </section>

    <section v-if="tab==='users'" class="accounts-panel-stack">
      <div class="members-table-card">
        <div class="accounts-toolbar">
          <div class="search">
            <NInput v-model:value="q" size="small" clearable placeholder="搜索名称或邮箱" @keyup.enter="page=1;load()" @clear="q='';page=1;load()"/>
            <NButton size="small" secondary @click="page=1;load()">搜索</NButton>
          </div>
          <span class="neutral-pill tabular-num">共 {{ total }} 位用户</span>
        </div>

        <NAlert v-if="error" type="error" style="margin: 0 16px 12px;">{{error}} <NButton text @click="load">重新加载</NButton></NAlert>

        <div v-if="loading" class="accounts-empty-state">
          <p class="sub-desc">正在读取用户…</p>
        </div>
        <div v-else-if="!items.length && !error" class="accounts-empty-state">
          <NEmpty description="没有找到用户。" />
        </div>
        <template v-else-if="items.length">
          <div class="accounts-list-header">
            <span>用户</span>
            <span>平台角色</span>
            <span>积分余额</span>
            <span class="col-actions">操作</span>
          </div>
          <article v-for="a in items" :key="a.id" class="account-row">
            <div class="account-identity">
              <span class="account-avatar" aria-hidden="true">{{ (a.name || a.email || '?').slice(0, 1) }}</span>
              <div class="account-meta-text">
                <strong>{{a.name}}</strong>
                <p class="mono-text">{{a.email}}</p>
              </div>
            </div>
            <div class="account-role-col">
              <NTag v-if="a.is_platform_admin" type="success" size="small" round>平台管理员</NTag>
              <span v-else class="neutral-pill">普通用户</span>
            </div>
            <div class="account-credit-col">
              <span class="credit-pill tabular-num">{{a.credit_balance}} 积分</span>
            </div>
            <div class="table-action-btns">
              <NButton size="small" secondary @click="openGrant(a)">赠送积分</NButton>
              <NButton size="small" secondary @click="bill=a">查看账单</NButton>
              <NPopconfirm @positive-click="set(a)">
                <template #trigger>
                  <NButton size="small" :type="a.is_platform_admin ? 'warning' : 'default'" quaternary :disabled="busy">
                    {{a.is_platform_admin?'取消平台管理员':'设为平台管理员'}}
                  </NButton>
                </template>
                确定{{a.is_platform_admin?'撤销':'授予'}} {{a.name}} 的平台管理员资格？
              </NPopconfirm>
            </div>
          </article>
        </template>
      </div>
      <div v-if="total > 20" class="accounts-pagination">
        <NPagination :page="page" @update:page="v=>{page=v;load()}" :page-size="20" :item-count="total"/>
      </div>
    </section>

    <NDrawer :show="!!bill" :width="'min(1080px, 96vw)'" @update:show="show=>{if(!show) bill=undefined}">
      <NDrawerContent title="账户账单" closable>
        <MyCreditsView v-if="bill" :key="bill.id" :account-id="bill.id" :name="bill.name" admin @changed="load()"/>
      </NDrawerContent>
    </NDrawer>

    <NModal :show="!!grant" preset="card" :title="'赠送积分 · '+(grant?.name??'')" style="width:min(460px,95vw)"
      :closable="!busy" :mask-closable="!busy" :close-on-esc="!busy" @update:show="show=>{if(!show) grant=undefined}">
      <div v-if="grant" class="modal-body-stack">
        <div class="scope-notice-strip scope-notice-strip--subtle">
          <div class="grant-user-summary">
            <span class="mono-text">{{ grant.email }}</span>
            <span class="credit-pill tabular-num">当前余额 {{ grant.credit_balance }} 积分</span>
          </div>
        </div>
        <NAlert v-if="grantError" type="error">{{grantError}}</NAlert>
        <NForm label-placement="top" :disabled="busy">
          <NFormItem label="积分数量"><NInput v-model:value="amount" placeholder="例如：100" /></NFormItem>
          <NFormItem label="赠送原因"><NInput v-model:value="reason" maxlength="300" placeholder="填写本次积分调账或赠送说明" /></NFormItem>
        </NForm>
      </div>
      <template #footer>
        <div class="modal-footer-actions">
          <NButton :disabled="busy" @click="grant=undefined">取消</NButton>
          <NButton type="primary" :loading="busy" @click="sendGrant">确认赠送</NButton>
        </div>
      </template>
    </NModal>
  </section>
</template>

<style scoped>
.accounts {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.platform-admin-header {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.admin-subnav {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 4px;
}
.admin-subnav :deep(.n-button) {
  position: relative;
}
.admin-subnav :deep(.has-unsaved-dot)::after {
  content: '';
  position: absolute;
  top: 4px;
  right: 4px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--id-status-warning-dot);
}

.account-subnav { display: flex; flex-wrap: wrap; gap: 8px; }

.accounts-panel-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.registration-panel.accounts-panel-stack {
  width: 100%;
  max-width: 780px;
  gap: 12px;
}
.unit-label {
  font-size: 13px;
  color: var(--id-text-secondary);
}

.accounts-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--id-border-subtle);
}
.search {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 260px;
  max-width: 420px;
}
.search :deep(.n-input) {
  flex: 1;
}

.accounts-empty-state {
  padding: 36px 16px;
  display: flex;
  justify-content: center;
  align-items: center;
}
.accounts-list-header {
  display: grid;
  grid-template-columns: minmax(220px, 1.5fr) 120px 140px minmax(240px, 1.2fr);
  gap: 12px;
  align-items: center;
  padding: 10px 16px;
  background: var(--id-bg-canvas);
  border-bottom: 1px solid var(--id-border-subtle);
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-muted);
}
.account-row {
  display: grid;
  grid-template-columns: minmax(220px, 1.5fr) 120px 140px minmax(240px, 1.2fr);
  gap: 12px;
  align-items: center;
  padding: 13px 16px;
  border-bottom: 1px solid var(--id-border-hairline);
  transition: background-color 0.15s ease;
}
.account-row:last-child {
  border-bottom: none;
}
.account-row:hover {
  background: var(--id-bg-canvas);
}
.account-identity {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.account-avatar {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  color: var(--id-text-primary);
  font-size: 13px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  text-transform: uppercase;
}
.account-meta-text {
  min-width: 0;
}
.account-meta-text strong {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.account-meta-text p {
  margin: 2px 0 0 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.credit-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 9px;
  border-radius: var(--id-radius-sm);
  font-size: 12px;
  font-weight: 600;
  font-family: var(--id-font-mono);
  color: var(--id-text-primary);
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
}
.accounts-pagination {
  display: flex;
  justify-content: flex-end;
}
.grant-user-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  width: 100%;
}

@media (max-width: 900px) {
  .accounts-list-header {
    display: none;
  }
  .account-row {
    grid-template-columns: 1fr;
    gap: 10px;
  }
  .account-row .table-action-btns {
    justify-content: flex-start;
  }
}
</style>

<style scoped src="../components/workspace-settings-shared.css"></style>
<style scoped src="../components/registration-settings-cards.css"></style>
