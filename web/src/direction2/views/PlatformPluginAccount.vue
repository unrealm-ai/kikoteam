<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NCheckbox, NInput, NPopconfirm, NSelect, useMessage } from 'naive-ui';
import WechatCredentialHelp from '../components/WechatCredentialHelp.vue';
import { platformSettings } from '../api/platform-settings';
import { activeWorkspaceId, D2ApiError } from '../api/client';
import { pluginsApi, type AuthType, type Plugin, type PluginAccount, type ConnectionOwner } from '../api/capabilities';
import { t } from '../i18n';

const props = defineProps<{ employeeId: string; plugin: Plugin; versionId: string; canManage: boolean; allowSourceChange?: boolean }>();
const emit = defineEmits<{ account: [value: PluginAccount | undefined]; busy: [value: boolean]; dirty: [value: boolean] }>();
const message = useMessage();
const baselineName = ref('');
const account = ref<PluginAccount>();
const name = ref('');
const secret = ref('');
const appID = ref('');
const tenantTools=ref(''), tenantScopes=ref('');
const tenantEndpoint = ref(''), tenantIssuer = ref(''), tenantClient = ref(''), tenantSecret = ref('');
const officialProvider = computed(() => props.plugin.scope === 'official' ? props.plugin.endpoint : '');
const feishu = computed(() => officialProvider.value === 'https://mcp.feishu.cn/mcp');
const wechat = computed(() => officialProvider.value === 'https://api.weixin.qq.com/cgi-bin/draft/add');
const wechatEgress = ref(''), wechatSetupError = ref('');
watch(wechat, (enabled, _, cleanup) => {
  wechatEgress.value = ''; wechatSetupError.value = '';
  if (!enabled) return;
  const request = new AbortController();
  cleanup(() => request.abort());
  void platformSettings.wechatDraftSetup(request.signal).then(result => {
    if (!request.signal.aborted) wechatEgress.value = result.egress_ip;
  }).catch(() => {
    if (!request.signal.aborted) wechatSetupError.value = t('resources.pluginAccount.error.wechatEgressFailed');
  });
}, { immediate: true });
async function copyWechatIP() {
  try { await navigator.clipboard.writeText(wechatEgress.value); message.success(t('resources.pluginAccount.toast.egressCopied')); }
  catch { message.warning(t('resources.pluginAccount.toast.egressCopyFailed')); }
}
const crm = computed(() => officialProvider.value === 'https://open.fxiaoke.com/mcp');
const github = computed(() => officialProvider.value === 'https://api.githubcopilot.com/mcp/readonly');
const methods = computed(() => props.plugin.supported_auth_methods ?? [props.plugin.auth_type]);
const defaultMethod = computed(() => props.plugin.default_auth_method ?? props.plugin.auth_type);
const authMethod = ref<AuthType>(defaultMethod.value);
const methodChanged = computed(() => !!account.value && authMethod.value !== (account.value.auth_method ?? props.plugin.auth_type));
const connectionStatus = computed(() => account.value?.enabled && account.value.validated ? t('resources.pluginAccount.status.verified') : props.plugin.auth_type==='none' && account.value?.enabled ? t('resources.pluginAccount.status.pendingTools') : t('resources.pluginAccount.status.reauthRequired'));
const credentialLabel = computed(() => {
  if (github.value) return t('resources.pluginAccount.cred.githubPat');
  switch (officialProvider.value) {
    case 'https://mcp.feishu.cn/mcp': return t('resources.pluginAccount.cred.feishuSecret');
    case 'https://api.weixin.qq.com/cgi-bin/draft/add': return t('resources.pluginAccount.cred.wechatSecret');
    case 'https://mcp-gw.dingtalk.com/mserver': return t('resources.pluginAccount.cred.dingtalkTodoUrl');
    case 'https://mcp.tavily.com/mcp': return 'Tavily API Key';
    default: return t('resources.pluginAccount.cred.default');
  }
});
const replace = ref(false);
const source = ref<ConnectionOwner>('workspace'), revision = ref(0);
const pendingPrivate = ref(false), sharedAvailable = ref(false);
const showSourceOptions = computed(() => !!props.employeeId && props.plugin.auth_type !== 'none' && (!wechat.value || sharedAvailable.value));
const owner = computed(() => source.value==='agent' ? props.employeeId : '');
const oauth = computed(() => authMethod.value === 'oauth');
watch(authMethod, () => { secret.value = ''; replace.value = false; });
let consent: {source: ConnectionOwner; version: number} | undefined;
function refreshConsent(){if(consent)void load()}
window.addEventListener('focus',refreshConsent);
async function changeSource(value:ConnectionOwner){
  const current=epoch;
  saving.value=true;emit('busy',true);
  try {
    if (pendingPrivate.value && value === 'workspace') { await load(); return; }
    if (value === 'agent' && source.value === 'workspace') {
      let privateAccount: PluginAccount | undefined;
      try { privateAccount = await pluginsApi.account(activeWorkspaceId.value,props.employeeId,props.plugin.id,props.versionId); }
      catch(e) { if (!(e instanceof D2ApiError && e.status === 404)) throw e; }
      if (current !== epoch) return;
      if (!privateAccount?.enabled || !privateAccount.validated) {
        pendingPrivate.value = true;
        source.value = 'agent';
        account.value = privateAccount;
        authMethod.value = privateAccount?.auth_method ?? defaultMethod.value;
        name.value = privateAccount?.name ?? t('resources.pluginAccount.defaultName', { plugin: props.plugin.name });
        secret.value = ''; replace.value = false; error.value = '';
        emit('account', undefined);
        return;
      }
    }
    await pluginsApi.setSource(activeWorkspaceId.value,props.employeeId,props.plugin.id,props.versionId,value,revision.value);
    if(current===epoch)await load();
  }
  catch(e){if(current===epoch)error.value=e instanceof Error?e.message:t('resources.pluginAccount.error.switchFailed')}
  finally{saving.value=false;emit('busy',false)}
}
const ready=ref(false);
const loading = ref(false), saving = ref(false), error = ref('');
let epoch = 0;
let controller: AbortController | undefined;
const mustReplace = computed(() => !account.value || account.value.plugin_version_id !== props.versionId || !account.value.enabled || methodChanged.value);
async function load() {
  pendingPrivate.value = false; sharedAvailable.value = false;
  authMethod.value = defaultMethod.value;
  appID.value='';tenantTools.value='';tenantScopes.value='';tenantEndpoint.value='';tenantIssuer.value='';tenantClient.value='';tenantSecret.value='';
  const current = ++epoch; ready.value=false; name.value=''; controller?.abort(); loading.value = true; error.value = ''; account.value = undefined; secret.value = ''; replace.value = false; emit('account', undefined);
  const w = activeWorkspaceId.value;
  try {
    const selected = props.employeeId ? await pluginsApi.source(w,props.employeeId,props.plugin.id,props.versionId) : undefined;
    let a = selected ? selected.account : await pluginsApi.account(w,'',props.plugin.id,props.versionId);
    if (current !== epoch) return;
    if (wechat.value && selected) {
      sharedAvailable.value = selected.workspace_available ?? (selected.source === 'workspace' && !!a?.enabled && !!a.validated);
      if (!sharedAvailable.value && selected.source === 'workspace') {
        let privateAccount: PluginAccount | undefined;
        try { privateAccount = await pluginsApi.account(w,props.employeeId,props.plugin.id,props.versionId); }
        catch(e) { if (!(e instanceof D2ApiError && e.status === 404)) throw e; }
        if (current !== epoch) return;
        a = privateAccount;
        pendingPrivate.value = true;
      }
    }
    source.value=pendingPrivate.value ? 'agent' : selected?.source ?? 'workspace';revision.value=selected?.revision ?? 0;
    authMethod.value=a ? (a.auth_method ?? props.plugin.auth_type) : defaultMethod.value;
    if(a && consent && source.value===consent.source && a.version>consent.version)consent=undefined;
    ready.value=true;account.value = a; name.value = a?.name ?? t('resources.pluginAccount.defaultName', { plugin: props.plugin.name }); emit('account', a);
  } catch (e) {
    if (current === epoch) {
      if (!props.employeeId && e instanceof D2ApiError && e.status === 404) {ready.value=true;name.value = t('resources.pluginAccount.defaultName', { plugin: props.plugin.name });}
      else error.value = e instanceof Error ? e.message : t('resources.pluginAccount.error.loadFailed');
    }
  } finally { if (current === epoch) { baselineName.value = name.value; loading.value = false; } }
}
watch(() => [props.employeeId, props.plugin.id, props.versionId, activeWorkspaceId.value], () => { consent=undefined; void load(); }, { immediate: true });
watch(() => props.versionId, () => { secret.value = ''; });
watch(() => (pendingPrivate.value && (!wechat.value || sharedAvailable.value)) || !!secret.value || !!appID.value.trim() || replace.value || methodChanged.value || (ready.value && !loading.value && name.value !== baselineName.value), value => emit('dirty', value));
const needsAppID = computed(() => feishu.value || wechat.value);
const canSave = computed(() => (!wechat.value || !!wechatEgress.value) && (!(mustReplace.value || replace.value) || !needsAppID.value || !!appID.value.trim()) && props.canManage && ready.value && !loading.value && !saving.value && (wechat.value && mustReplace.value || !!name.value.trim()) && (oauth.value || authMethod.value === 'none' || (!(mustReplace.value || replace.value) || !!secret.value)));
async function save() {
  if (!canSave.value) return;
  const current = epoch; const w = activeWorkspaceId.value;
  saving.value = true; emit('busy', true); error.value = ''; controller = new AbortController();
  const timeout = setTimeout(() => controller?.abort(), 50000);
  try {
    if(oauth.value){
      const popup=window.open('about:blank','_blank');if(popup)popup.opener=null;
      try{const tenant=crm.value && tenantEndpoint.value.trim() ? { resource:tenantEndpoint.value.trim(), issuer:tenantIssuer.value.trim(), client_id:tenantClient.value.trim(),client_secret:tenantSecret.value, scopes:tenantScopes.value.trim(), read_tools:tenantTools.value.split(/[,\uff0c\s]+/).filter(Boolean) } : undefined;
      const {authorization_url}=await pluginsApi.authorize(w,owner.value,props.plugin.id,name.value.trim(),account.value?.version||0,props.versionId,tenant); tenantSecret.value='';
        if(current!==epoch){popup?.close();return}consent={source:source.value,version:account.value?.version ?? 0};if(popup)popup.location.replace(authorization_url);else window.location.assign(authorization_url)}
      catch(e){popup?.close();throw e}return;
    }
    const result = await pluginsApi.saveAccount(
      w, owner.value, props.plugin.id,
      { name: wechat.value && mustReplace.value ? '' : name.value.trim(), plugin_version_id: props.versionId, version: account.value?.version || 0, ...(methods.value.length > 1 ? {auth_method: authMethod.value} : {}), ...(authMethod.value !== 'none' && (mustReplace.value || replace.value) ? { secret: needsAppID.value ? JSON.stringify({app_id:appID.value.trim(),app_secret:secret.value}) : secret.value } : {}) },
      controller.signal
    );
    if (current !== epoch) return;
    if (pendingPrivate.value) {
      saving.value = false; emit('busy', false);
      await load();
    } else {
      account.value = result; name.value = result.name || name.value; baselineName.value = name.value; secret.value = ''; replace.value = false; emit('account', result);
    }
    message.success(t('resources.pluginAccount.toast.saved'));
  } catch (e) { if (current === epoch) error.value = e instanceof Error ? e.message : t('resources.pluginAccount.error.probeFailed'); }
  finally { clearTimeout(timeout); if (current === epoch) { saving.value = false; emit('busy', false); } }
}
async function revoke() {
  if (!account.value || saving.value || !props.canManage) return;
  const current = epoch; saving.value = true; emit('busy', true);
  try {
    await pluginsApi.revokeAccount(activeWorkspaceId.value, owner.value, props.plugin.id, account.value.version,props.versionId);
    if (current === epoch) { emit('account', undefined); await load(); message.success(t('resources.pluginAccount.toast.revoked')); }
  } catch (e) { if (current === epoch) { if(e instanceof D2ApiError && e.code==='upstream_revocation_unconfirmed') await load();error.value = e instanceof Error ? e.message : t('resources.pluginAccount.error.revokeFailed'); } }
  finally { saving.value = false; emit('busy', false); }
}
onUnmounted(() => { window.removeEventListener("focus",refreshConsent); ++epoch; controller?.abort(); secret.value = ''; emit('busy', false); emit('dirty', false); });
</script>

