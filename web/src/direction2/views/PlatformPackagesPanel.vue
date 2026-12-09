<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  NAlert, NButton, NCheckbox, NDrawer, NDrawerContent,
  NForm, NFormItem, NInput, NSelect, NPagination, NSkeleton, NTag, useMessage
} from 'naive-ui';
import { activeWorkspaceId, D2ApiError } from '../api/client';
import { platformRequest } from '../api/platform';
import {
  packagesApi, defaultTriggerScope, defaultConversationScope, skillsApi, pluginsApi, allPages, workspacePath,
  isWechatOfficialPlugin as isWechat, wechatAccountsPath, type WechatAccount, type CapabilityPackage, type PackageInput, type Skill, type Plugin, type PluginAccount, type Page, xiaohongshuPath, type XiaohongshuBinding, type XiaohongshuAccountSelection
} from '../api/capabilities';
import { useResourcePanel, useDraftClose } from '../composables/useResourcePanel';
import { triggersApi, triggerLabel, type Trigger } from '../api/triggers';
import PlatformSelectedSubjects from '../components/PlatformSelectedSubjects.vue';
import WorkScopeFields from '../components/WorkScopeFields.vue';
import PluginToolList from '../components/PluginToolList.vue';
import PackageEditorSections from '../components/PackageEditorSections.vue';
import PackageSceneRules from '../components/PackageSceneRules.vue';
import type { UsageSelector } from '../api/agent-usage';
import PlatformPluginAccount from './PlatformPluginAccount.vue';
import PlatformXiaohongshuAccount from './PlatformXiaohongshuAccount.vue';
import PlatformWechatAccounts from './PlatformWechatAccounts.vue';
import { t } from '../i18n';

