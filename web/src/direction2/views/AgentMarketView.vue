<script setup lang="ts">
import EmployeeHarnessField from '../components/workforce/EmployeeHarnessField.vue';
import {computed,inject,onUnmounted,ref,watch} from 'vue';
import {NAlert,NButton,NInput,NSelect,NForm,NFormItem,NDrawer,NDrawerContent,NSteps,NStep,NPagination,NCheckbox,NPopconfirm,useMessage} from 'naive-ui';
import {activeWorkspaceId,D2ApiError} from '../api/client';
import {platformRequest} from '../api/platform';
import {templatesApi,emptyContent,renderInstruction,type AgentTemplate,type Content,type TemplateVersion} from '../api/templates';
import {allPages,packagesApi,skillsApi,pluginsApi,type Skill,type Plugin,type CapabilityPackage} from '../api/capabilities';
import {modelProfilesApi,choiceValue,modelOptions,modelSelection,canRunModel,harnessLabel,defaultEmployeeHarness,preferredPiModel,type EmployeeHarness,type ModelChoice} from '../api/models';
import type {Agent} from '../api/agents';
import AssistantDemoCards from '../components/AssistantDemoCards.vue';
import { assistantApi, type AssistantCard, type MarketOnboardingCollapseResult } from '../api/assistant';
import TemplateIdentity from '../components/TemplateIdentity.vue';
const props=defineProps<{platformAdmin:boolean;initialTab?:string | undefined;assistantAgentId?:string | undefined;assistantCards?:AssistantCard[] | undefined;onboardingCollapsed?:boolean | undefined;onboardingResetVersion?:number | undefined}>();
const emit=defineEmits<{navigate:[target:string,param?:string,targetId?:string]; assistantDemo:[card:AssistantCard]; openAssistant:[]; onboardingCollapsed:[result:MarketOnboardingCollapseResult]}>();
const message=useMessage();
type TemplateStatus = 'published' | 'draft' | 'unlisted';
const startsInDrafts=props.initialTab==='workspace-drafts';
const official=ref(!startsInDrafts),status=ref<TemplateStatus>(startsInDrafts?'draft':'published'),q=ref(''),search=ref(''),category=ref(''),industry=ref(''),selectedTags=ref<string[]>([]),availableTags=ref<string[]>([]),sort=ref('recommended'),page=ref(1),total=ref(0),role=ref('');
const items=ref<AgentTemplate[]>([]),selected=ref<AgentTemplate>(),content=ref<Content>(emptyContent()),history=ref<TemplateVersion[]>([]);
const loading=ref(false),busy=ref(false),error=ref(''),panel=ref<'detail'|'edit'|'create'|''>(''),step=ref(1);
const models=ref<ModelChoice[]>([]),packages=ref<CapabilityPackage[]>([]),packageChoice=ref<string|null>(null);
const skills=ref<Skill[]>([]), plugins=ref<Plugin[]>([]);
const createHarness=ref<EmployeeHarness>('pi');
const modelProtocol=computed(()=>models.value.find(m=>choiceValue(m)===model.value)?.protocol);
function chooseModel(value: string) { model.value=value; createHarness.value=defaultEmployeeHarness(modelProtocol.value); }
const name=ref(''),model=ref(''),params=ref<Record<string,unknown>>({}),override=ref(''),editedInstruction=ref(false),baseline=ref(''),formError=ref('');
let epoch=0;let abort:AbortController|undefined;
const persistedCollapsed=ref(props.onboardingCollapsed===true);
const collapsedAtVersion=ref<number|undefined>(props.onboardingCollapsed===true?(props.onboardingResetVersion??0):undefined);
const expandedManually=ref(false);
const collapseBusy=ref(false);
const collapseError=ref('');
let collapseEpoch=0;let collapseAbort:AbortController|undefined;
const isOnboardingCollapsed=computed(()=>persistedCollapsed.value && !expandedManually.value);
async function toggleOnboarding(){
 if(collapseBusy.value)return;
 collapseError.value='';
 if(isOnboardingCollapsed.value){
  expandedManually.value=true;
  return;
 }
 const currentResetVersion=props.onboardingResetVersion??0;
 if(persistedCollapsed.value && collapsedAtVersion.value===currentResetVersion){
  expandedManually.value=false;
  return;
 }
 const current=++collapseEpoch;
 collapseAbort?.abort();
 const controller=collapseAbort=new AbortController();
 collapseBusy.value=true;
 try{
  const result=await assistantApi.collapseOnboarding(controller.signal);
  if(current!==collapseEpoch || controller.signal.aborted)return;
  persistedCollapsed.value=result.collapsed===true;
  collapsedAtVersion.value=result.reset_version;
  expandedManually.value=false;
  emit('onboardingCollapsed',result);
 }catch(e){
  if(current===collapseEpoch && !controller.signal.aborted){
   collapseError.value=e instanceof Error?e.message:'收起状态保存失败，请稍后重试';
  }
 }finally{
  if(current===collapseEpoch)collapseBusy.value=false;
 }
}
const canManage=computed(()=>official.value?props.platformAdmin:['owner','admin'].includes(role.value));
const canCreate=computed(()=>['owner','admin','member'].includes(role.value));
const canManageWorkspaceTemplates=computed(()=>['owner','admin'].includes(role.value));
const statusOptions=[{label:'已发布',value:'published'},{label:'未发布',value:'draft'},{label:'已下架',value:'unlisted'}];
const categories=[{label:'全部分类',value:''},{label:'研发协作',value:'engineering'},{label:'运营营销',value:'marketing'},{label:'销售服务',value:'sales'},{label:'业务分析',value:'analytics'},{label:'通用办公',value:'office'}];
const industries=[{label:'全部行业',value:''},{label:'通用',value:'general'},{label:'互联网',value:'internet'},{label:'金融',value:'finance'},{label:'零售电商',value:'retail'},{label:'制造',value:'manufacturing'},{label:'医疗健康',value:'healthcare'},{label:'教育',value:'education'},{label:'企业服务',value:'enterprise_service'}];
function categoryLabel(value: string) { return value ? categories.find(c => c.value === value)?.label : undefined; }
function industryLabel(value?: string) { return value ? industries.find(i => i.value === value)?.label : undefined; }
const tagFilterOptions=computed(()=>{
 const seen=new Set<string>(), out:string[]=[];
 for(const tag of [...availableTags.value,...selectedTags.value]){
  const key=tag.toLowerCase();
  if(!seen.has(key)){seen.add(key);out.push(tag);}
 }
 return out;
});
const hasActiveFilters=computed(()=>Boolean(search.value.trim()||category.value||industry.value||selectedTags.value.length));
function isTagSelected(tag:string){const key=tag.toLowerCase();return selectedTags.value.some(t=>t.toLowerCase()===key);}
function toggleTag(tag:string){
 const key=tag.toLowerCase();
 if(isTagSelected(tag)){selectedTags.value=selectedTags.value.filter(t=>t.toLowerCase()!==key);}
 else{selectedTags.value=[...selectedTags.value,tag];}
}
function clearTags(){if(selectedTags.value.length)selectedTags.value=[];}
const rendered=computed(()=>selected.value?renderInstruction(selected.value.content,params.value):'');
const dirty=computed(()=>panel.value==='edit'&&JSON.stringify(content.value)!==baseline.value||panel.value==='create');
const guard=inject<{register:(v:typeof draft)=>void;unregister:(v:typeof draft)=>void}>('d2DraftGuard');
const draft={hasUnsaved:()=>dirty.value||busy.value,getLabel:()=> 'AI 员工模板',save:async()=>{if(panel.value==='edit'){await save();return !dirty.value}return false},discard:()=>{panel.value='';formError.value=''}};guard?.register(draft);
function close(){if(busy.value)return;if(dirty.value&&!confirm('离开会丢弃尚未提交的内容，确定离开？'))return;panel.value='';formError.value=''}
async function load(){
 const current=++epoch;abort?.abort();abort=new AbortController();loading.value=true;error.value='';items.value=[];
 const w=activeWorkspaceId.value, source=official.value, requestedStatus=status.value, signal=abort.signal;
 try{
  const workspace=platformRequest<{role:string}>(`/workspaces/${w}`,{signal});
  const list=async()=>{
   if(requestedStatus!=='published'){
    const allowed=source?props.platformAdmin:['owner','admin'].includes((await workspace).role);
    if(current!==epoch)return;
    if(!allowed){status.value='published';return;}
   }
   const query=new URLSearchParams({q:search.value,category:category.value,industry:industry.value,sort_by:sort.value,page:String(page.value),page_size:'20',...(requestedStatus!=='published'?{view:'manage',status:requestedStatus}:{})});
   for(const tag of selectedTags.value)query.append('tag',tag);
   return templatesApi.list(w,source,query,signal);
  };
  const [ws,result]=await Promise.all([workspace,list()]);
  if(current!==epoch||!result)return;role.value=ws.role;items.value=result.items;total.value=result.total;
  availableTags.value=Array.isArray(result.available_tags)?result.available_tags:[...new Set(result.items.flatMap(item=>item.content.tags||[]))].sort((a,b)=>a.localeCompare(b,'zh-CN'));
 }catch(e){if(current===epoch)error.value=e instanceof Error?e.message:'读取失败'}finally{if(current===epoch)loading.value=false}
}
async function action(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;formError.value='';const context=activeWorkspaceId.value+':'+official.value;try{await fn()}catch(e){if(context===activeWorkspaceId.value+':'+official.value)formError.value=e instanceof Error?e.message:'操作失败'}finally{if(context===activeWorkspaceId.value+':'+official.value)busy.value=false}}
function setScope(nextOfficial:boolean){
 if(official.value===nextOfficial)return;
 status.value='published';selectedTags.value=[];official.value=nextOfficial;formError.value='';
}
function applySearch(){if(search.value===q.value&&page.value===1){void load();return;}search.value=q.value;page.value=1;}
async function showTemplateStatus(next:TemplateStatus,{resetFilters=false}={}){
 const reload=status.value===next&&page.value===1&&(!resetFilters||(!search.value&&!category.value&&!industry.value&&!selectedTags.value.length));
 if(resetFilters){q.value='';search.value='';category.value='';industry.value='';selectedTags.value=[];}
 status.value=next;page.value=1;
 if(reload)await load();
}
function detail(t:AgentTemplate){selected.value=t;panel.value='detail';formError.value=''}
async function edit(t?:AgentTemplate){
 if(!canManage.value||t?.builtin_key)return;
 await action(async()=>{const current=epoch,w=activeWorkspaceId.value;
 const [v,p,s,m]=await Promise.all([t?templatesApi.get(w,official.value,t.id,true):Promise.resolve(undefined),allPages(n=>packagesApi.list(w,'',n)),allPages(n=>skillsApi.list(w,n)),allPages(n=>pluginsApi.list(w,n))]);
 if(current!==epoch)return;skills.value=s;plugins.value=m;packageChoice.value=null;selected.value=v;content.value=v?structuredClone(v.content):emptyContent();baseline.value=JSON.stringify(content.value);packages.value=p;history.value=v?(await templatesApi.versions(w,official.value,v.id)).items:[];if(current!==epoch)return;panel.value='edit';
 });
}
async function copyToWorkspace() {
 const source = selected.value;
 if (!source?.builtin_key || !canManageWorkspaceTemplates.value) return;
 await action(async () => {
  const current = epoch;
  const workspace = activeWorkspaceId.value;
  await templatesApi.create(workspace, false, source.content);
  if (current !== epoch) return;
  panel.value = '';
  official.value = false;
  q.value = ''; search.value = '';
  category.value = ''; industry.value = ''; selectedTags.value = [];
  status.value = 'draft';
  message.success('已复制到工作区草稿，可编辑后发布');
 });
}
async function save(){await action(async()=>{const current=epoch, isNew=!selected.value;const v=selected.value?await templatesApi.update(activeWorkspaceId.value,official.value,selected.value,{content:content.value}):await templatesApi.create(activeWorkspaceId.value,official.value,content.value);if(current!==epoch)return;selected.value=v;content.value=structuredClone(v.content);baseline.value=JSON.stringify(content.value);message.success('已保存草稿，市场仍展示已发布版本');if(isNew)await showTemplateStatus('draft',{resetFilters:true});else await load()})}
type Preset = Content['packages'][number];
type ResourceKind = 'skill'|'plugin';
function addResource(kind:ResourceKind,id:string,version:string) {
 const c=content.value;
 const existing=c.resource_refs.find(r=>r.kind===kind && r.id===id);
 if(existing)return existing.resource_key;
 const def=(kind==='skill'?skills.value:plugins.value).find(r=>r.id===id);
 const key='resource_'+crypto.randomUUID().replaceAll('-','');
 c.resource_refs.push({resource_key:key,kind,id,version_id:version,...(def?.scope==='official'?{}:{workspace_id:activeWorkspaceId.value})});
 return key;
}
function newPackage():Preset {
 const pack:Preset={package_key:'package_'+crypto.randomUUID().replaceAll('-',''),name:'',description:'',onboarding_requirement:'required',skills:[],plugins:[]};
 content.value.packages.push(pack);
 return pack;
}
function addPackage(){
 const p=packages.value.find(x=>x.id===packageChoice.value);if(!p)return;
 const pack=newPackage();
 pack.name=p.name;pack.description=p.description;
 pack.skills=p.skills.map(s=>({resource_key:addResource('skill',s.skill_id,s.version_id)}));
 pack.plugins=p.plugins.map(s=>({resource_key:addResource('plugin',s.plugin_id,s.version_id)}));
 packageChoice.value=null;
}
function selectedIds(pack:Preset, kind:ResourceKind) {
 const refs=content.value.resource_refs;
 return (kind==='skill'?pack.skills:pack.plugins).map(pin=>refs.find(r=>r.resource_key===pin.resource_key)?.id || pin.resource_key);
}
function options(pack:Preset,kind:ResourceKind) {
 const defs=kind==='skill'?skills.value:plugins.value;
 const selected=selectedIds(pack,kind);
 const items=defs.filter(d=>d.enabled && d.listed!==false || selected.includes(d.id)).map(d=>({value:d.id,label:d.name}));
 for(const id of selected) if(!items.some(item=>item.value===id))items.push({value:id,label:'已绑定资源（不可添加）'});
 return items;
}
function pruneResources() {
 const used=new Set(content.value.packages.flatMap(p=>[...p.skills,...p.plugins].map(pin=>pin.resource_key)));
 content.value.resource_refs=content.value.resource_refs.filter(r=>used.has(r.resource_key));
}
function setResources(pack:Preset,kind:ResourceKind,ids:string[]) {
 const keys=ids.map(id=>{
  const existing=content.value.resource_refs.find(r=>r.kind===kind && (r.id===id || r.resource_key===id));
  if(existing)return existing.resource_key;
  const def=kind==='skill'?skills.value.find(s=>s.id===id):plugins.value.find(p=>p.id===id);
  if(!def)throw new Error('资源信息已变更，请重新打开模板');
  return addResource(kind,id,'current_version_id' in def?def.current_version_id:def.version_id);
 });
 const pins=keys.map(resource_key=>({resource_key}));
 if(kind==='skill')pack.skills=pins;
 else pack.plugins=pins;
 pruneResources();
}
function removePackage(pack:Preset) {
 content.value.packages=content.value.packages.filter(p=>p.package_key!==pack.package_key);
 for(const ex of content.value.examples)ex.package_keys=ex.package_keys.filter(k=>k!==pack.package_key);
 pruneResources();
}
async function start(template=selected.value){
 if(!template?.is_listed||!template.template_version_id||!canCreate.value||busy.value)return;
 selected.value=template;
 const current=epoch;
 await action(async()=>{
  const result=await allPages(n=>modelProfilesApi.choices(activeWorkspaceId.value,n));
  if(current!==epoch)return;
  models.value=result;
  const preferred=preferredPiModel(result);
  chooseModel(preferred?choiceValue(preferred):'');
  name.value=template.content.name;
  params.value=Object.fromEntries(template.content.parameters.map(p=>[p.key,p.default??(p.type==='multi_select'?[]:'')]));
  editedInstruction.value=false;override.value='';step.value=1;panel.value='create';
 });
 if(current===epoch && formError.value && !panel.value)panel.value='detail';
}
function next(){
 formError.value='';
 if(step.value===1){if(!name.value.trim()){formError.value='请填写员工名称';return};for(const p of selected.value?.content.parameters||[]){const v=params.value[p.key];if(p.required&&(!v||Array.isArray(v)&&!v.length)){formError.value='请填写：'+(p.label||p.key);return}}}
 if(step.value===2&&!models.value.some(m=>choiceValue(m)===model.value&&canRunModel(m))){formError.value='请选择可用模型';return}
 step.value++;
}
async function publish(){await action(async()=>{if(!selected.value)return;const current=epoch;const v=await templatesApi.publish(activeWorkspaceId.value,official.value,selected.value);if(current!==epoch)return;selected.value=v;content.value=structuredClone(v.content);baseline.value=JSON.stringify(content.value);message.success('已发布');await showTemplateStatus('published')})}
async function listing(){await action(async()=>{if(!selected.value)return;const current=epoch;const v=await templatesApi.update(activeWorkspaceId.value,official.value,selected.value,{is_listed:!selected.value.is_listed});if(current!==epoch)return;selected.value=v;await showTemplateStatus(v.is_listed?'published':'unlisted')})}
async function remove(){await action(async()=>{if(!selected.value)return;const current=epoch;await templatesApi.remove(activeWorkspaceId.value,official.value,selected.value);if(current!==epoch)return;panel.value='';await load()})}
async function tryMarket(){
 const workspace=activeWorkspaceId.value, template=selected.value?.id;
 await start();
 if(workspace!==activeWorkspaceId.value || !template || template!==selected.value?.id || panel.value!=='create')return;
 if(!model.value){step.value=2;formError.value=models.value.some(m=>canRunModel(m))?'请选择要使用的模型':'请先配置一个可用模型';return}
 await create(true);
}
async function create(requiredPackagesOnly=false){
 if(!selected.value)return;
 await action(async()=>{const current=epoch,w=activeWorkspaceId.value,t=selected.value!;
 let employee:Agent;
 try{employee=await templatesApi.createAgent(w,{...(requiredPackagesOnly===true?{required_packages_only:true}:{}),template_id:t.id,template_version_id:t.template_version_id,name:name.value,...modelSelection(model.value),harness:createHarness.value,parameters:params.value,...(editedInstruction.value?{instruction_override:override.value}:{})},AbortSignal.timeout(60000))}
 catch(e){if(!(e instanceof D2ApiError)){throw new Error('创建结果暂未确认，请先到 AI 员工列表核对，避免重复创建。')}throw e}
 if(current!==epoch)return;panel.value='';busy.value=false;message.success('员工已创建，请完成账号接入并试用');emit('navigate','employees',undefined,employee.id)
 })
}
watch([official,status,search,category,industry,selectedTags,sort],()=>{page.value=1},{flush:'sync'});
watch([activeWorkspaceId,official,status,search,category,industry,selectedTags,sort,page],()=>void load(),{immediate:true});
watch(activeWorkspaceId,()=>{++epoch;++collapseEpoch;collapseAbort?.abort();collapseBusy.value=false;collapseError.value='';panel.value='';formError.value='';status.value='published';q.value='';search.value='';category.value='';industry.value='';selectedTags.value=[];availableTags.value=[];role.value='';busy.value=false;page.value=1;},{flush:'sync'});
watch(()=>[props.onboardingCollapsed,props.onboardingResetVersion] as const,([collapsed,resetVersion],prev)=>{
 const prevVersion=prev?.[1];
 const nextVersion=resetVersion??0;
 if(prevVersion!==undefined && nextVersion!==prevVersion){
  ++collapseEpoch;
  collapseAbort?.abort();
  collapseBusy.value=false;
  collapseError.value='';
  persistedCollapsed.value=collapsed===true;
  collapsedAtVersion.value=collapsed===true?nextVersion:undefined;
  expandedManually.value=false;
  return;
 }
 if(collapsed===true){
  persistedCollapsed.value=true;
  collapsedAtVersion.value=nextVersion;
 }else if(collapsed===false && (collapsedAtVersion.value===undefined || collapsedAtVersion.value<nextVersion)){
  persistedCollapsed.value=false;
  collapsedAtVersion.value=undefined;
  expandedManually.value=false;
 }
});
watch(canManage,allowed=>{if(!allowed&&status.value!=='published')status.value='published';});
onUnmounted(()=>{++epoch;++collapseEpoch;abort?.abort();collapseAbort?.abort();guard?.unregister(draft)});
</script>
<template>
<section class="market">
<h1 class="market-page-label">首页</h1>
<section v-if="assistantCards?.length" class="market-onboarding" :class="{ 'is-collapsed': isOnboardingCollapsed }" aria-label="体验 AI 员工">
  <div class="onboarding-header">
    <div class="onboarding-heading">
      <div class="onboarding-title-row">
        <h2>体验 AI 员工</h2>
        <span v-if="!isOnboardingCollapsed" class="onboarding-pill">体验场景使用样例数据</span>
      </div>
    </div>
    <div class="onboarding-actions">
      <NButton v-if="assistantAgentId && canCreate" size="small" type="primary" secondary @click="emit('openAssistant')">让 KIKO 帮我创建员工</NButton>
      <NButton size="small" quaternary class="onboarding-toggle-btn" :loading="collapseBusy" :aria-expanded="!isOnboardingCollapsed" aria-controls="market-onboarding-cards" @click="toggleOnboarding">
        <template #icon>
          <svg class="onboarding-chevron" :class="{ 'is-collapsed': isOnboardingCollapsed }" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="m18 15-6-6-6 6" />
          </svg>
        </template>
        {{ isOnboardingCollapsed ? '展开' : '收起' }}
      </NButton>
    </div>
  </div>
  <NAlert v-if="collapseError" type="error" class="onboarding-error" role="alert">{{ collapseError }}</NAlert>
  <div v-if="!isOnboardingCollapsed" id="market-onboarding-cards">
    <AssistantDemoCards :cards="assistantCards" hide-note illustrated @choose="card => emit('assistantDemo', card)" />
  </div>
