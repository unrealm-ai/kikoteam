<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue';
import {NInput, NAlert, NButton, NDrawer, NDrawerContent, NSelect, NPagination, NPopconfirm, useMessage} from 'naive-ui';
import {activeWorkspaceId} from '../api/client';
import {agentsApi, type Agent} from '../api/agents';
import {allPages,isWechatOfficialPlugin} from '../api/capabilities';
import {catalogApi, versionOf, type Kind, type Item, type Use} from '../api/resource-catalog';
import AssignmentTarget from './ResourceAssignmentTarget.vue';
import { t } from '../i18n';

const props = defineProps<{kind:Kind; item:Item; canManage:boolean; platformAdmin:boolean}>();
const emit = defineEmits<{close:[]; changed:[]}>();
const workspace = activeWorkspaceId.value;
const official = computed(() => props.item.scope === 'official');
const pin = computed(() => versionOf(props.item));
const officialClient=ref(""),officialSecret=ref("");
const pinnedPlugin = computed(() => 'version_id' in props.item ? props.item : undefined);
const employeeAccountsOnly = computed(() => !!pinnedPlugin.value && isWechatOfficialPlugin(pinnedPlugin.value));
const pinnedSkill = computed(() => 'current_version' in props.item ? props.item.current_version : undefined);
const agents = ref<Agent[]>([]), officials = ref<Item[]>([]), destination = ref('');
const uses = ref<Use[]>([]), page = ref(1), total = ref(0);
const busy = ref(false), loading = ref(true), error = ref(''), message = useMessage();
const statusLabels = computed<Record<string,string>>(() => ({
  assigned: t('resources.catalog.status.assigned'),
  already_assigned: t('resources.catalog.status.alreadyAssigned'),
  plugin_authorization_required: t('resources.catalog.status.pluginAuthRequired'),
  plugin_tools_required: t('resources.catalog.status.pluginToolsRequired'),
  package_version_conflict: t('resources.catalog.status.packageConflict'),
  plugin_tool_changed: t('resources.catalog.status.toolChanged'),
  skill_unavailable: t('resources.skills.error.unavailable'),
  plugin_unavailable: t('resources.catalog.status.pluginUnavailable'),
  not_found: t('resources.catalog.status.notFound'),
}));
type Target = {key:number; agent_id:string; package_id:string; package_version:number; status:string; pending:boolean; dirty:boolean};
let key = 0;
function newTarget():Target {return {key:++key,agent_id:'',package_id:'',package_version:0,status:'',pending:false,dirty:false};}
const targets = ref<Target[]>([newTarget()]);
const editingAccount = computed(() => targets.value.some(t => t.pending || t.dirty));
const submitted = (t:Target) => t.status === 'assigned' || t.status === 'already_assigned';
const pendingTargets = computed(() => targets.value.filter(t => !submitted(t)));
const assignable = computed(() => pendingTargets.value.length > 0 && pendingTargets.value.every(t => t.package_id && t.package_version)
  && new Set(pendingTargets.value.map(t => t.package_id)).size === pendingTargets.value.length);
