<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NEmpty, NInput, NModal } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { wecomContactsApi, type WecomContact, type WecomVerification } from '../api/wecom-contacts';
import type { FeishuRules } from '../api/feishu';
import { formatDateTime, t } from '../i18n';
const props=defineProps<{workspace:string;employeeId:string;identity:string;disabled:boolean;confirmed:boolean;directoryView?:boolean;access?:FeishuRules['access']}>();
const emit=defineEmits<{'update:access':[value:FeishuRules['access']];revoked:[]}>();
const query=ref(''),error=ref(''),pollError=ref(''),busy=ref(false),searched=ref(false),limited=ref(false),rows=ref<WecomContact[]>([]),verification=ref<WecomVerification|null>(null),now=ref(Date.now());
let generation=0,controller=new AbortController();const requests=new Map<string,string>();
const timer=setInterval(()=>now.value=Date.now(),1000);
let pollTimer: ReturnType<typeof setInterval> | undefined;
watch(() => props.directoryView && verification.value?.status === 'pending', active => {
  clearInterval(pollTimer);
  if (active) pollTimer = setInterval(() => { if (!busy.value) void refresh(); }, 3000);
});
function closeVerification() {
  ++generation;
  controller.abort();
  controller = new AbortController();
  verification.value = null;
  pollError.value = '';
  busy.value = false;
}
const pending=computed(()=>verification.value?.status==='pending'&&Date.parse(verification.value.expires_at)>now.value);
const writable=computed(()=>!props.disabled&&props.confirmed&&!busy.value);
function reset(){++generation;controller.abort();controller=new AbortController();rows.value=[];verification.value=null;error.value='';pollError.value='';query.value='';busy.value=false;searched.value=false;limited.value=false;requests.clear();}
watch(()=>[props.workspace,props.employeeId,props.identity,props.confirmed,props.disabled],reset);
function applyVerification(value: WecomVerification) {
  pollError.value = '';
  if (value.status === 'pending' && !(Date.parse(value.expires_at) > Date.now())) {
    value = {...value, status:'expired', code:undefined};
  }
  verification.value = value;
  rows.value = rows.value.map(row => row.search_user_id === value.search_user_id ? {
    ...row, verification_status: value.status, verification_id: value.id,
    callback_user_id: value.status === 'verified' ? value.callback_user_id : undefined
  } : row);
  if (value.status !== 'pending') requests.delete(value.search_user_id);
}
watch([verification, now], () => {
  const value = verification.value;
  if (value?.status === 'pending' && !pending.value) applyVerification({...value, status:'expired', code:undefined});
});
function fail(e:unknown){error.value=e instanceof Error?e.message:t('channels.wecomContacts.actionFailed');rows.value=[];verification.value=null;pollError.value='';if(e instanceof D2ApiError&&[401,403].includes(e.status))emit('revoked');}
async function search(){if(!writable.value||!query.value.trim())return;const g=++generation;controller.abort();controller=new AbortController();busy.value=true;error.value='';rows.value=[];verification.value=null;try{const v=await wecomContactsApi.search(props.workspace,props.employeeId,query.value.trim(),controller.signal);if(g!==generation)return;rows.value=v.items;limited.value=v.limited;searched.value=true;}catch(e){if(g===generation)fail(e);}finally{if(g===generation)busy.value=false;}}
async function verify(row:WecomContact){if(!writable.value)return;const g=generation;busy.value=true;error.value='';try{let value:WecomVerification;if(row.verification_id&&row.verification_status==='pending')value=await wecomContactsApi.status(props.workspace,props.employeeId,row.verification_id,controller.signal);else{let id=requests.get(row.search_user_id);if(!id){id=crypto.randomUUID();requests.set(row.search_user_id,id);}value=await wecomContactsApi.start(props.workspace,props.employeeId,row.search_user_id,id,controller.signal);}if(g===generation)applyVerification(value);}catch(e){if(g===generation){error.value=e instanceof Error?e.message:t('channels.wecomContacts.createCodeFailed');error.value+=t('channels.wecomContacts.createCodeUncertainSuffix');if(e instanceof D2ApiError&&[401,403].includes(e.status))fail(e);}}finally{if(g===generation)busy.value=false;}}
async function refresh(cancel=false) {
  const previous=verification.value;
  if(!writable.value || !previous)return;
  const g=generation;
  busy.value=true;error.value='';
  try {
    const value=await (cancel?wecomContactsApi.cancel:wecomContactsApi.status)(props.workspace,props.employeeId,previous.id,controller.signal);
    if(g!==generation)return;
    if(value.id!==previous.id || value.search_user_id!==previous.search_user_id) {
      fail(new Error(t('channels.wecomContacts.identityChanged')));
      return;
    }
    applyVerification(value);
  } catch(e) {
    if(g!==generation)return;
    const detail=e instanceof Error?e.message:t('channels.wecomContacts.requestIncomplete');
    if(e instanceof TypeError || e instanceof DOMException && e.name==='TimeoutError' ||
       e instanceof D2ApiError && (e.status>=500 || e.status===408 || e.status===429)) {
      pollError.value = cancel
        ? t(props.directoryView ? 'channels.wecomContacts.cancelUncertainContinue' : 'channels.wecomContacts.cancelUncertainCheck', { detail })
        : t(props.directoryView ? 'channels.wecomContacts.statusUncertainContinue' : 'channels.wecomContacts.statusUncertainRetry', { detail });
    } else fail(e);
  } finally {
    if(g===generation)busy.value=false;
  }
}
function add(row:WecomContact,allow:boolean){if(!props.access||!writable.value||row.verification_status!=='verified'||!row.callback_user_id||(allow&&props.access?.mode!=='allowlist'))return;const key=allow?'allow_ids':'deny_ids';emit('update:access',{...props.access,[key]:[...new Set([...props.access[key],row.callback_user_id])]});}
onUnmounted(()=>{reset();clearInterval(timer);clearInterval(pollTimer);});
</script>
<template>
<div v-if="directoryView" class="directory-table-container">
  <div class="table-search-bar">
    <NInput v-model:value="query" class="dir-search-input" size="small" clearable :placeholder="t('channels.wecomContacts.dirSearchPlaceholder')" :disabled="!confirmed || disabled" @keyup.enter="search" />
    <NButton size="small" secondary :disabled="!writable || !query.trim()" @click="search">{{ t('channels.wecomContacts.searchAction') }}</NButton>
  </div>
  <NAlert v-if="!confirmed || disabled" type="info">{{ t('channels.wecomContacts.confirmBotFirst') }}</NAlert>
  <NAlert v-if="error" type="error">{{ error }}</NAlert>
  <p v-if="limited" class="field-note">{{ t('channels.wecomContacts.dirLimited') }}</p>
  <div class="table-scroll-wrap"><table class="custom-d2-table">
    <thead><tr><th>{{ t('channels.wecomContacts.colName') }}</th><th>{{ t('channels.wecomContacts.colDepartment') }}</th><th>{{ t('channels.wecomContacts.colVerification') }}</th><th>{{ t('channels.wecomContacts.colActions') }}</th></tr></thead>
    <tbody><tr v-if="!rows.length"><td colspan="4"><NEmpty :description="busy ? t('channels.wecomContacts.searching') : searched ? t('channels.wecomContacts.dirEmpty') : t('channels.wecomContacts.dirPrompt')" /></td></tr>
      <tr v-for="row in rows" :key="row.search_user_id"><td><strong class="member-strong">{{ row.display_name }}</strong></td>
        <td>{{ row.department_paths?.join(' / ') || '—' }}</td><td>{{ row.verification_status === 'verified' ? t('channels.shared.verified') : t('channels.shared.pendingVerification') }}</td>
        <td><NButton v-if="row.verification_status !== 'verified'" size="tiny" secondary type="warning" :disabled="!writable" @click="verify(row)">{{ t('channels.wecomContacts.verifyIdentity') }}</NButton></td></tr>
    </tbody></table></div>
  <NModal :show="!!verification" class="library-modal" preset="card" :title="t('channels.wecomContacts.modalTitle')" style="width:min(520px,94vw)" @update:show="v => !v && closeVerification()">
    <div v-if="verification" class="wecom-verify-flow">
      <NAlert v-if="pollError" type="warning">{{pollError}}</NAlert>
      <strong class="user-verify-header">{{ t('channels.wecomContacts.contactHeader', { name: rows.find(r => r.search_user_id === verification?.search_user_id)?.display_name || verification.search_user_id }) }}</strong>
      <template v-if="pending && verification.code">
        <p class="verify-instruction-box">{{ t('channels.wecomContacts.modalInstruction') }}</p>
        <div class="verify-code-card"><span class="v-label">{{ t('channels.wecomContacts.codeLabel') }}</span><code class="v-code">{{ verification.code }}</code><span class="v-timer">{{ t('channels.shared.expiresAt', { time: formatDateTime(verification.expires_at, undefined, verification.expires_at) }) }}</span></div>
      </template>
      <p role="status" class="wecom-poll-status-box" :class="{waiting:pending, verified:verification.status === 'verified', expired:verification.status === 'expired', error:verification.status === 'conflict'}">{{ verification.status === 'verified' ? t('channels.shared.verified') : verification.status === 'pending' ? t('channels.wecomContacts.statusWaitingDm') : verification.status === 'expired' ? t('channels.wecomContacts.statusExpired') : verification.status === 'conflict' ? t('channels.wecomContacts.statusConflict') : t('common.state.cancelled') }}</p>
      <div class="table-action-btns"><NButton size="small" :disabled="!writable" @click="refresh()">{{ t('channels.wecomContacts.refreshVerifyStatus') }}</NButton><NButton v-if="pending" size="small" :disabled="busy" @click="refresh(true)">{{ t('channels.wecomContacts.cancelCode') }}</NButton><NButton size="small" @click="closeVerification">{{ t('common.action.close') }}</NButton></div>
    </div>
  </NModal>