</section>
<h2 class="market-section-title">AI 员工市场</h2>
<section v-if="!assistantCards?.length && assistantAgentId && canCreate" class="market-onboarding is-compact" aria-label="用 KIKO 创建 AI 员工">
  <div class="onboarding-header">
    <div class="onboarding-heading">
      <div class="onboarding-title-row"><h2>没有合适的岗位模板？</h2></div>
    </div>
    <div class="onboarding-actions">
      <NButton size="small" type="primary" secondary @click="emit('openAssistant')">让 KIKO 帮我创建员工</NButton>
    </div>
  </div>
</section>
<div class="template-toolbar">
  <nav aria-label="模板来源">
    <NButton :type="official?'primary':'default'" :aria-pressed="official" :disabled="busy" @click="setScope(true)">官方精选</NButton>
    <NButton :type="!official?'primary':'default'" :aria-pressed="!official" :disabled="busy" @click="setScope(false)">工作区模板</NButton>
  </nav>
  <NButton v-if="canManage" type="primary" :loading="busy && !panel" @click="edit()">新建模板</NButton>
</div>
<div class="filters">
  <NInput v-model:value="q" :disabled="busy" placeholder="搜索岗位、职责或交付物" @keyup.enter="applySearch" />
  <NButton :disabled="busy" @click="applySearch">搜索</NButton>
  <NSelect v-model:value="category" :disabled="busy" :options="categories" :input-props="{ 'aria-label':'按分类筛选' }"/>
  <NSelect v-model:value="industry" :disabled="busy" :options="industries" :input-props="{ 'aria-label':'按行业筛选' }"/>
  <NSelect v-if="status==='published'" v-model:value="sort" :disabled="busy" :options="[{label:'推荐排序',value:'recommended'},{label:'最近发布',value:'published_at'}]"/>
  <NSelect v-if="canManage" v-model:value="status" :disabled="busy" :options="statusOptions" :input-props="{ 'aria-label':'模板状态' }"/>