let useRequest = 0;
async function loadUses() {
  if (!props.canManage || employeeAccountsOnly.value) return;
  const request = ++useRequest;
  const result = await catalogApi.uses(workspace, props.kind, props.item.id, page.value);
  if (request === useRequest) { uses.value = result.items; total.value = result.total; }
}
function explain(e:unknown) {error.value = e instanceof Error ? e.message : t('resources.catalog.error.retryAction');}
async function load() {
  loading.value = true; error.value = '';
  try {
    await Promise.all([
      props.canManage && !employeeAccountsOnly.value && allPages(n => agentsApi.list(workspace,n)).then(v => {agents.value=v;}),
      props.platformAdmin && props.canManage && !official.value && allPages(n => catalogApi.officials(props.kind,n)).then(v => {officials.value=v;}),
      loadUses()
    ]);
  } catch (e) {explain(e);} finally {loading.value=false;}
}
onMounted(load);
watch(page, () => {void loadUses().catch(explain);});
watch(pin, () => {targets.value=[newTarget()];});
async function act(action:()=>Promise<unknown>, success:string) {
  if (busy.value) return;
  busy.value=true; error.value='';
  try {await action(); message.success(success); emit('changed'); emit('close');}
  catch(e) {explain(e);} finally {busy.value=false;}
}
const copy = () => act(() => catalogApi.copy(workspace,props.kind,props.item.id,pin.value),t('resources.catalog.toast.copied'));
const publish = () => act(() => catalogApi.publish(workspace,props.kind,props.item,pin.value,officials.value.find(i=>i.id===destination.value),pinnedPlugin.value?.oauth?{issuer:pinnedPlugin.value.oauth.issuer,resource:pinnedPlugin.value.oauth.resource ?? pinnedPlugin.value.endpoint,scopes:pinnedPlugin.value.oauth.scopes,client_id:officialClient.value,client_secret:officialSecret.value}:undefined),t('resources.catalog.toast.published'));
const listing = () => act(() => catalogApi.state(props.kind,props.item,{listed:props.item.listed===false}),t('resources.catalog.toast.listingUpdated'));
const toggle = () => act(() => catalogApi.state(props.kind,props.item,{enabled:!props.item.enabled}),t('resources.catalog.toast.statusUpdated'));
const archive = () => act(() => catalogApi.archive(workspace,props.kind,props.item),t('resources.catalog.toast.archived'));
async function assign() {
  if (employeeAccountsOnly.value || !assignable.value || busy.value || editingAccount.value) return;
  busy.value=true; error.value='';
  try {
    const payload=pendingTargets.value.map(({agent_id,package_id,package_version}) => ({agent_id,package_id,package_version}));
    const result=await catalogApi.assign(workspace,props.kind,props.item.id,pin.value,payload);
    for (const target of targets.value) {
      const match=result.items.find(r => r.package_id===target.package_id && r.agent_id===target.agent_id);
      if (match) target.status=match.status;
    }
    emit('changed'); await loadUses();
  } catch(e) {explain(e);} finally {busy.value=false;}
}
function close() {
  if (!busy.value && !targets.value.some(t=>t.pending) && (!editingAccount.value || window.confirm(t('resources.catalog.confirm.discardAccount')))) emit('close');
}
</script>
<template>
  <NDrawer :show="true" width="min(620px,95vw)" :mask-closable="!busy" @update:show="v => {if(!v)close()}">
    <NDrawerContent :title="item.name" closable>
      <div class="catalog-sections">
        <NAlert v-if="error" type="error">{{error}} <NButton size="tiny" @click="load">{{ t('common.action.reload') }}</NButton></NAlert>
        <p v-if="pinnedSkill || pinnedPlugin">{{ t('resources.catalog.latestVersion', { version: pinnedSkill?.sequence ?? pinnedPlugin?.definition_version ?? '' }) }}</p>
        <details v-if="pinnedSkill"><summary>{{ t('resources.catalog.versionFiles', { count: pinnedSkill.manifest.files.length }) }}</summary>
          <ul><li v-for="file in pinnedSkill.manifest.files" :key="file.path">{{file.path}} · {{file.size}} B</li></ul>
        </details>
        <section v-if="canManage && !employeeAccountsOnly">
          <h4>{{ t('resources.catalog.boundPackages') }}</h4>
          <p v-if="!uses.length && !loading">{{ t('resources.catalog.noBindings') }}</p>
          <ul v-else><li v-for="use in uses" :key="use.package_id">{{use.agent_name}} · {{use.package_name}} · {{use.enabled?t('common.state.enabled'):t('common.state.disabled')}}
            <small v-if="kind==='plugin'">{{use.account_ready?t('common.state.connected'):t('resources.common.pendingConnection')}}</small>
          </li></ul>
          <NPagination v-if="total>20" v-model:page="page" :item-count="total" :page-size="20"/>
        </section>
        <p v-if="canManage && employeeAccountsOnly">{{ t('resources.catalog.wechatOnlyHint') }}</p>
        <section v-if="canManage && !employeeAccountsOnly && item.enabled && item.listed !== false && !loading">
          <h4>{{ t('resources.catalog.assignTitle') }}</h4>
          <fieldset v-for="target in targets" :key="target.key" :disabled="busy || submitted(target)">
            <AssignmentTarget :agents="agents" :kind="kind" :plugin="pinnedPlugin" :pin="pin" :workspace="workspace"
              :locked="busy || submitted(target)" @target="v=>Object.assign(target,v,{status:''})"
              @busy="v=>target.pending=v" @dirty="v=>target.dirty=v"/>
            <p v-if="target.status" role="status">{{statusLabels[target.status] || target.status}}</p>
            <NButton v-if="targets.length>1 && !submitted(target)" size="tiny" :disabled="busy || target.pending || target.dirty" @click="targets=targets.filter(t=>t.key!==target.key)">{{ t('resources.catalog.action.removeTarget') }}</NButton>
          </fieldset>
          <div class="resource-actions"><NButton :disabled="busy || targets.length>=100" @click="targets.push(newTarget())">{{ t('resources.catalog.action.addTarget') }}</NButton>
            <NButton type="primary" :loading="busy" :disabled="!assignable || editingAccount" @click="assign">{{ t('resources.catalog.action.confirmAssign') }}</NButton></div>
        </section>
        <section v-if="!loading" class="catalog-sections">
          <NButton v-if="canManage && official && !employeeAccountsOnly && item.enabled && item.listed!==false" :disabled="busy" @click="copy">{{ t('resources.catalog.action.copyToWorkspace') }}</NButton>
          <template v-if="platformAdmin && canManage && !official && item.enabled">
            <label class="resource-form-label">{{ t('resources.catalog.publish.label') }}
              <NSelect v-model:value="destination" :options="[{label:t('resources.catalog.publish.newOfficial'),value:''},...officials.map(i=>({label:i.name,value:i.id}))]"/>
            </label>
            <template v-if="pinnedPlugin?.auth_type==='oauth'"><label>{{ t('resources.catalog.publish.oauthClientId') }}<NInput v-model:value="officialClient" /></label><label>{{ t('resources.catalog.publish.oauthClientSecret') }}<NInput v-model:value="officialSecret" type="password" autocomplete="new-password" /></label></template>
            <NPopconfirm @positive-click="publish">
              <template #trigger><NButton :disabled="busy">{{ t('resources.catalog.action.publishLatest') }}</NButton></template>{{ t('resources.catalog.confirm.publish') }}
            </NPopconfirm>
          </template>
          <template v-if="platformAdmin && official">
            <NButton :disabled="busy" @click="listing">{{ item.listed===false ? t('resources.catalog.action.listOfficial') : t('resources.catalog.action.unlistOfficial') }}</NButton>
            <NPopconfirm @positive-click="toggle">
              <template #trigger><NButton :disabled="busy">{{ item.enabled ? t('resources.catalog.action.disableOfficial') : t('resources.catalog.action.enableOfficial') }}</NButton></template>{{ t('resources.catalog.confirm.toggleOfficial') }}
            </NPopconfirm>
          </template>
          <NPopconfirm v-if="canManage && !official" @positive-click="archive">
            <template #trigger><NButton :disabled="busy">{{ t('resources.catalog.action.archive') }}</NButton></template>{{ t('resources.catalog.confirm.archive') }}
          </NPopconfirm>
        </section>
      </div>
    </NDrawerContent>
  </NDrawer>
</template>
<style scoped>
.catalog-sections,fieldset{display:grid;gap:14px}fieldset{margin:10px 0;padding:12px;border:1px solid var(--border-subtle,#ddd);border-radius:8px}
h4{margin:0 0 8px}ul{padding-left:20px}small{display:block;overflow-wrap:anywhere}
</style>