</div>
<section v-else :aria-label="t('channels.wecomContacts.searchAriaLabel')" class="contacts">
 <strong>{{ t('channels.wecomContacts.title') }}</strong><p>{{ t('channels.wecomContacts.subtitle') }}</p>
 <NAlert v-if="!confirmed" type="warning">{{ t('channels.wecomContacts.waitFirstMessage') }}</NAlert>
 <div class="actions"><NInput v-model:value="query" :placeholder="t('channels.wecomContacts.searchPlaceholder')" :disabled="!writable" @keyup.enter="search"/><NButton :disabled="!writable||!query.trim()" @click="search">{{ t('channels.wecomContacts.searchAction') }}</NButton></div>
 <p v-if="busy" role="status">{{ t('channels.wecomContacts.busy') }}</p><NAlert v-if="error" type="error">{{error}}</NAlert><p v-if="limited">{{ t('channels.wecomContacts.limited') }}</p><p v-if="searched&&!busy&&!rows.length&&!error">{{ t('channels.wecomContacts.empty') }}</p>
 <ul><li v-for="row in rows" :key="row.search_user_id"><strong>{{row.display_name}}</strong><small>{{ t('channels.wecomContacts.searchId', { id: row.search_user_id }) }} · {{row.department_paths?.join(' / ')}}</small><p>{{ row.verification_status === 'verified' ? t('channels.wecomContacts.mapped') : t('channels.wecomContacts.unmapped') }}<span v-if="row.callback_user_id">{{ t('channels.wecomContacts.callbackUserIdSuffix', { id: row.callback_user_id }) }}</span></p><div class="actions"><template v-if="row.verification_status==='verified'&&row.callback_user_id"><NButton :disabled="!writable||access?.mode!=='allowlist'" @click="add(row,true)">{{ t('channels.shared.addToAllow') }}</NButton><NButton :disabled="!writable" @click="add(row,false)">{{ t('channels.shared.addToDeny') }}</NButton></template><NButton v-else :disabled="!writable" @click="verify(row)">{{ row.verification_status === 'pending' ? t('channels.wecomContacts.viewCode') : t('channels.wecomContacts.generateCode') }}</NButton></div></li></ul>
 <section v-if="verification" :aria-label="t('channels.wecomContacts.mappingAriaLabel')"><NAlert v-if="pollError" type="warning">{{pollError}}</NAlert><p>{{ t('channels.wecomContacts.verifySummary', { status: verification.status, expiresAt: verification.expires_at }) }}</p><template v-if="pending&&verification.code"><NAlert type="warning">{{ t('channels.wecomContacts.handoffWarning') }}</NAlert><p>{{ t('channels.wecomContacts.selectedSearchId', { id: verification.search_user_id }) }}</p><code>{{verification.code}}</code></template><p v-if="verification.status==='verified'">{{ t('channels.wecomContacts.mappedNotice') }}</p><div class="actions"><NButton :disabled="!writable" @click="refresh()">{{ t('channels.wecomContacts.refreshMappingStatus') }}</NButton><NButton v-if="pending" :disabled="!writable" @click="refresh(true)">{{ t('channels.wecomContacts.cancelCode') }}</NButton></div></section>
</section>
</template>
<style scoped>.contacts{border-top:1px solid var(--id-border-subtle);padding-top:16px;margin-top:16px}.actions{display:flex;gap:8px;align-items:center;flex-wrap:wrap}.actions .n-input{flex:1;min-width:180px}.contacts ul{list-style:none;padding:0;max-height:320px;overflow:auto}.contacts li{padding:12px 0;border-bottom:1px solid var(--id-border-subtle)}.contacts p,.contacts small{font-size:12px;line-height:1.7;overflow-wrap:anywhere;color:var(--id-text-muted)}.contacts small{display:block}.contacts code{display:block;font-size:24px;letter-spacing:4px;padding:12px 0}</style>
