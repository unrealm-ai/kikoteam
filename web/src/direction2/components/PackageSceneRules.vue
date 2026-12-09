<script setup lang="ts">
import { computed } from 'vue';
import { NAlert, NCheckbox, NSelect, NButton } from 'naive-ui';
import type { PackageConversationScope, PackageSceneScope, PackageTriggerScope } from '../api/capabilities';
import { defaultConversationScope } from '../api/capabilities';
import { toUsageSelector, type SelectionCandidate } from '../api/selectors';
import PlatformIdentityPicker from './PlatformIdentityPicker.vue';
import PlatformSelectedSubjects from './PlatformSelectedSubjects.vue';
import { t } from '../i18n';
const props=defineProps<{workspace:string;employeeId:string;conversation?:PackageConversationScope|null|undefined;trigger:PackageTriggerScope;disabled:boolean;triggerOptions:{label:string;value:string}[];members:{id:string;name:string;email:string;status:string}[]}>();
const emit=defineEmits<{ 'update:conversation':[value:PackageConversationScope];'update:trigger':[value:PackageTriggerScope];revoked:[] }>();
const scenes=computed(()=>[{key:'private',label:t('resources.scenes.private')},{key:'group',label:t('resources.scenes.group')}] as const);
const triggerEnabled=computed(()=>props.trigger.enabled!==false);
function scene(key:'private'|'group',patch:Partial<PackageSceneScope>){if(props.disabled||!props.conversation)return;emit('update:conversation',{...props.conversation,[key]:{...props.conversation[key],...patch}});}
function mode(key:'private'|'group',value:PackageSceneScope['mode']){const s=props.conversation?.[key];if(!s)return; // Never silently discard a populated opposite list.
 if((value==='allowlist'?s.deny:s.allow).length)return;
 scene(key,{mode:value});}