</div>
<div v-if="tagFilterOptions.length" class="tag-filter-bar" role="group" aria-label="按标签筛选">
  <span class="tag-filter-label">标签</span>
  <button type="button" class="tag-pill" :class="{ active: !selectedTags.length }" :aria-pressed="!selectedTags.length" :disabled="busy" @click="clearTags">全部</button>
  <button v-for="tag in tagFilterOptions" :key="tag" type="button" class="tag-pill" :class="{ active: isTagSelected(tag) }" :aria-pressed="isTagSelected(tag)" :disabled="busy" @click="toggleTag(tag)">{{ tag }}</button>
</div>
<NAlert v-if="formError && !panel" type="error">{{formError}}</NAlert>
<NAlert v-if="error" type="error">{{error}}<NButton @click="load">重试</NButton></NAlert><p v-else-if="loading">正在读取模板…</p><div v-else-if="!items.length" class="empty"><h2>{{ hasActiveFilters ? '没有匹配的模板' : '暂无模板' }}</h2></div>
<div v-else class="grid">
  <article v-for="t in items" :key="t.id" class="template-card">
    <TemplateIdentity :template="t" :category="categoryLabel(t.content.category)" :industry="industryLabel(t.content.industry)" />
    <div class="card-body">
      <p v-if="t.content.role" class="role">{{ t.content.role }}</p>
      <div v-if="t.content.tags?.length" class="template-tags">
        <button v-for="tag in t.content.tags" :key="tag" type="button" class="template-tag" :class="{ active: isTagSelected(tag) }" :disabled="busy" @click="toggleTag(tag)">#{{ tag }}</button>
      </div>
      <div v-if="t.content.deliverables" class="deliverables">
        <h3>主要交付物</h3>
        <p>{{ t.content.deliverables }}</p>
      </div>
      <div v-if="status!=='published'" class="status">{{ t.status==='draft'?'未发布':'已下架' }}</div>
    </div>
    <div class="card-actions">
      <div class="template-action-buttons">
        <NButton v-if="status==='published'" secondary size="small" :disabled="busy" @click="detail(t)">查看详情</NButton>
        <NButton v-if="canManage && !t.builtin_key" secondary size="small" :disabled="busy" @click="edit(t)">编辑模板</NButton>
        <NButton v-if="status==='published' && canCreate && t.is_listed && t.template_version_id" type="primary" secondary size="small" :disabled="busy" @click="start(t)">用此模板创建</NButton>
      </div>
    </div>
  </article>