const props = withDefaults(defineProps<{ employeeId?: string; employeeCanManage?: boolean | undefined }>(), { employeeId: '', employeeCanManage: undefined });
const message = useMessage();
const { items, loading, error, page, total, canManage: workspaceCanManage, load } = useResourcePanel(() => t('resources.packages.panelLabel'), (w, p, s) => packagesApi.list(w, props.employeeId, p, s));
const canManage = computed(() => props.employeeId && props.employeeCanManage !== undefined ? props.employeeCanManage : workspaceCanManage.value);
const show = ref(false), saving = ref(false), busyAccounts = ref<Record<string, boolean>>({}), resourcesLoading = ref(false), formError = ref(''), resourcesError = ref('');
const existing = ref<CapabilityPackage>();
const dirtyAccounts = ref<Record<string, boolean>>({});
const fresh = (): PackageInput => ({
  name: '',
  description: '',
  enabled: true,
  work_scope: {mode:'inherit',employee_ids:[]},
  trigger_scope: {...defaultTriggerScope(),enabled:true},
  conversation_scope: defaultConversationScope(true),
  scope: { mode: 'inherit_with_blacklist', allow_member_ids: [], deny_member_ids: [], allow: [], deny: [] },
  skills: [],
  plugins: []
});
const form = ref(fresh());
const baseline = ref('');
const dirty = computed(() => JSON.stringify(form.value) !== baseline.value || xhsChanged() || wechatChanged() || Object.values(dirtyAccounts.value).some(Boolean));
const busy = computed(() => saving.value || wechatImporting.value || Object.values(busyAccounts.value).some(Boolean));
const selectorDenied = ref(false);
function scopeList(side: 'allow' | 'deny'): UsageSelector[] {
  return [...(form.value.scope[side] || []), ...form.value.scope[`${side}_member_ids`].map(id => ({ channel: 'web' as const, kind: 'user' as const, id }))];
}
const triggers = ref<Trigger[]>([]);
const triggerOptions = computed(() => {
  const opts = triggers.value.map(item => ({ label: triggerLabel(item), value: item.id }));
  for (const id of [...form.value.trigger_scope.allow_trigger_ids, ...form.value.trigger_scope.deny_trigger_ids]) {
    if (!opts.some(o => o.value === id)) opts.push({ label: t('resources.packages.unavailableId', { id }), value: id });
  }
  return opts;
});
const skills = ref<Skill[]>([]), plugins = ref<Plugin[]>([]), members = ref<{ id: string; name: string; email: string; status: string }[]>([]), templates = ref<CapabilityPackage[]>([]);
const templateID = ref<string | null>(null);
const xhsPluginID = 'official-xiaohongshu';
const wechatAdded = ref(false);
const wechatSelection = ref<string[]>([]);
const wechatBefore = ref<string[]>([]);
const wechatChanged = () => JSON.stringify(wechatSelection.value) !== JSON.stringify(wechatBefore.value);
const wechatLegacyPin = computed(() => props.employeeId ? form.value.plugins.find(pin => plugins.value.some(p => p.id === pin.plugin_id && isWechat(p))) : undefined);
const otherPlugins = computed(() => form.value.plugins.filter(pin => pin !== wechatLegacyPin.value));
const wechatRebind = ref(false), wechatImporting = ref(false), wechatError = ref('');
async function addToLegacyWechat() {
  const pin = wechatLegacyPin.value;
  if (!pin || wechatImporting.value || !props.employeeId) return;
  const current = epoch, w = activeWorkspaceId.value, agent = props.employeeId;
  wechatImporting.value = true; wechatError.value = '';
  try {
    const account = await platformRequest<WechatAccount>(wechatAccountsPath(w,agent) + '/import-private',
      { method:'POST', body:JSON.stringify({plugin_version_id:pin.version_id}) });
    if (current !== epoch || w !== activeWorkspaceId.value || agent !== props.employeeId) return;
    wechatSelection.value = [account.id]; wechatRebind.value = true;
  } catch (e) {
    if (current !== epoch) return;
    if (e instanceof D2ApiError && ['wechat_legacy_not_private','wechat_legacy_unavailable'].includes(e.code)) {
      wechatRebind.value = true;
      wechatError.value = t('resources.packages.wechat.legacyKept');
    } else wechatError.value = e instanceof Error ? e.message : t('resources.packages.wechat.legacyReadFailed');
  } finally { if (current === epoch) wechatImporting.value = false; }
}
function removeWechat() {
  const pin = wechatLegacyPin.value;
  if (pin) form.value.plugins = form.value.plugins.filter(p => p !== pin);
  wechatAdded.value = false; wechatSelection.value = []; wechatRebind.value = false; wechatError.value = '';
}
const xhsAccounts = ref<XiaohongshuBinding[]>();
const xhsAdded = ref(false);
const xhsScanPending = ref(false);
const xhsSelection = ref<XiaohongshuAccountSelection[]>([]);
const xhsBefore = ref<XiaohongshuAccountSelection[]>([]);
const xhsChanged = () => JSON.stringify(xhsSelection.value) !== JSON.stringify(xhsBefore.value);
const accounts = ref<Record<string, PluginAccount | undefined>>({});
const skillPins = ref<Record<string,string>>({}), pluginPins = ref<Record<string,string>>({});
const skillNumbers = ref<Record<string,number>>({}), pluginVersions = ref<Record<string,Plugin>>({});
const preparing = ref('');
const upgradeReady = computed(() => !busy.value && !dirty.value && canManage.value && !!existing.value && !!props.employeeId);
function selectedPlugin(id:string, version:string) {
  return preparing.value === id ? pluginDefinition(id) : pluginVersions.value[version];
}
async function boundResource<T>(request:Promise<T>) {
  try {return await request;} catch(e) {if(e instanceof D2ApiError && e.status===404)return; throw e;}
}
let epoch = 0;
let controller: AbortController | undefined;
function discard() { wechatRebind.value = false; wechatImporting.value = false; wechatError.value = ''; wechatAdded.value = false; wechatSelection.value = []; wechatBefore.value = []; xhsAdded.value = false; xhsSelection.value = []; xhsBefore.value = []; xhsAccounts.value = undefined; preparing.value = ''; show.value = false; ++epoch; controller?.abort(); formError.value = ''; accounts.value = {}; busyAccounts.value = {}; dirtyAccounts.value = {}; }
async function loadResources() {
  const current = epoch, w = activeWorkspaceId.value;
  controller?.abort(); controller = new AbortController(); const signal = controller.signal;
  resourcesLoading.value = true; resourcesError.value = '';
  skills.value = []; plugins.value = []; members.value = []; triggers.value = [];
  try {
    const [s, p, m, tmpl, tr, packs, xhs] = await Promise.all([
      allPages(n => skillsApi.list(w, n, signal)),
      allPages(n => pluginsApi.list(w, n, signal)),
      props.employeeId ? Promise.resolve([]) : allPages(n => platformRequest<Page<{ id: string; name: string; email: string; status: string }>>(`${workspacePath(w)}/members?page=${n}&page_size=20`, { signal })),
      props.employeeId ? allPages(n => packagesApi.list(w, '', n, signal)) : Promise.resolve([]),
      props.employeeId && canManage.value ? triggersApi.list(w, props.employeeId, signal) : Promise.resolve({ items: [] }),
      props.employeeId ? allPages(n => packagesApi.list(w, props.employeeId, n, signal)) : Promise.resolve([]),
      props.employeeId && canManage.value
        ? platformRequest<XiaohongshuBinding[]>(xiaohongshuPath(w,props.employeeId) + '/bindings',{signal}).then(v => Array.isArray(v) ? v : undefined).catch(() => undefined)
        : Promise.resolve(undefined)
    ]);
    if (current !== epoch || w !== activeWorkspaceId.value) return;
    const boundSkills = form.value.skills.filter(b => !s.some(def => def.id===b.skill_id));
    const boundPlugins = form.value.plugins.filter(b => !p.some(def => def.id===b.plugin_id));
    const [extraSkills,extraPlugins]=await Promise.all([
      Promise.all(boundSkills.map(b=>boundResource(skillsApi.get(w,b.skill_id,signal)))),
      Promise.all(boundPlugins.map(b=>boundResource(pluginsApi.get(w,b.plugin_id,signal))))
    ]);
    for(const def of extraSkills) if(def) s.push(def);
    for(const def of extraPlugins) if(def) p.push(def);
    const skillBindings=Object.fromEntries(packs.flatMap(pack=>pack.skills.map(b=>[b.skill_id,b.version_id])));
    const pluginBindings=Object.fromEntries(packs.flatMap(pack=>pack.plugins.map(b=>[b.plugin_id,b.version_id])));
    const numbers:Record<string,number>={}, versions:Record<string,Plugin>={};
    await Promise.all([
      ...s.map(async def=>{
        numbers[def.current_version_id]=def.current_version.sequence;
        const pin=skillBindings[def.id] || form.value.skills.find(b=>b.skill_id===def.id)?.version_id;
        if(pin && pin!==def.current_version_id) for(const v of (await skillsApi.versions(w,def.id)).items) numbers[v.id]=v.sequence;
      }),
      ...p.map(async def=>{
        versions[def.version_id]=def;
        const pin=pluginBindings[def.id] || form.value.plugins.find(b=>b.plugin_id===def.id)?.version_id;
        if(pin && pin!==def.version_id) for(const v of (await pluginsApi.versions(w,def.id)).items) versions[v.version_id]=v;
      })
    ]);
    if(current!==epoch || signal.aborted)return;
    skillPins.value=skillBindings; pluginPins.value=pluginBindings; skillNumbers.value=numbers; pluginVersions.value=versions;
    xhsAccounts.value = xhs; skills.value = s; plugins.value = p; members.value = m; templates.value = tmpl; triggers.value = tr.items;
  } catch (e) { if (current === epoch) resourcesError.value = e instanceof Error ? e.message : t('resources.packages.error.loadResourcesFailed'); }
  finally { if (current === epoch) resourcesLoading.value = false; }
}
function onlyGroupSelectors(scope: CapabilityPackage['conversation_scope']) {
  if (!scope) return scope;
  return {
    ...scope,
    group: {
      ...scope.group,
      allow: scope.group.allow.filter(ref => ref.kind === 'group'),
      deny: scope.group.deny.filter(ref => ref.kind === 'group'),
    },
  };
}
function open(item?: CapabilityPackage) {
  discard(); selectorDenied.value = false; existing.value = item;
  wechatBefore.value = [...(item?.wechat_binding_ids || [])];
  wechatSelection.value = [...wechatBefore.value];
  wechatAdded.value = wechatSelection.value.length > 0;
  xhsBefore.value = (item?.xiaohongshu_binding_ids || []).map(binding_id => ({binding_id}));
  xhsSelection.value = [...xhsBefore.value];
  xhsAdded.value = xhsSelection.value.length > 0;
  form.value = item ? JSON.parse(JSON.stringify({ name: item.name, description: item.description, enabled: item.enabled, scope: item.scope, work_scope:item.work_scope, conversation_scope:onlyGroupSelectors(item.conversation_scope), trigger_scope: item.trigger_scope || defaultTriggerScope(), skills: item.skills, plugins: item.plugins })) : fresh();
  baseline.value = JSON.stringify(form.value); show.value = true; void loadResources();
}
const skillDefinition = (id: string) => skills.value.find(s => s.id === id);
const pluginDefinition = (id: string) => plugins.value.find(p => p.id === id);
async function upgrade(kind:'skill'|'plugin',id:string,from:string,to:string) {
  const pack=existing.value;
  if(!upgradeReady.value || !pack)return;
  const current=epoch,w=activeWorkspaceId.value,a=props.employeeId;
  saving.value=true; formError.value='';
  try {
    await packagesApi.upgrade(w,a,kind,id,from,to);
    const updated=await packagesApi.get(w,a,pack.id);
    if(current!==epoch)return;
    open(updated);
    message.success(t('resources.packages.toast.upgraded'));
    await load();
  }catch(e){if(current===epoch)formError.value=e instanceof Error?e.message:t('resources.packages.error.upgradeFailed');}
  finally{saving.value=false;}
}
const addSkillID = ref<string | null>(null), addPluginID = ref<string | null>(null);
function addSkill(id: string | null) {
  if (!id) return;
  const s = skills.value.find(i => i.id === id);
  if (!s || form.value.skills.some(i => i.skill_id === id)) return;
  form.value.skills.push({ skill_id: id, version_id: skillPins.value[id] || s.current_version_id });
  addSkillID.value = null;
}
function addPlugin(id: string | null) {
  if (!id) return;
  if (id === xhsPluginID) { xhsAdded.value = true; addPluginID.value = null; return; }
  const p = plugins.value.find(i => i.id === id);
  if (!p || form.value.plugins.some(i => i.plugin_id === id)) return;
  if (props.employeeId && isWechat(p)) { wechatAdded.value = true; addPluginID.value = null; return; }
  form.value.plugins.push({ plugin_id: id, version_id: pluginPins.value[id] || p.version_id });
  addPluginID.value = null;
}
const invalidBindings = computed(() => form.value.skills.some(b => !skills.value.some(s => s.id === b.skill_id)) || form.value.plugins.some(b => !plugins.value.some(p => p.id === b.plugin_id)));
const referencesChanged = computed(() => !existing.value || JSON.stringify(form.value.skills) !== JSON.stringify(existing.value.skills) || JSON.stringify(form.value.plugins) !== JSON.stringify(existing.value.plugins) || (!existing.value.enabled && form.value.enabled));
const canSave = computed(() => canManage.value && !selectorDenied.value && (!existing.value || dirty.value) && !xhsScanPending.value && !busy.value && !Object.values(dirtyAccounts.value).some(Boolean) && !resourcesLoading.value && !resourcesError.value && (!referencesChanged.value || !invalidBindings.value) && !!form.value.name.trim());
async function save() {
  if (!canSave.value) return false;
  const current = epoch, w = activeWorkspaceId.value;
  saving.value = true; formError.value = '';
  try {
    const switchesWechat = !!wechatLegacyPin.value && wechatRebind.value && wechatSelection.value.length > 0;
    const plugins = switchesWechat ? otherPlugins.value : form.value.plugins;
    await packagesApi.save(w, props.employeeId, { ...form.value, plugins, name: form.value.name.trim(), ...(xhsChanged() ? {xiaohongshu_accounts: xhsSelection.value} : {}), ...(wechatChanged() ? {wechat_binding_ids: wechatSelection.value} : {}) }, existing.value);
    if (current !== epoch || w !== activeWorkspaceId.value) return false;
    discard(); message.success(t('resources.packages.toast.saved')); await load(); return true;
  } catch (e) { if (current === epoch) formError.value = e instanceof Error ? e.message : t('resources.common.saveFailed'); return false; }
  finally { saving.value = false; }
}
const close = useDraftClose(() => t('resources.packages.draftLabel'), show, dirty, busy, discard, save, () => canSave.value);
function copyTemplate() {
  const tmpl = templates.value.find(item => item.id === templateID.value);
  if (!tmpl || busy.value) return;
  form.value = {
    name: tmpl.name,
    description: tmpl.description,
    enabled: tmpl.enabled,
    scope: JSON.parse(JSON.stringify(tmpl.scope)),
    ...(tmpl.work_scope ? {work_scope: JSON.parse(JSON.stringify(tmpl.work_scope))} : {}),
    conversation_scope: tmpl.conversation_scope ? JSON.parse(JSON.stringify(onlyGroupSelectors(tmpl.conversation_scope))) : null,
    trigger_scope: JSON.parse(JSON.stringify(tmpl.trigger_scope || defaultTriggerScope())),
    skills: tmpl.skills.map(b => ({ skill_id: b.skill_id, version_id: skillPins.value[b.skill_id] || skillDefinition(b.skill_id)?.current_version_id || b.version_id })),
    plugins: tmpl.plugins.map(b => ({ plugin_id: b.plugin_id, version_id: pluginPins.value[b.plugin_id] || pluginDefinition(b.plugin_id)?.version_id || b.version_id }))
  };
  accounts.value = {};
  void loadResources();
  message.info(t('resources.packages.toast.templateCopied'));
}
defineExpose({ hasOpenEditor: () => show.value });