function picked(key:'private'|'group',candidate:SelectionCandidate,descendants:boolean){
 const s=props.conversation?.[key];
 if(!s?.enabled || (candidate.ref.kind==='group')!==(key==='group'))return;
 const side=s.mode==='allowlist'?'allow':'deny',ref=toUsageSelector(candidate.ref,descendants);
 if(!s[side].some(x=>JSON.stringify(x)===JSON.stringify(ref)))scene(key,{[side]:[...s[side],ref]});
}
function activeList(key:'private'|'group'){
 const scope=props.conversation![key];
 return scope[scope.mode==='allowlist'?'allow':'deny'];
}
function remove(key:'private'|'group',index:number){
 const s=props.conversation?.[key];
 if(!s)return;
 const side=s.mode==='allowlist'?'allow':'deny';
 scene(key,{[side]:s[side].filter((_,i)=>i!==index)});
}
function templateOptions(){
 const result=props.members.map(m=>({label:`${m.name} (${m.email})`,value:m.id,disabled:m.status!=='active'}));
 for(const s of activeList('private'))if(!result.some(m=>m.value===s.id))result.push({label:t('resources.packages.unavailableId',{id:s.id}),value:s.id,disabled:true});
 return result;
}
function templateSelect(ids:string[]){
 const s=props.conversation?.private;
 if(!s)return;
 const side=s.mode==='allowlist'?'allow':'deny';
 scene('private',{[side]:ids.map(id=>activeList('private').find(v=>v.id===id)||{channel:'web',kind:'user',id})});
}
function triggerMode(mode:PackageTriggerScope['mode']) {
 if(mode===props.trigger.mode || (mode==='allowlist'?props.trigger.deny_trigger_ids:props.trigger.allow_trigger_ids).length)return;
 updateTrigger({mode,allow_trigger_ids:[],deny_trigger_ids:[]});
}
function updateTrigger(patch:Partial<PackageTriggerScope>){if(!props.disabled)emit('update:trigger',{...props.trigger,...patch});}
</script>
<template>
 <section class="package-scene-rules resource-fieldset">
  <strong>{{ t('resources.scenes.title') }}</strong>
  <template v-if="conversation">
   <div class="scene-switches">
    <NCheckbox v-for="s in scenes" :key="s.key" :checked="conversation[s.key].enabled" :disabled="disabled" @update:checked="v=>scene(s.key,{enabled:v})">{{s.label}}</NCheckbox>
    <NCheckbox :checked="triggerEnabled" :disabled="disabled" @update:checked="v=>updateTrigger({enabled:v})">{{ t('resources.scenes.trigger') }}</NCheckbox>
   </div>
   <p class="resource-hint-sm">{{ t('resources.scenes.introHint') }}</p>
   <fieldset v-for="s in scenes.filter(s=>conversation![s.key].enabled)" :key="s.key" class="resource-fieldset" :data-scene="s.key">
    <legend>{{ t('resources.scenes.scopeLegend', { scene: s.label }) }}</legend>
    <NSelect :virtual-scroll="false" :value="conversation[s.key].mode" :disabled="disabled" :options="[{label:s.key==='group'?t('resources.scenes.mode.groupInherit'):t('resources.scenes.mode.privateInherit'),value:'inherit_with_blacklist',disabled:conversation[s.key].allow.length>0},{label:s.key==='group'?t('resources.scenes.mode.groupAllowlist'):t('resources.scenes.mode.allowlist'),value:'allowlist',disabled:conversation[s.key].deny.length>0}]" @update:value="v=>mode(s.key,v)" />
    <p class="resource-hint-sm">{{ t('resources.scenes.modeSwitchHint') }}</p>
    <template v-if="s.key==='private'">
     <PlatformIdentityPicker v-if="employeeId" :key="`private:${conversation.private.mode}:people`" :workspace="workspace" :employee-id="employeeId" kind="people" purpose="capability" include-departments :disabled="disabled" @pick="(c,d)=>picked('private',c,d)" @revoked="emit('revoked')" />
     <template v-else>
      <p class="resource-hint-sm">{{ t('resources.scenes.templatePrivateHint') }}</p>
      <NSelect :virtual-scroll="false" :value="activeList('private').map(v=>v.id)" :disabled="disabled" multiple filterable :options="templateOptions()" @update:value="templateSelect" />
     </template>
     <h4 class="resource-subhead">{{ conversation.private.mode==='allowlist'?t('resources.scenes.heading.allow'):t('resources.scenes.heading.deny') }}</h4>
     <PlatformSelectedSubjects v-if="employeeId" :workspace="workspace" :employee-id="employeeId" :items="activeList('private')" purpose="capability" :disabled="disabled" @remove="i=>remove('private',i)" />
    </template>
    <template v-else>
     <p class="resource-hint-sm">{{ t('resources.scenes.groupHint') }}</p>
     <template v-if="employeeId">
      <PlatformIdentityPicker :key="`group:${conversation.group.mode}:groups`" :workspace="workspace" :employee-id="employeeId" kind="groups" purpose="capability" :disabled="disabled" @pick="(c,d)=>picked('group',c,d)" @revoked="emit('revoked')" />
      <h4 class="resource-subhead">{{ conversation.group.mode==='allowlist'?t('resources.scenes.heading.allowedGroups'):t('resources.scenes.heading.excludedGroups') }}</h4>
      <PlatformSelectedSubjects :workspace="workspace" :employee-id="employeeId" :items="activeList('group')" purpose="capability" :disabled="disabled" @remove="i=>remove('group',i)" />
     </template>
     <p v-else class="resource-hint-sm">{{ t('resources.scenes.templateGroupHint') }}</p>
    </template>
   </fieldset>
  </template>
  <NAlert v-else type="warning">{{ t('resources.scenes.legacyWarning') }}
   <NButton :disabled="disabled" size="small" @click="emit('update:conversation',defaultConversationScope())">{{ t('resources.scenes.action.reconfigureLegacy') }}</NButton>
  </NAlert>
  <fieldset v-if="triggerEnabled" class="resource-fieldset" data-scene="trigger">
   <legend>{{ t('resources.scenes.triggerLegend') }}</legend><p v-if="!employeeId && trigger.mode==='allowlist' && !trigger.allow_trigger_ids.length" class="resource-hint-sm">{{ t('resources.scenes.templateTriggerEmptyHint') }}</p>
   <NSelect :virtual-scroll="false" :value="trigger.mode" :disabled="disabled" :options="[{label:t('resources.scenes.mode.allTriggers'),value:'all',disabled:trigger.allow_trigger_ids.length>0},{label:t('resources.scenes.mode.allowlist'),value:'allowlist',disabled:trigger.deny_trigger_ids.length>0}]" @update:value="triggerMode" />
   <p v-if="trigger.allow_trigger_ids.length || trigger.deny_trigger_ids.length" class="resource-hint-sm">{{ t('resources.scenes.triggerSwitchHint') }}</p>
   <NSelect :virtual-scroll="false" v-if="trigger.mode==='allowlist'" :value="trigger.allow_trigger_ids" :disabled="disabled" multiple filterable :options="triggerOptions" :placeholder="t('resources.scenes.placeholder.allowedTriggers')" @update:value="v=>updateTrigger({allow_trigger_ids:v})" />
   <NSelect :virtual-scroll="false" v-else :value="trigger.deny_trigger_ids" :disabled="disabled" multiple filterable :options="triggerOptions" :placeholder="t('resources.scenes.placeholder.excludedTriggers')" @update:value="v=>updateTrigger({deny_trigger_ids:v})" />
  </fieldset>
  <NCheckbox v-if="!conversation" :checked="triggerEnabled" :disabled="disabled" @update:checked="v=>updateTrigger({enabled:v})">{{ t('resources.scenes.action.enableTrigger') }}</NCheckbox>
 </section>
</template>
<style scoped>
.scene-switches{display:flex;gap:24px;margin:12px 0;flex-wrap:wrap}.package-scene-rules{border-radius:var(--id-radius-md);background:var(--id-bg-surface);color:var(--id-text-primary)}
</style>