</div>
<NPagination v-if="!loading && !error && total>20" :disabled="busy" v-model:page="page" :item-count="total" :page-size="20"/>
<NDrawer :show="!!panel" :width="'min(900px,96vw)'" :mask-closable="!busy" :close-on-esc="!busy" @update:show="open=>{if(!open)close()}"><NDrawerContent :title="panel==='edit'?'制作 AI 员工模板':panel==='create'?'创建 AI 员工':(selected?.content.name||'模板详情')"><template #header><strong>{{panel==='edit'?'制作模板':panel==='create'?'创建员工':'模板详情'}}</strong><NButton quaternary :disabled="busy" @click="close">关闭</NButton></template>
<NAlert v-if="formError" type="error">{{formError}}</NAlert>
<template v-if="panel==='detail'&&selected">
  <TemplateIdentity class="detail-identity" :template="selected" :category="categoryLabel(selected.content.category)" :industry="industryLabel(selected.content.industry)" />
  <div v-if="selected.content.tags?.length" class="detail-tags">
    <span v-for="tag in selected.content.tags" :key="tag" class="template-tag is-static">#{{ tag }}</span>
  </div>
  <p class="detail-role">{{ selected.content.role }}</p><p v-if="selected.builtin_key"><NButton v-if="canManageWorkspaceTemplates" size="small" :disabled="busy" @click="copyToWorkspace">复制为工作区模板</NButton></p><div v-if="selected.content.deliverables" class="deliverables"><h3>主要交付物</h3><p>{{ selected.content.deliverables }}</p></div>
  <h3 v-if="selected.content.packages.length">预设能力</h3><article v-for="p in selected.content.packages" :key="p.package_key"><h4>{{p.name}}</h4><p>{{p.description}}</p><small>{{p.onboarding_requirement==='deferred'?'相关系统可稍后接入':'使用此能力前需完成相关接入'}}</small></article><h3>创建前需要</h3><p>{{selected.content.model_requirements||'选择工作区中已验证且启用的模型。'}}</p><h3 v-if="selected.content.examples.length">试着交给它</h3><article v-for="ex in selected.content.examples" :key="ex.key"><h4>{{ex.title}}</h4><pre>{{ex.text}}</pre><h4 v-if="ex.output">交付示例</h4><pre v-if="ex.output" class="example-output">{{ex.output}}</pre></article><details><summary>查看岗位指令</summary><pre>{{selected.content.instruction_template}}</pre></details><NAlert type="info">模板更新不会影响已创建的员工。所需业务账号可在创建后连接。</NAlert><NButton v-if="selected.builtin_key==='market-reporter' && canCreate && selected.is_listed" :disabled="busy" @click="tryMarket">一键创建行情简报员</NButton><NButton type="primary" :disabled="!canCreate||!selected.is_listed||busy" @click="start()">{{canCreate?'用此模板创建':'创建员工需要有效工作区成员身份'}}</NButton></template>