watch(() => props.employeeId, () => { discard(); page.value = 1; void load(); });
watch(activeWorkspaceId, () => { discard(); saving.value = false; });
onUnmounted(discard);
</script>

<template>
  <section class="platform-resources" :class="{ 'employee-packages': employeeId }">
    <div class="resource-toolbar">
      <div class="resource-toolbar-copy">
        <p class="resource-hint">
          <template v-if="employeeId"><strong>{{ t('resources.packages.hintLead') }}</strong>{{ t('resources.packages.hintEmployeeBody') }}</template>
          <template v-else>{{ t('resources.packages.hintTemplate') }}</template>
        </p>
        <p v-if="employeeId" class="resource-hint-sm">{{ t('resources.packages.hintRuntimeEmployee') }}</p>
      </div>
      <NButton v-if="canManage" type="primary" size="small" @click="open()">{{ employeeId ? t('resources.packages.action.create') : t('resources.packages.action.createTemplate') }}</NButton>
    </div>

    <NAlert v-if="!employeeId" type="info">{{ t('resources.packages.alertTemplateRuntime') }}</NAlert>

    <div v-if="loading" class="resource-loading">
      <div v-for="n in 3" :key="'pkg-sk-' + n" class="resource-skeleton-card">
        <NSkeleton text style="width: 55%; height: 18px;" />
        <NSkeleton style="height: 60px; border-radius: 6px;" />
        <NSkeleton text style="width: 80%; height: 22px;" />
      </div>
    </div>
    <NAlert v-else-if="error" type="error">
      {{ error }}
      <NButton size="small" style="margin-left: 8px;" @click="load">{{ t('common.action.retry') }}</NButton>
    </NAlert>
    <template v-else>
      <p v-if="!items.length" class="resource-empty">{{ t('resources.packages.empty') }}</p>
      <div v-else class="resource-grid">
        <article
          v-for="item in items"
          :key="item.id"
          class="resource-card"
          :class="{ 'is-disabled': !item.enabled }"
        >
          <template v-if="employeeId">
            <header class="package-card-header">
              <div class="package-card-title">
                <h4 class="resource-card-title">{{ item.name }}</h4>
                <NTag size="tiny" :type="item.enabled ? 'success' : 'default'">{{ item.enabled ? t('common.state.enabled') : t('common.state.disabled') }}</NTag>
              </div>
              <NButton size="tiny" secondary @click="open(item)">{{ canManage ? t('resources.packages.action.configure') : t('resources.packages.action.view') }}</NButton>
            </header>
            <p class="resource-desc">{{ item.description || t('resources.packages.noDescription') }}</p>
            <div class="package-card-chips">
              <span>{{ t('resources.packages.chip.skills', { count: item.skills.length }) }}</span>
              <span>{{ t('resources.packages.chip.plugins', { count: item.plugins.length + (item.xiaohongshu_binding_ids?.length ? 1 : 0) + (item.wechat_binding_ids?.length ? 1 : 0) }) }}</span>
              <span>{{ t('resources.packages.chip.configVersion', { version: item.version }) }}</span>
              <span v-if="item.conversation_scope">{{ t('resources.packages.chip.scenes', { scenes: [item.conversation_scope.private.enabled && t('resources.scenes.private'), item.conversation_scope.group.enabled && t('resources.scenes.group'), item.trigger_scope?.enabled !== false && t('resources.scenes.trigger')].filter(Boolean).join(' / ') || t('resources.packages.chip.scenesOff') }) }}</span>
              <span v-else>{{ t('resources.packages.chip.legacyScope') }}</span>
            </div>
          </template>
          <template v-else>
            <header class="resource-card-header">
              <div class="resource-title-group">
                <div class="resource-title-row">
                  <h4 class="resource-card-title" :title="item.name">{{ item.name }}</h4>
                  <span class="mono-pill tabular-num">{{ t('common.unit.version', { version: item.version }) }}</span>
                </div>
                <div class="resource-badges-row">
                  <span class="neutral-pill tabular-num">{{ t('resources.packages.badge.skills', { count: item.skills.length }) }}</span>
                  <span class="neutral-pill tabular-num">{{ t('resources.toolbar.countPlugins', { count: item.plugins.length }) }}</span>
                </div>
              </div>
              <span class="status-pill" :class="item.enabled ? 'status-pill--success' : 'status-pill--muted'">
                <span class="status-dot" :class="item.enabled ? 'dot--success' : 'dot--muted'"></span>
                <span>{{ item.enabled ? t('common.state.enabled') : t('common.state.disabled') }}</span>
              </span>
            </header>

            <p class="resource-desc">{{ item.description || t('resources.packages.noDescription') }}</p>

            <footer class="resource-card-footer">
              <span class="resource-hint-sm tabular-num">{{ t('resources.packages.chip.configVersion', { version: item.version }) }}</span>
              <div class="resource-actions">
                <NButton size="tiny" secondary @click="open(item)">{{ canManage ? t('resources.packages.action.configure') : t('resources.packages.action.view') }}</NButton>
              </div>
            </footer>
          </template>
        </article>
      </div>
      <div v-if="total > 20" class="resource-pagination">
        <NPagination v-model:page="page" :page-size="20" :item-count="total" />
      </div>
    </template>

    <NDrawer :show="show" :width="employeeId ? 'min(640px, 95vw)' : 'min(820px,96vw)'" :mask-closable="!busy" :close-on-esc="!busy" @update:show="open => { if (!open) close(); }">
      <NDrawerContent :class="{ 'employee-package-drawer': employeeId }">
        <template #header>
          <div class="resource-heading">
            <strong>{{ existing ? t('resources.packages.action.configure') : employeeId ? t('resources.packages.action.create') : t('resources.packages.action.createTemplate') }}<template v-if="employeeId && existing"> · {{ existing.name }}</template></strong>
            <NButton size="small" quaternary :disabled="busy" @click="close">{{ t('common.action.close') }}</NButton>
          </div>
        </template>

        <p v-if="resourcesLoading" class="resource-hint-sm" style="margin-bottom: 12px;">{{ t('resources.packages.loadingResources') }}</p>
        <NAlert v-if="resourcesError" type="error" class="resource-alert">
          {{ resourcesError }}
          <NButton size="small" style="margin-left: 8px;" @click="loadResources">{{ t('common.action.retry') }}</NButton>
        </NAlert>
        <NAlert v-if="!resourcesLoading && invalidBindings" type="error" class="resource-alert">{{ t('resources.packages.invalidBindingsAlert') }}</NAlert>

        <div v-if="employeeId && !existing && templates.length && canManage" class="resource-fieldset package-template">
          <div class="resource-fieldset-head">
            <strong>{{ t('resources.packages.template.title') }}</strong>
          </div>
          <div class="resource-inline-row">
            <NSelect v-model:value="templateID" :disabled="busy" :options="templates.map(tmpl => ({ label: tmpl.name, value: tmpl.id }))" :placeholder="t('resources.packages.template.placeholder')" style="flex: 1; min-width: 200px;" />
            <NButton size="small" secondary :disabled="!templateID || busy" @click="copyTemplate">{{ t('resources.packages.template.apply') }}</NButton>
          </div>
          <p class="resource-hint-sm">{{ t('resources.packages.template.hint') }}</p>
        </div>

        <NForm label-placement="top" :disabled="!canManage || busy || resourcesLoading">
          <PackageEditorSections :employee="!!employeeId">
            <template #basics>
              <NFormItem :label="t('resources.packages.form.name')"><NInput v-model:value="form.name" :disabled="!!existing?.assistant_tool_set" :maxlength="100" /></NFormItem>
              <NFormItem :label="t('resources.common.description')"><NInput v-model:value="form.description" :disabled="!!existing?.assistant_tool_set" :maxlength="2000" /></NFormItem>
              <div class="package-enabled">
                <NCheckbox v-model:checked="form.enabled">{{ t('resources.packages.form.enabled') }}</NCheckbox>
              </div>
            </template>

            <template #scope>
              <PackageSceneRules :workspace="activeWorkspaceId" :employee-id="employeeId" :conversation="form.conversation_scope" :trigger="form.trigger_scope" :disabled="busy || !canManage || selectorDenied || resourcesLoading" :trigger-options="triggerOptions" :members="members" @update:conversation="v=>form.conversation_scope=v" @update:trigger="v=>form.trigger_scope=v" @revoked="selectorDenied=true; formError=t('resources.packages.error.selectorRevoked')" />
              <WorkScopeFields :workspace="activeWorkspaceId" :employee="employeeId" :scope="form.work_scope" :disabled="busy || !canManage" @update="scope=>form.work_scope=scope"/>
              <fieldset v-if="!form.conversation_scope" class="resource-fieldset">
                <legend>{{ t('resources.packages.legacy.legend') }}</legend>
                <p class="resource-hint-sm">{{ t('resources.packages.legacy.hint', { mode: form.scope.mode === 'inherit_with_blacklist' ? t('resources.packages.legacy.modeInherit') : t('resources.packages.legacy.modeWhitelist') }) }}</p>
                <template v-for="side in (['allow','deny'] as const)" :key="side">
                  <h4 class="resource-subhead">{{ side==='allow' ? t('resources.packages.legacy.allowHeading') : t('resources.packages.legacy.denyHeading') }}</h4>
                  <PlatformSelectedSubjects v-if="employeeId" :workspace="activeWorkspaceId" :employee-id="employeeId" :items="scopeList(side)" purpose="capability" disabled />
                  <pre v-else>{{scopeList(side)}}</pre>
                </template>
              </fieldset>
            </template>

            <template #resources>
              <NAlert v-if="existing?.assistant_tool_set" type="info">
                <strong v-if="existing.assistant_tool_set === 'demo'">{{ t('resources.packages.builtin.demoNotice') }}</strong>
                <template v-else>{{ t('resources.packages.builtin.platformNotice') }}</template>
                <ul v-if="existing.assistant_tools?.length">
                  <li v-for="tool in existing.assistant_tools" :key="tool.name"><code>{{tool.name}}</code>{{ t('resources.common.colon') }}{{tool.description}}</li>
                </ul>
              </NAlert>
              <template v-else>
              <fieldset class="resource-fieldset package-resource-set">
                <legend>{{ t('resources.packages.section.skills') }}</legend>
                <div v-for="(b, index) in form.skills" :key="b.skill_id" class="resource-fieldset">
                  <div class="resource-fieldset-head">
                    <strong>{{ skills.find(s => s.id === b.skill_id)?.name || b.skill_id }}</strong>
                    <NButton v-if="canManage" size="tiny" type="error" quaternary :disabled="busy" @click="form.skills.splice(index, 1)">{{ t('resources.packages.action.removeSkill') }}</NButton>
                  </div>
                  <p class="resource-hint-sm">{{ skillNumbers[b.version_id] ? t('resources.packages.currentVersion', { version: skillNumbers[b.version_id]! }) : t('resources.packages.resourceUnavailable') }} {{ skillDefinition(b.skill_id)?.listed === false ? t('resources.packages.unlistedSuffix') : '' }}</p>
                  <NButton v-if="employeeId && existing && canManage && skillDefinition(b.skill_id)?.enabled && b.version_id !== skillDefinition(b.skill_id)?.current_version_id" size="tiny" secondary :disabled="!upgradeReady || !existing.skills.some(pin=>pin.skill_id===b.skill_id)" @click="upgrade('skill',b.skill_id,b.version_id,skillDefinition(b.skill_id)!.current_version_id)">{{ t('resources.packages.action.upgradeTo', { version: skillDefinition(b.skill_id)!.current_version.sequence }) }}</NButton>
                </div>
                <NSelect v-if="canManage" v-model:value="addSkillID" :options="skills.filter(s => s.enabled && s.listed !== false && !form.skills.some(b => b.skill_id === s.id)).map(s => ({ label: s.scope === 'official' ? t('resources.packages.optionOfficial', { name: s.name }) : t('resources.packages.optionWorkspace', { name: s.name }), value: s.id }))" :placeholder="t('resources.packages.action.addSkillPlaceholder')" @update:value="addSkill" />
              </fieldset>

              <fieldset class="resource-fieldset package-resource-set">
                <legend>{{ t('resources.tabs.plugins') }}</legend>
                <div v-for="b in otherPlugins" :key="b.plugin_id" class="resource-fieldset">
                  <div class="resource-fieldset-head">
                    <strong>{{ plugins.find(p => p.id === b.plugin_id)?.name || b.plugin_id }}</strong>
                    <NButton v-if="canManage" size="tiny" type="error" quaternary :disabled="busy" @click="form.plugins = form.plugins.filter(pin => pin !== b)">{{ t('resources.packages.action.removePlugin') }}</NButton>
                  </div>
                  <p class="resource-hint-sm">{{ pluginVersions[b.version_id] ? t('resources.packages.currentVersion', { version: pluginVersions[b.version_id]?.definition_version ?? '' }) : t('resources.packages.resourceUnavailable') }} {{ pluginDefinition(b.plugin_id)?.listed === false ? t('resources.packages.unlistedSuffix') : '' }}</p>
                  <template v-if="employeeId && existing && canManage && pluginDefinition(b.plugin_id)?.enabled && b.version_id !== pluginDefinition(b.plugin_id)?.version_id">
                    <NButton v-if="preparing!==b.plugin_id" size="tiny" secondary :disabled="!upgradeReady || !existing.plugins.some(pin=>pin.plugin_id===b.plugin_id)" @click="preparing=b.plugin_id">{{ t('resources.packages.action.upgradeTo', { version: pluginDefinition(b.plugin_id)!.definition_version }) }}</NButton>
                    <div v-else>
                      <p>{{ pluginDefinition(b.plugin_id)!.auth_type === 'none' ? t('resources.packages.upgradeConfirmNoAuth') : t('resources.packages.upgradeConfirmWithAuth') }}</p>
                      <NButton size="small" type="primary" :disabled="!upgradeReady" @click="upgrade('plugin',b.plugin_id,b.version_id,pluginDefinition(b.plugin_id)!.version_id)">{{ t('resources.packages.action.confirmUpgrade') }}</NButton>
                      <NButton size="small" quaternary :disabled="busy || dirty" @click="preparing=''">{{ t('resources.packages.action.cancelUpgrade') }}</NButton>
                    </div>
                  </template>
                  <PlatformPluginAccount
                    v-if="employeeId && !resourcesLoading && selectedPlugin(b.plugin_id,b.version_id)"
                    :key="`${employeeId}:${b.plugin_id}`"
                    :employee-id="employeeId"
                    :plugin="selectedPlugin(b.plugin_id,b.version_id)!"
                    :allow-source-change="preparing!==b.plugin_id"
                    :version-id="selectedPlugin(b.plugin_id,b.version_id)!.version_id"
                    :can-manage="canManage && !saving"
                    @account="value => accounts[b.plugin_id] = value"
                    @busy="value => busyAccounts[b.plugin_id] = value"
                    @dirty="value => dirtyAccounts[b.plugin_id] = value"
                  />
                  <PluginToolList v-if="employeeId" :account="accounts[b.plugin_id]" />
                </div>
                <div v-if="wechatAdded || wechatLegacyPin" class="resource-fieldset">
                  <div class="resource-fieldset-head">
                    <strong>{{ t('common.channel.wechat') }}</strong>
                    <NButton v-if="canManage" size="tiny" type="error" quaternary :disabled="busy" @click="removeWechat">{{ t('resources.packages.action.removePlugin') }}</NButton>
                  </div>
                  <p v-if="wechatLegacyPin && !wechatRebind" class="resource-hint-sm">{{ t('resources.packages.wechat.legacyNote') }}</p>
                  <p v-if="wechatError" class="resource-hint-sm" role="status">{{ wechatError }}</p>
                  <NButton v-if="wechatLegacyPin && !wechatRebind && canManage" size="small" :loading="wechatImporting" :disabled="busy" @click="addToLegacyWechat">{{ t('resources.packages.wechat.addAccount') }}</NButton>
                  <PlatformWechatAccounts v-if="employeeId && canManage && (!wechatLegacyPin || wechatRebind)" v-model="wechatSelection" :workspace-id="activeWorkspaceId"
                    :employee-id="employeeId" :disabled="saving" :start-adding="wechatRebind" @busy="busyAccounts.wechat = $event" @dirty="dirtyAccounts.wechat = $event" />
                  <p v-else-if="!canManage && !wechatLegacyPin" class="resource-hint-sm">{{ t('resources.packages.wechat.boundCount', { count: wechatSelection.length }) }}</p>
                </div>
                <div v-if="xhsAdded" class="resource-fieldset">
                  <div class="resource-fieldset-head">
                    <strong>{{ t('common.channel.xiaohongshu') }}</strong>
                    <NButton v-if="canManage" size="tiny" type="error" quaternary :disabled="busy" @click="xhsAdded=false; xhsSelection=[]">{{ t('resources.packages.action.removePlugin') }}</NButton>
                  </div>
                  <PlatformXiaohongshuAccount v-if="xhsAccounts" v-model="xhsSelection" :workspace-id="activeWorkspaceId"
                    :employee-id="employeeId" :accounts="xhsAccounts" :disabled="saving" @scan-pending="xhsScanPending = $event" />
                  <p v-else class="resource-hint-sm">{{ t('resources.packages.xhs.boundCount', { count: xhsSelection.length }) }}</p>
                </div>
                <NSelect v-if="canManage" v-model:value="addPluginID" :virtual-scroll="plugins.length > 30"
                  :options="[...plugins.filter(p => p.enabled && p.listed !== false && !form.plugins.some(b => b.plugin_id === p.id) && (!isWechat(p) || (!!employeeId && !wechatAdded && !wechatLegacyPin))).map(p => ({ label: p.scope === 'official' ? t('resources.packages.optionOfficial', { name: p.name }) : t('resources.packages.optionWorkspace', { name: p.name }), value: p.id })), ...(xhsAccounts && !xhsAdded ? [{ label: t('resources.packages.optionOfficial', { name: t('common.channel.xiaohongshu') }), value: xhsPluginID }] : [])]"
                  :placeholder="t('resources.packages.action.addPluginPlaceholder')" @update:value="addPlugin" />
              </fieldset>
              </template>
            </template>
          </PackageEditorSections>
        </NForm>

        <NAlert v-if="formError" class="resource-alert" type="error">
          {{ formError }}
          <p style="margin: 4px 0 0 0;">{{ t('resources.packages.conflictHint') }}</p>
        </NAlert>
        <template #footer>
          <div class="resource-drawer-footer" style="align-items: center;">
            <span v-if="canManage && Object.values(dirtyAccounts).some(Boolean)" class="resource-hint-sm" style="margin-right: auto; color: var(--id-status-warning);">
              {{ t('resources.packages.dirtyAccountsHint') }}
            </span>
            <NButton v-if="canManage" type="primary" :loading="saving" :disabled="!canSave" @click="save">{{ t('resources.packages.action.save') }}</NButton>
          </div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </section>