<template>
  <div class="resource-fieldset">
    <div class="resource-fieldset-head">
      <strong>{{ plugin.auth_type==='none'?t('resources.tools.heading'):employeeId ? t('resources.pluginAccount.heading.active') : t('resources.pluginAccount.heading.shared') }}</strong>
      <span v-if="account" class="status-pill" :class="account.enabled && account.validated ? 'status-pill--success' : 'status-pill--warning'">
        <span class="status-dot" :class="account.enabled && account.validated ? 'dot--success' : 'dot--warning'"></span>
        <span>{{ connectionStatus }}</span>
      </span>
    </div>
    <NSelect v-if="showSourceOptions" :aria-label="t('resources.pluginAccount.source.aria')" :value="source" :virtual-scroll="false" :options="[{label:t('resources.pluginAccount.source.workspace'),value:'workspace'},{label:t('resources.pluginAccount.source.agent'),value:'agent'}]" :disabled="allowSourceChange===false || !canManage || loading || saving" @update:value="changeSource" />
    <p v-if="plugin.auth_type!=='none' && !wechat" class="resource-hint-sm">{{ source==='workspace' ? t('resources.pluginAccount.source.workspaceHint') : t('resources.pluginAccount.source.agentHint') }}</p>
    <NAlert v-if="wechat" :type="wechatEgress ? 'info' : 'warning'">
      <WechatCredentialHelp />
      <p v-if="wechatEgress"><code>{{ wechatEgress }}</code> <NButton size="tiny" secondary @click="copyWechatIP">{{ t('resources.pluginAccount.action.copyEgress') }}</NButton></p>
      <p v-else>{{ wechatSetupError || t('resources.pluginAccount.wechat.egressPending') }}</p>
    </NAlert>
    <p v-if="pendingPrivate && (!wechat || sharedAvailable)" class="resource-hint-sm">{{ t('resources.pluginAccount.pendingPrivateHint') }}</p>
    <label v-if="methods.length > 1" class="resource-form-label">{{ t('resources.common.authMethod') }}
      <select v-model="authMethod" :aria-label="t('resources.common.authMethod')" :disabled="!canManage || !ready || loading || saving">
        <option v-for="method in methods" :key="method" :value="method">{{ method==='bearer' ? t('resources.auth.pat') : t('resources.auth.oauthWeb') }}</option>
      </select>
    </label>
    <p v-if="github && oauth" class="resource-hint-sm">{{ t('resources.pluginAccount.oauth.githubHint') }}</p>
    <p v-else-if="oauth && plugin.oauth">{{ t('resources.pluginAccount.oauth.info', { issuer: plugin.oauth.issuer, scopes: plugin.oauth.scopes || t('resources.pluginAccount.oauth.defaultScopes') }) }}</p>
    <p v-if="methodChanged && source==='workspace'" class="resource-hint-sm">{{ t('resources.pluginAccount.methodChangedWarning', { count: account?.agent_count ?? 0 }) }}</p>
    <p v-if="account?.external_account">{{ t('resources.pluginAccount.externalAccount', { account: account.external_account }) }}</p>
    <p v-if="account?.granted_scopes">{{ t('resources.pluginAccount.grantedScopes', { scopes: account.granted_scopes }) }}</p>
    <p v-if="loading" class="resource-hint-sm">{{ t('resources.pluginAccount.loading') }}</p>
    <NAlert v-if="error" type="error" class="resource-alert">
      {{ error }}
      <NButton v-if="!account && !saving" size="small" style="margin-left: 8px;" @click="load">{{ t('common.action.reload') }}</NButton>
    </NAlert>
    <div v-if="account" class="resource-details-box">
      <div class="resource-detail-row">
        <span class="resource-detail-lbl">{{ t('resources.pluginAccount.field.name') }}</span>
        <span class="resource-detail-val">{{ account.name }}</span>
      </div>
      <div v-if="methods.length > 1" class="resource-detail-row">
        <span class="resource-detail-lbl">{{ t('resources.pluginAccount.field.savedAuthMethod') }}</span>
        <span class="resource-detail-val">{{ (account.auth_method ?? plugin.auth_type) === 'oauth' ? t('resources.auth.oauthWeb') : t('resources.auth.pat') }}</span>
      </div>
      <div class="resource-detail-row">
        <span class="resource-detail-lbl">{{ t('resources.pluginAccount.field.probeResult') }}</span>
        <span class="resource-detail-val tabular-num">{{ connectionStatus }}<template v-if="account.validated">{{ t('resources.pluginAccount.visibleToolsSuffix', { count: account.tools.length }) }}</template></span>
      </div>
    </div>
    <div v-if="canManage" style="display: flex; flex-direction: column; gap: 10px;">
      <label v-if="plugin.auth_type!=='none' && (!wechat || !mustReplace)" class="resource-form-label">
        {{ t('resources.pluginAccount.field.name') }}
        <NInput v-model:value="name" :disabled="saving || loading" />
      </label>
      <div v-if="account && !mustReplace && !oauth && plugin.auth_type !== 'none'">
        <NCheckbox v-model:checked="replace" :disabled="saving">{{ t('resources.pluginAccount.action.replaceCredential') }}</NCheckbox>
      </div>
      <label v-if="!oauth && plugin.auth_type !== 'none' && (mustReplace || replace) && needsAppID" class="resource-form-label">
        {{ wechat ? t('resources.pluginAccount.field.wechatAppId') : t('resources.pluginAccount.field.feishuAppId') }}
        <NInput v-model:value="appID" :input-props="{ 'aria-label': wechat ? t('resources.pluginAccount.field.wechatAppId') : t('resources.pluginAccount.field.feishuAppId') }" :disabled="saving" />
      </label>
      <label v-if="!oauth && plugin.auth_type !== 'none' && (mustReplace || replace)" class="resource-form-label">
        {{ credentialLabel }}<template v-if="!wechat">{{ t('resources.pluginAccount.writeOnlySuffix') }}</template>
        <NInput v-model:value="secret" type="password" autocomplete="new-password" :disabled="saving" />
      </label>
      <NAlert v-if="mustReplace && account && !methodChanged" type="warning">{{ oauth ? t('resources.pluginAccount.warning.reauth') : t('resources.pluginAccount.warning.reprovideCred') }}</NAlert>
      <template v-if="crm">
        <p class="resource-hint-sm">{{ t('resources.pluginAccount.crm.hint') }}</p>
        <label class="resource-form-label">{{ t('resources.pluginAccount.crm.endpoint') }}<NInput v-model:value="tenantEndpoint" :placeholder="t('resources.pluginAccount.crm.endpointPlaceholder')" /></label>
        <template v-if="tenantEndpoint">
          <label class="resource-form-label">{{ t('resources.pluginAccount.crm.issuer') }}<NInput v-model:value="tenantIssuer" /></label>
          <label class="resource-form-label">{{ t('resources.pluginAccount.crm.readTools') }}<NInput v-model:value="tenantTools" /></label>
          <label class="resource-form-label">{{ t('resources.common.clientId') }}<NInput v-model:value="tenantClient" /></label>
          <label class="resource-form-label">{{ t('resources.pluginAccount.crm.scopes') }}<NInput v-model:value="tenantScopes" /></label>
          <label class="resource-form-label">{{ t('resources.pluginAccount.crm.clientSecret') }}<NInput v-model:value="tenantSecret" type="password" autocomplete="new-password" /></label>
        </template>
      </template>
      <div class="resource-actions">
        <NButton type="primary" secondary size="small" :loading="saving" :disabled="!canSave" @click="save">{{ github && oauth ? t('resources.pluginAccount.action.authorizeGithub') : oauth ? (source==='workspace'?t('resources.pluginAccount.action.connectShared'):t('resources.pluginAccount.action.connectDedicated')) : plugin.auth_type==='none'?t('resources.pluginAccount.action.rediscoverTools'):(source==='workspace'?t('resources.pluginAccount.action.saveShared'):t('resources.pluginAccount.action.saveAccount')) }}</NButton>
        <NPopconfirm v-if="account?.enabled" @positive-click="revoke">
          <template #trigger>
            <NButton size="small" type="error" quaternary :disabled="saving">{{ t('resources.pluginAccount.action.revoke') }}</NButton>
          </template>
          {{ source==='workspace' ? t('resources.pluginAccount.confirmRevokeShared') : t('resources.pluginAccount.confirmRevokeDedicated') }}
        </NPopconfirm>
      </div>
    </div>
  </div>
</template>

<style src="../styles/platform-resources.css"></style>