<template v-if="panel==='edit'"><p v-if="selected">当前编辑 v{{selected.sequence}} · {{selected.published_version_id?'已有线上版本':'尚未发布'}}，保存后仍需点击发布。</p><NForm :disabled="busy" label-placement="top"><NFormItem label="岗位名称"><NInput v-model:value="content.name" maxlength="100"/></NFormItem><NFormItem label="职责简介"><NInput v-model:value="content.role" type="textarea"/></NFormItem><NFormItem label="分类"><NSelect v-model:value="content.category" :options="categories.slice(1)"/></NFormItem><NFormItem label="行业"><NSelect :value="content.industry || null" @update:value="v => content.industry = v || ''" :options="industries.slice(1)" clearable placeholder="选择适用行业（可选）"/></NFormItem><NFormItem label="标签"><NSelect :value="content.tags || []" @update:value="v => content.tags = v" multiple filterable tag placeholder="输入标签后回车添加（最多 10 个）"/></NFormItem><NFormItem label="适用对象"><NInput v-model:value="content.audience"/></NFormItem><NFormItem label="主要交付物"><NInput v-model:value="content.deliverables"/></NFormItem><NFormItem label="岗位指令"><NInput v-model:value="content.instruction_template" type="textarea" :autosize="{minRows:6}"/></NFormItem>
<h3>岗位参数</h3><p>参数标识可在岗位指令中作为双花括号占位符使用。</p><article v-for="(p,i) in content.parameters" :key="i"><NInput v-model:value="p.key" placeholder="参数标识，例如 project_scope"/><NInput v-model:value="p.label" placeholder="显示名称"/><NInput v-model:value="p.description" placeholder="填写说明"/><NSelect v-model:value="p.type" :options="[{label:'短文本',value:'short_text'},{label:'长文本',value:'long_text'},{label:'单选',value:'single_select'},{label:'多选',value:'multi_select'}]"/><NSelect v-if="p.type.includes('select')" :value="p.options||[]" @update:value="v=>p.options=v" multiple filterable tag placeholder="输入可选值"/><NInput v-if="!p.type.includes('select')" :value="typeof p.default==='string'?p.default:''" @update:value="v=>{if(v)p.default=v;else delete p.default}" placeholder="默认值（可选）"/><NCheckbox v-model:checked="p.required">必填</NCheckbox><NButton size="small" @click="content.parameters.splice(i,1)">移除参数</NButton></article><NButton @click="content.parameters.push({key:'',label:'',description:'',type:'short_text',required:true})">添加参数</NButton>
<h3>模板预设能力</h3>
<p>新建能力包并添加技能或插件，也可以复用工作区能力包模板。</p>
<div class="filters">
  <NButton @click="newPackage()">新建能力包</NButton>
  <template v-if="packages.length">
    <NSelect v-model:value="packageChoice" :options="packages.map(p=>({label:p.name,value:p.id}))" placeholder="选择工作区能力包模板"/>
    <NButton :disabled="!packageChoice" @click="addPackage">加入能力</NButton>
  </template>