</template>

<style src="../styles/platform-resources.css"></style>

<style scoped>
.employee-packages {
  padding: 16px 0 0;
}
.employee-packages .resource-toolbar {
  flex-direction: row;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
  background: var(--id-bg-subtle);
  border-radius: var(--id-radius-md);
}
.employee-packages .resource-hint,
.employee-packages .resource-desc {
  font-size: 12px;
  line-height: 1.5;
}
.employee-packages .resource-grid,
.employee-packages .resource-loading {
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
}
.employee-packages .resource-card,
.employee-packages .resource-skeleton-card {
  padding: 14px 16px;
  gap: 8px;
}
.employee-packages .resource-card:hover { box-shadow: none; }
.employee-packages .resource-card.is-disabled {
  opacity: .68;
  background: var(--id-bg-subtle);
}
.package-card-header,
.package-card-title,
.package-card-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.package-card-header {
  justify-content: space-between;
  gap: 12px;
}
.package-card-chips { margin-top: 2px; }
.package-card-chips span {
  padding: 3px 9px;
  background: var(--id-bg-muted);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-sm);
  color: var(--id-text-secondary);
  font: 500 12px/1.5 var(--id-font-mono);
  font-variant-numeric: tabular-nums;
}
.employee-packages .resource-empty {
  padding: 24px;
  border: 1px dashed var(--id-border-strong);
  background: var(--id-bg-subtle);
  color: var(--id-text-secondary);
}
.package-enabled { margin-bottom: 16px; }
.employee-package-drawer .package-enabled { margin: 0; }
.employee-package-drawer .resource-heading strong {
  min-width: 0;
  overflow-wrap: anywhere;
}
.employee-package-drawer :deep(fieldset) { min-width: 0; }
.employee-package-drawer .resource-fieldset {
  margin-bottom: 0;
  padding: 10px 12px;
  border-radius: var(--id-radius-md);
}
.employee-package-drawer .resource-fieldset-head { overflow-wrap: anywhere; }
.employee-package-drawer .package-template {
  margin-bottom: 16px;
  background: var(--id-bg-subtle);
}
.employee-package-drawer .package-resource-set {
  padding: 0;
  border: 0;
}
.employee-package-drawer .package-resource-set > legend { padding: 0 0 6px; }
</style>