</div>
<article v-for="p in content.packages" :key="p.package_key">
  <NInput v-model:value="p.name" placeholder="能力名称" maxlength="100"/>
  <NInput v-model:value="p.description" type="textarea" placeholder="用途和输入产出"/>
  <NSelect v-model:value="p.onboarding_requirement" :options="[{label:'使用前需接入',value:'required'},{label:'可稍后接入',value:'deferred'}]"/>
  <NFormItem label="技能">
    <NSelect multiple filterable :virtual-scroll="skills.length>50" :value="selectedIds(p,'skill')" :options="options(p,'skill')"
      @update:value="ids=>setResources(p,'skill',ids)" placeholder="选择技能"/>
  </NFormItem>
  <NFormItem label="MCP 插件">
    <NSelect multiple filterable :virtual-scroll="plugins.length>50" :value="selectedIds(p,'plugin')" :options="options(p,'plugin')"
      @update:value="ids=>setResources(p,'plugin',ids)" placeholder="选择插件"/>
  </NFormItem>
  <NButton size="small" @click="removePackage(p)">移除此能力</NButton>
</article>
<NFormItem label="模型与接入要求"><NInput v-model:value="content.model_requirements" type="textarea"/></NFormItem><h3>示例与交付（可选）</h3><p>默认无示例，可按需添加任务与交付样例。</p><article v-for="(ex,i) in content.examples" :key="i"><NInput v-model:value="ex.title" placeholder="示例标题"/><NInput v-model:value="ex.text" type="textarea" placeholder="可直接委派的任务"/><NInput v-model:value="ex.output" type="textarea" placeholder="脱敏或虚构交付样例"/><NSelect v-model:value="ex.package_keys" multiple :options="content.packages.map(p=>({label:p.name,value:p.package_key}))" placeholder="此示例需要哪些能力"/><NButton @click="content.examples.splice(i,1)">移除示例</NButton></article><NButton @click="content.examples.push({key:'example_'+Date.now(),title:'',text:'',output:'',package_keys:[]})">添加示例</NButton>
</NForm><footer><NButton type="primary" :loading="busy" @click="save">保存草稿</NButton><NButton v-if="selected" :disabled="dirty||busy" @click="publish">{{selected.is_listed?'发布新版本':'发布并上架'}}</NButton><NButton v-if="selected?.published_version_id" :disabled="dirty||busy" @click="listing">{{selected.is_listed?'下架':'重新上架原发布版'}}</NButton><NPopconfirm v-if="selected&&!selected.published_version_id" @positive-click="remove"><template #trigger><NButton :disabled="busy">删除未发布模板</NButton></template>删除这个未发布模板及保存历史？</NPopconfirm></footer><details v-if="history.length"><summary>保存历史</summary><p v-for="v in history" :key="v.id">v{{v.sequence}} · {{v.published_at?'曾发布':'未发布'}} {{v.change_note}}</p></details></template>
<template v-if="panel==='create'&&selected"><NSteps :current="step" size="small"><NStep title="岗位设定"/><NStep title="模型与接入"/><NStep title="确认创建"/></NSteps><NForm :disabled="busy" label-placement="top"><div v-if="step===1"><h3>{{selected.content.name}} · v{{selected.sequence}}</h3><NFormItem label="员工名称"><NInput v-model:value="name" maxlength="100"/></NFormItem><NFormItem v-for="p in selected.content.parameters" :key="p.key" :label="p.label||p.key" :required="p.required"><NSelect v-if="p.type.includes('select')" :value="params[p.key] as string|string[]" @update:value="v=>params[p.key]=v" :multiple="p.type==='multi_select'" :options="(p.options||[]).map(x=>({label:x,value:x}))"/><NInput v-else :value="String(params[p.key]??'')" @update:value="v=>params[p.key]=v" :type="p.type==='long_text'?'textarea':'text'" :placeholder="p.description"/></NFormItem><details><summary>查看岗位指令</summary><pre>{{rendered}}</pre><NCheckbox :checked="editedInstruction" @update:checked="v=>{editedInstruction=v;if(v)override=rendered}">自定义这位员工的岗位指令</NCheckbox><NInput v-if="editedInstruction" v-model:value="override" type="textarea" :autosize="{minRows:6}"/></details></div><div v-if="step===2"><h3>选择模型，了解接入要求</h3><NSelect :value="model || null" :options="modelOptions(models)" placeholder="选择已验证并启用的模型" @update:value="v=>chooseModel(v||'')"/><NFormItem v-if="modelProtocol" label="执行引擎"><EmployeeHarnessField :protocol="modelProtocol" v-model:value="createHarness" /></NFormItem><p>{{selected.content.model_requirements}}</p><p v-if="model.startsWith('platform:') && models.find(m=>choiceValue(m)===model)?.protocol!=='codex_local'">该员工使用官方模型产生的费用将从工作区所有者的积分账户扣除。</p><h3>模板已预设的能力</h3><article v-for="p in selected.content.packages" :key="p.package_key"><h4>{{p.name}}</h4><p>{{p.description}}</p><p>{{p.plugins.length?'创建后连接相关业务系统':'无额外业务账号要求'}} · {{p.onboarding_requirement==='deferred'?'可稍后接入':'使用此能力前完成接入'}}</p></article><NAlert v-if="!models.some(m=>canRunModel(m))" type="warning">请先在资源库配置一个可用模型。表单内容会保留。</NAlert></div><div v-if="step===3"><h3>确认创建 {{name}}</h3><p>来源：{{selected.content.name}} v{{selected.sequence}}</p><p>模型：{{models.find(m=>choiceValue(m)===model)?.name}}</p><p>执行引擎：{{harnessLabel(createHarness)}}</p><p>能力：{{selected.content.packages.map(p=>p.name).join('、')}}</p><NAlert type="info">使用范围默认全员可用，黑名单为空。创建后可在员工设置中调整范围和连接业务账号。</NAlert><pre>{{editedInstruction?override:rendered}}</pre></div></NForm><footer><NButton v-if="step>1" :disabled="busy" @click="step--">上一步</NButton><NButton v-if="step<3" type="primary" @click="next">下一步</NButton><NButton v-else type="primary" :loading="busy" :disabled="busy" @click="create()">创建员工</NButton></footer></template>
</NDrawerContent></NDrawer>
</section>
</template>
<style scoped>
.market { padding: 28px; max-width: 1350px; margin: auto; }
.card-actions { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.market-page-label {
  position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0;
  overflow: hidden; clip-path: inset(50%); white-space: nowrap;
}
.market-section-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--id-text-primary);
}
.market-onboarding + .market-section-title { margin-top: 22px; }
.market-onboarding.is-collapsed + .market-section-title { margin-top: 16px; }
.template-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 8px 12px; margin: 12px 0; flex-wrap: wrap; }
.template-toolbar > nav { display: flex; gap: 8px; }
.template-toolbar > .n-button { margin-inline-start: auto; }
.market-onboarding {
  margin: 0;
  padding: 0 0 22px;
  border: 0;
  border-bottom: 1px solid var(--id-border-hairline, #edf0f4);
  border-radius: 0;
  background: transparent;
  box-shadow: none;
}
.market-onboarding.is-collapsed { padding: 0 0 12px; }
.market-onboarding.is-compact { margin-top: 10px; padding: 8px 0 12px; }
.onboarding-header { display: flex; align-items: center; justify-content: space-between; gap: 12px 14px; flex-wrap: wrap; }
.market-onboarding:not(.is-compact):not(.is-collapsed) .onboarding-header { margin-bottom: 14px; }
.onboarding-heading { display: flex; flex-direction: column; gap: 4px; min-width: 0; flex: 1 1 260px; }
.onboarding-title-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.onboarding-title-row h2 { margin: 0; font-size: 16px; font-weight: 600; color: var(--id-text-primary, #0f172a); }
.market-onboarding.is-collapsed .onboarding-title-row h2 { font-size: 14px; font-weight: 500; color: var(--id-text-secondary, #526071); }
.market-onboarding.is-compact .onboarding-title-row h2 { font-size: 14px; font-weight: 500; color: var(--id-text-secondary, #526071); }
.onboarding-pill {
  font-size: 11px;
  font-weight: 500;
  line-height: 1;
  padding: 4px 8px;
  border-radius: 999px;
  background: rgba(37, 99, 235, 0.08);
  color: #1d4ed8;
  border: 1px solid rgba(37, 99, 235, 0.18);
}
.onboarding-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; flex-shrink: 0; }
.onboarding-toggle-btn { color: var(--id-text-secondary, #526071); }
.onboarding-chevron { transition: transform 0.16s ease; }
.onboarding-chevron.is-collapsed { transform: rotate(180deg); }
.onboarding-error { margin-top: 10px; margin-bottom: 10px; }
@media (prefers-reduced-motion: reduce) {
  .onboarding-chevron { transition: none; }
}
p { color: #526071; line-height: 1.65; }
.filters, footer { display: flex; gap: 12px; margin: 20px 0; }
.filters { flex-wrap: wrap; align-items: center; }
.filters > .n-input { flex: 1 1 220px; min-width: 180px; }
.filters .n-select { min-width: 140px; max-width: 210px; }
.tag-filter-bar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: -6px 0 18px; }
.tag-filter-label { font-size: 12px; font-weight: 600; color: #596575; margin-right: 2px; }
.tag-pill {
  appearance: none;
  border: 1px solid #d7e0ea;
  background: #ffffff;
  color: #3a4a5e;
  border-radius: 999px;
  padding: 4px 12px;
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}
.tag-pill:hover:not(:disabled) { border-color: #93b4f5; color: #1d4ed8; background: #f4f8ff; }
.tag-pill.active { background: #1d4ed8; border-color: #1d4ed8; color: #ffffff; }
.tag-pill:disabled { opacity: 0.6; cursor: not-allowed; }
.template-tags, .detail-tags { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 12px; }
.template-tag {
  appearance: none;
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #475569;
  border-radius: 6px;
  padding: 2px 8px;
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}
.template-tag:hover:not(:disabled):not(.is-static) { border-color: #93b4f5; color: #1d4ed8; background: #eff6ff; }
.template-tag.active { background: #eff6ff; border-color: #3b82f6; color: #1d4ed8; font-weight: 500; }
.template-tag.is-static { cursor: default; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr)); gap: 18px; }
article { border: 1px solid #dfe5ec; border-radius: 14px; background: white; padding: 20px; margin: 12px 0; }
.template-card { display: flex; flex-direction: column; min-width: 0; margin: 0; padding: 0; overflow: hidden; box-shadow: 0 2px 6px #19304808; }
.card-body { flex: 1; padding: 16px 20px; overflow-wrap: anywhere; }
.role, .deliverables p { margin: 0; }
.deliverables { border-left: 2px solid #bbcbd3; padding-left: 11px; margin: 14px 0 0; overflow-wrap: anywhere; }
.deliverables h3 { margin: 0 0 3px; font-size: 12px; color: #576576; }
.deliverables p { color: #28394a; }
.status, .card-actions { color: #596575; font-size: 12px; }
.status { margin-top: 12px; }
.template-action-buttons { margin-inline-start: auto; display: flex; gap: 6px; flex-wrap: wrap; }
.card-actions { flex-wrap: wrap; border-top: 1px solid #edf0f4; padding: 10px 20px; }
.detail-identity { border-radius: 12px; }
.detail-role { font-size: 16px; }
.empty { text-align: center; padding: 48px 14px; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; background: #f5f7fa; padding: 15px; border-radius: 9px; }
.example-output { background: #f0f6f4; }
footer { flex-wrap: wrap; position: sticky; bottom: 0; background: white; padding: 16px 0; }
.n-drawer-content article .n-input, .n-drawer-content article .n-select { margin-bottom: 10px; }
@media (max-width: 700px) {
  .market { padding: 16px; }
  .market-onboarding { padding: 0 0 16px; }
  .market-onboarding.is-collapsed { padding: 0 0 10px; }
  .market > .filters { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
  .market > .filters .n-select { min-width: 0; max-width: none; }
  .market > .filters .n-select:last-child { min-width: 104px; }
  .grid { gap: 14px; }
}
</style>
