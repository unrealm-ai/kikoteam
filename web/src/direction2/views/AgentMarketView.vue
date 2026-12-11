<script setup lang="ts">
import EmployeeHarnessField from '../components/workforce/EmployeeHarnessField.vue';
import {computed,inject,onUnmounted,ref,watch} from 'vue';
import {NAlert,NButton,NInput,NSelect,NForm,NFormItem,NDrawer,NDrawerContent,NSteps,NStep,NPagination,NCheckbox,NPopconfirm,useMessage} from 'naive-ui';
import {activeWorkspaceId,D2ApiError} from '../api/client';
import {platformRequest} from '../api/platform';
import {templatesApi,emptyContent,renderInstruction,type AgentTemplate,type Content,type TemplateVersion} from '../api/templates';
import {localizedTemplateContent,localizedTemplateTag,resolveTemplateLocaleCopy} from '../api/template-display';
import {
  CORE_MARKET_INDUSTRIES,
  EXTENDED_MARKET_INDUSTRIES,
  MARKET_TAG_DIMENSIONS,
  MAX_TEMPLATE_TAGS,
  countTagDimensions,
  getCategoryLabelKey,
  getIndustryDef,
  getTagDef,
  getTagDimension,
  normalizeIndustryKey,
  sortCanonicalTags,
  type MarketTagDimensionKey,
} from '../constants/market-taxonomy';
import {allPages,packagesApi,skillsApi,pluginsApi,type Skill,type Plugin,type CapabilityPackage} from '../api/capabilities';
import {modelProfilesApi,choiceValue,modelOptions,modelSelection,canRunModel,harnessLabel,defaultEmployeeHarness,preferredPiModel,type EmployeeHarness,type ModelChoice} from '../api/models';
import type {Agent} from '../api/agents';
import AssistantDemoCards from '../components/AssistantDemoCards.vue';
import { assistantApi, type AssistantCard, type MarketOnboardingCollapseResult } from '../api/assistant';
import TemplateIdentity from '../components/TemplateIdentity.vue';
import {useI18n} from '../i18n';
const props=defineProps<{platformAdmin:boolean;initialTab?:string | undefined;assistantAgentId?:string | undefined;assistantCards?:AssistantCard[] | undefined;onboardingCollapsed?:boolean | undefined;onboardingResetVersion?:number | undefined}>();
const emit=defineEmits<{navigate:[target:string,param?:string,targetId?:string]; assistantDemo:[card:AssistantCard]; openAssistant:[]; onboardingCollapsed:[result:MarketOnboardingCollapseResult]}>();
const message=useMessage();
const {locale,t,compareLocaleText,listSeparator}=useI18n();
type TemplateStatus = 'published' | 'draft' | 'unlisted';
const startsInDrafts=props.initialTab==='workspace-drafts';
const official=ref(!startsInDrafts),status=ref<TemplateStatus>(startsInDrafts?'draft':'published'),q=ref(''),search=ref(''),category=ref(''),industry=ref(''),selectedTags=ref<string[]>([]),availableTags=ref<string[]>([]),sort=ref('recommended'),page=ref(1),total=ref(0),role=ref('');
const items=ref<AgentTemplate[]>([]),seenTemplatesById=ref<Record<string,AgentTemplate>>({}),selected=ref<AgentTemplate>(),content=ref<Content>(emptyContent()),history=ref<TemplateVersion[]>([]);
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
   collapseError.value=e instanceof Error?e.message:t('market.onboarding.collapseFailed');
  }
 }finally{
  if(current===collapseEpoch)collapseBusy.value=false;
 }
}
const canManage=computed(()=>official.value?props.platformAdmin:['owner','admin'].includes(role.value));
const canCreate=computed(()=>['owner','admin','member'].includes(role.value));
const canManageWorkspaceTemplates=computed(()=>['owner','admin'].includes(role.value));
const statusOptions=computed(()=>[
 {label:t('market.status.published'),value:'published'},
 {label:t('market.status.draft'),value:'draft'},
 {label:t('market.status.unlisted'),value:'unlisted'},
]);
const showExtendedIndustries=ref(false);
const hadLegacyTags=ref(false);
const coreIndustryTabs=computed(()=>CORE_MARKET_INDUSTRIES.map(ind=>({key:ind.key,label:t(ind.labelKey)})));
const extendedIndustryTabs=computed(()=>EXTENDED_MARKET_INDUSTRIES.map(ind=>({key:ind.key,label:t(ind.labelKey)})));
const isExtendedIndustrySelected=computed(()=>EXTENDED_MARKET_INDUSTRIES.some(ind=>ind.key===industry.value));
const visibleExtendedIndustries=computed(()=>showExtendedIndustries.value||isExtendedIndustrySelected.value);
const activeIndustryDef=computed(()=>getIndustryDef(industry.value));
const activeSubcategoryTabs=computed(()=>activeIndustryDef.value?activeIndustryDef.value.subcategories.map(sub=>({key:sub.key,label:t(sub.labelKey)})):[]);
const editIndustryOptions=computed(()=>[
 {
  type:'group' as const,
  label:t('market.industry.coreGroup'),
  key:'core',
  children:CORE_MARKET_INDUSTRIES.map(ind=>({label:t(ind.labelKey),value:ind.key})),
 },
 {
  type:'group' as const,
  label:t('market.industry.extendedGroup'),
  key:'extended',
  children:EXTENDED_MARKET_INDUSTRIES.map(ind=>({label:t(ind.labelKey),value:ind.key})),
 },
]);
const editSubcategoryOptions=computed(()=>{
 const def=getIndustryDef(content.value.industry);
 return def?def.subcategories.map(sub=>({label:t(sub.labelKey),value:sub.key})):[];
});
const editTagDimensions=computed(()=>MARKET_TAG_DIMENSIONS.map(dim=>({
 key:dim.key,
 label:t(dim.labelKey),
 tags:dim.tags.map(item=>({value:item.value,label:t(item.labelKey)})),
})));
const editSelectedTags=computed(()=>content.value.tags||[]);
const editSelectedDimCount=computed(()=>countTagDimensions(editSelectedTags.value));
function selectIndustry(nextIndustry:string){
 if(industry.value===nextIndustry){
  if(category.value){category.value='';page.value=1;}
  return;
 }
 industry.value=nextIndustry;
 category.value='';
 page.value=1;
}
function selectSubcategory(nextCategory:string){
 if(category.value===nextCategory)return;
 category.value=nextCategory;
 page.value=1;
}
function onEditIndustryChange(nextIndustry:string|null){
 const normalized=nextIndustry||'';
 content.value.industry=normalized;
 const def=getIndustryDef(normalized);
 if(!def){content.value.category='';return;}
 if(!def.subcategories.some(sub=>sub.key===content.value.category)){
  content.value.category=def.subcategories[0]?.key||'';
 }
}
function isEditTagSelected(tagValue:string){
 const key=tagValue.toLowerCase();
 return editSelectedTags.value.some(entry=>entry.toLowerCase()===key);
}
function toggleEditTag(tagValue:string){
 const key=tagValue.toLowerCase();
 if(isEditTagSelected(tagValue)){
  content.value.tags=editSelectedTags.value.filter(entry=>entry.toLowerCase()!==key);
  return;
 }
 if(editSelectedTags.value.length>=MAX_TEMPLATE_TAGS)return;
 content.value.tags=sortCanonicalTags([...editSelectedTags.value,tagValue]);
}
const sortOptions=computed(()=>[
 {label:t('market.sort.recommended'),value:'recommended'},
 {label:t('market.sort.publishedAt'),value:'published_at'},
]);
const paramTypeOptions=computed(()=>[
 {label:t('market.paramType.shortText'),value:'short_text'},
 {label:t('market.paramType.longText'),value:'long_text'},
 {label:t('market.paramType.singleSelect'),value:'single_select'},
 {label:t('market.paramType.multiSelect'),value:'multi_select'},
]);
const onboardingRequirementOptions=computed(()=>[
 {label:t('market.onboardingReq.required'),value:'required'},
 {label:t('market.onboardingReq.deferred'),value:'deferred'},
]);
function categoryLabel(value?: string) {
 const key=getCategoryLabelKey(value);
 return key?t(key):undefined;
}
function industryLabel(value?: string, cat?: string) {
 const def=getIndustryDef(value,cat);
 return def?t(def.labelKey):undefined;
}
function tagDimension(tag:string):MarketTagDimensionKey|undefined{return getTagDimension(tag);}
function tagTooltip(tag:string):string|undefined{
 const dim=getTagDimension(tag);
 if(!dim)return undefined;
 const def=MARKET_TAG_DIMENSIONS.find(entry=>entry.key===dim);
 return def?`${t(def.labelKey)}: ${formatTagLabel(tag)}`:undefined;
}
const displayItems=computed(()=>items.value.map(item=>({item,display:localizedTemplateContent(item,locale.value)})));
const selectedDisplay=computed(()=>selected.value?localizedTemplateContent(selected.value,locale.value):undefined);
const tagLookupTemplates=computed<AgentTemplate[]>(()=>{
 const activeIds=new Set(items.value.map(item=>item.id));
 return [...items.value,...Object.values(seenTemplatesById.value).filter(cached=>!activeIds.has(cached.id))];
});
function formatTagLabel(tag:string){return localizedTemplateTag(tag,tagLookupTemplates.value,locale.value);}
interface TagFilterGroup{key:MarketTagDimensionKey|'legacy';label:string;tags:string[]}
const tagFilterGroups=computed<TagFilterGroup[]>(()=>{
 const present=new Set<string>();
 for(const tag of [...availableTags.value,...selectedTags.value]){
  const key=tag.trim().toLowerCase();
  if(key)present.add(key);
 }
 const groups:TagFilterGroup[]=[];
 for(const dim of MARKET_TAG_DIMENSIONS){
  const tags=dim.tags.filter(item=>present.has(item.value.toLowerCase())).map(item=>item.value);
  if(tags.length)groups.push({key:dim.key,label:t(dim.labelKey),tags});
 }
 const legacySelected=selectedTags.value.filter(tag=>!getTagDef(tag));
 if(legacySelected.length){
  groups.push({key:'legacy',label:t('market.tagDim.legacy'),tags:legacySelected});
 }
 return groups;
});
const hasActiveFilters=computed(()=>Boolean(search.value.trim()||category.value||industry.value||selectedTags.value.length));
function isTagSelected(tag:string){const key=tag.toLowerCase();return selectedTags.value.some(entry=>entry.toLowerCase()===key);}
function toggleTag(tag:string){
 const key=tag.toLowerCase();
 if(isTagSelected(tag)){selectedTags.value=selectedTags.value.filter(entry=>entry.toLowerCase()!==key);}
 else{selectedTags.value=[...selectedTags.value,tag];}
}
function clearTags(){if(selectedTags.value.length)selectedTags.value=[];}
const rendered=computed(()=>selectedDisplay.value?renderInstruction(selectedDisplay.value,params.value):'');
const dirty=computed(()=>panel.value==='edit'&&JSON.stringify(content.value)!==baseline.value||panel.value==='create');
const guard=inject<{register:(v:typeof draft)=>void;unregister:(v:typeof draft)=>void}>('d2DraftGuard');
const draft={hasUnsaved:()=>dirty.value||busy.value,getLabel:()=>t('market.draft.label'),save:async()=>{if(panel.value==='edit'){await save();return !dirty.value}return false},discard:()=>{panel.value='';formError.value=''}};guard?.register(draft);
function close(){if(busy.value)return;if(dirty.value&&!confirm(t('market.draft.confirmLeave')))return;panel.value='';formError.value=''}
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
  const nextSeen:Record<string,AgentTemplate>={...seenTemplatesById.value};
  for(const tpl of result.items)nextSeen[tpl.id]=tpl;
  seenTemplatesById.value=nextSeen;
  availableTags.value=Array.isArray(result.available_tags)?result.available_tags:[...new Set(result.items.flatMap(item=>item.content.tags||[]))].sort((a,b)=>compareLocaleText(a,b));
 }catch(e){if(current===epoch)error.value=e instanceof Error?e.message:t('market.error.loadFailed')}finally{if(current===epoch)loading.value=false}
}
async function action(fn:()=>Promise<void>){if(busy.value)return;busy.value=true;formError.value='';const context=activeWorkspaceId.value+':'+official.value;try{await fn()}catch(e){if(context===activeWorkspaceId.value+':'+official.value)formError.value=e instanceof Error?e.message:t('market.error.actionFailed')}finally{if(context===activeWorkspaceId.value+':'+official.value)busy.value=false}}
function setScope(nextOfficial:boolean){
 if(official.value===nextOfficial)return;
 status.value='published';selectedTags.value=[];seenTemplatesById.value={};official.value=nextOfficial;formError.value='';
}
function applySearch(){if(search.value===q.value&&page.value===1){void load();return;}search.value=q.value;page.value=1;}
async function showTemplateStatus(nextStatus:TemplateStatus,{resetFilters=false}={}){
 const reload=status.value===nextStatus&&page.value===1&&(!resetFilters||(!search.value&&!category.value&&!industry.value&&!selectedTags.value.length));
 if(resetFilters){q.value='';search.value='';category.value='';industry.value='';selectedTags.value=[];}
 status.value=nextStatus;page.value=1;
 if(reload)await load();
}
function detail(tpl:AgentTemplate){selected.value=tpl;panel.value='detail';formError.value=''}
async function edit(tpl?:AgentTemplate){
 if(!canManage.value||tpl?.builtin_key)return;
 await action(async()=>{const current=epoch,w=activeWorkspaceId.value;
 const [v,p,s,m]=await Promise.all([tpl?templatesApi.get(w,official.value,tpl.id,true):Promise.resolve(undefined),allPages(n=>packagesApi.list(w,'',n)),allPages(n=>skillsApi.list(w,n)),allPages(n=>pluginsApi.list(w,n))]);
 if(current!==epoch)return;skills.value=s;plugins.value=m;packageChoice.value=null;selected.value=v;
 const draftContent=v?structuredClone(v.content):emptyContent();
 const rawTags=draftContent.tags||[];
 const canonicalTags=sortCanonicalTags(rawTags);
 hadLegacyTags.value=rawTags.length>0&&canonicalTags.length<rawTags.length;
 draftContent.tags=canonicalTags;
 const normalizedInd=normalizeIndustryKey(draftContent.industry,draftContent.category);
 draftContent.industry=normalizedInd;
 const indDef=getIndustryDef(normalizedInd);
 if(indDef&&draftContent.category&&!indDef.subcategories.some(sub=>sub.key===draftContent.category)){
  draftContent.category='';
 }
 content.value=draftContent;baseline.value=JSON.stringify(content.value);packages.value=p;history.value=v?(await templatesApi.versions(w,official.value,v.id)).items:[];if(current!==epoch)return;panel.value='edit';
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
  seenTemplatesById.value = {};
  official.value = false;
  q.value = ''; search.value = '';
  category.value = ''; industry.value = ''; selectedTags.value = [];
  status.value = 'draft';
  message.success(t('market.toast.copiedToWorkspace'));
 });
}
async function save(){await action(async()=>{const current=epoch, isNew=!selected.value;content.value.tags=sortCanonicalTags(content.value.tags||[]);const v=selected.value?await templatesApi.update(activeWorkspaceId.value,official.value,selected.value,{content:content.value}):await templatesApi.create(activeWorkspaceId.value,official.value,content.value);if(current!==epoch)return;selected.value=v;hadLegacyTags.value=false;content.value=structuredClone(v.content);baseline.value=JSON.stringify(content.value);message.success(t('market.toast.draftSaved'));if(isNew)await showTemplateStatus('draft',{resetFilters:true});else await load()})}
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
 const chosen=selectedIds(pack,kind);
 const list=defs.filter(d=>d.enabled && d.listed!==false || chosen.includes(d.id)).map(d=>({value:d.id,label:d.name}));
 for(const id of chosen) if(!list.some(item=>item.value===id))list.push({value:id,label:t('market.edit.boundResourceUnavailable')});
 return list;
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
  if(!def)throw new Error(t('market.error.resourceChanged'));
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
  const display=localizedTemplateContent(template,locale.value);
  name.value=display.name;
  params.value=Object.fromEntries(display.parameters.map(p=>[p.key,p.default??(p.type==='multi_select'?[]:'')]));
  editedInstruction.value=false;override.value='';step.value=1;panel.value='create';
 });
 if(current===epoch && formError.value && !panel.value)panel.value='detail';
}
function next(){
 formError.value='';
 if(step.value===1){if(!name.value.trim()){formError.value=t('market.create.errorNameRequired');return};for(const p of selectedDisplay.value?.parameters||[]){const v=params.value[p.key];if(p.required&&(!v||Array.isArray(v)&&!v.length)){formError.value=t('market.create.errorParamRequired',{label:p.label||p.key});return}}}
 if(step.value===2&&!models.value.some(m=>choiceValue(m)===model.value&&canRunModel(m))){formError.value=t('market.create.errorModelRequired');return}
 step.value++;
}
async function publish(){await action(async()=>{if(!selected.value)return;const current=epoch;const v=await templatesApi.publish(activeWorkspaceId.value,official.value,selected.value);if(current!==epoch)return;selected.value=v;content.value=structuredClone(v.content);baseline.value=JSON.stringify(content.value);message.success(t('market.status.published'));await showTemplateStatus('published')})}
async function listing(){await action(async()=>{if(!selected.value)return;const current=epoch;const v=await templatesApi.update(activeWorkspaceId.value,official.value,selected.value,{is_listed:!selected.value.is_listed});if(current!==epoch)return;selected.value=v;await showTemplateStatus(v.is_listed?'published':'unlisted')})}
async function remove(){await action(async()=>{if(!selected.value)return;const current=epoch;await templatesApi.remove(activeWorkspaceId.value,official.value,selected.value);if(current!==epoch)return;panel.value='';await load()})}
async function tryMarket(){
 const workspace=activeWorkspaceId.value, template=selected.value?.id;
 await start();
 if(workspace!==activeWorkspaceId.value || !template || template!==selected.value?.id || panel.value!=='create')return;
 if(!model.value){step.value=2;formError.value=models.value.some(m=>canRunModel(m))?t('market.create.errorModelRequired'):t('market.create.errorConfigureModelFirst');return}
 await create(true);
}
function buildSubmittedParameters(tpl:AgentTemplate,display:Content):Record<string,unknown>{
 const submitted:Record<string,unknown>={...params.value};
 for(const rawParam of tpl.content.parameters){
  if(rawParam.type!=='single_select'&&rawParam.type!=='multi_select')continue;
  const rawOpts=rawParam.options;
  const dispOpts=display.parameters.find(p=>p.key===rawParam.key)?.options;
  if(!rawOpts?.length||!dispOpts?.length)continue;
  const mapOption=(entry:unknown)=>{
   if(typeof entry!=='string'||rawOpts.includes(entry))return entry;
   const idx=dispOpts.indexOf(entry);
   return idx>=0&&rawOpts[idx]!==undefined?rawOpts[idx]:entry;
  };
  const val=submitted[rawParam.key];
  if(rawParam.type==='single_select')submitted[rawParam.key]=mapOption(val);
  else if(Array.isArray(val))submitted[rawParam.key]=val.map(mapOption);
 }
 return submitted;
}
async function create(requiredPackagesOnly=false){
 if(!selected.value)return;
 await action(async()=>{const current=epoch,w=activeWorkspaceId.value,tpl=selected.value!;
 const localeCopy=resolveTemplateLocaleCopy(tpl,locale.value);
 const display=localizedTemplateContent(tpl,locale.value);
 const submittedParams=localeCopy?buildSubmittedParameters(tpl,display):params.value;
 const instructionOverride=editedInstruction.value?override.value:localeCopy?.instruction_template?renderInstruction(display,params.value):undefined;
 let employee:Agent;
 try{employee=await templatesApi.createAgent(w,{...(requiredPackagesOnly===true?{required_packages_only:true}:{}),template_id:tpl.id,template_version_id:tpl.template_version_id,name:name.value,...(localeCopy?.role?{role:display.role}:{}),...modelSelection(model.value),harness:createHarness.value,parameters:submittedParams,...(instructionOverride!==undefined?{instruction_override:instructionOverride}:{})},AbortSignal.timeout(60000))}
 catch(e){if(!(e instanceof D2ApiError)){throw new Error(t('market.create.errorUncertain'))}throw e}
 if(current!==epoch)return;panel.value='';busy.value=false;message.success(t('market.toast.employeeCreated'));emit('navigate','employees',undefined,employee.id)
 })
}
watch([official,status,search,category,industry,selectedTags,sort],()=>{page.value=1},{flush:'sync'});
watch([activeWorkspaceId,official,status,search,category,industry,selectedTags,sort,page],()=>void load(),{immediate:true});
watch(activeWorkspaceId,()=>{++epoch;++collapseEpoch;collapseAbort?.abort();collapseBusy.value=false;collapseError.value='';panel.value='';formError.value='';status.value='published';q.value='';search.value='';category.value='';industry.value='';showExtendedIndustries.value=false;hadLegacyTags.value=false;selectedTags.value=[];availableTags.value=[];seenTemplatesById.value={};role.value='';busy.value=false;page.value=1;},{flush:'sync'});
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
<h1 class="market-page-label">{{ t('market.page.homeLabel') }}</h1>
<section v-if="assistantCards?.length" class="market-onboarding" :class="{ 'is-collapsed': isOnboardingCollapsed }" :aria-label="t('market.onboarding.title')">
  <div class="onboarding-header">
    <div class="onboarding-heading">
      <div class="onboarding-title-row">
        <h2>{{ t('market.onboarding.title') }}</h2>
        <span v-if="!isOnboardingCollapsed" class="onboarding-pill">{{ t('market.onboarding.samplePill') }}</span>
      </div>
    </div>
    <div class="onboarding-actions">
      <NButton v-if="assistantAgentId && canCreate" size="small" type="primary" secondary @click="emit('openAssistant')">{{ t('market.onboarding.openAssistant') }}</NButton>
      <NButton size="small" quaternary class="onboarding-toggle-btn" :loading="collapseBusy" :aria-expanded="!isOnboardingCollapsed" aria-controls="market-onboarding-cards" @click="toggleOnboarding">
        <template #icon>
          <svg class="onboarding-chevron" :class="{ 'is-collapsed': isOnboardingCollapsed }" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="m18 15-6-6-6 6" />
          </svg>
        </template>
        {{ isOnboardingCollapsed ? t('common.action.expand') : t('common.action.collapse') }}
      </NButton>
    </div>
  </div>
  <NAlert v-if="collapseError" type="error" class="onboarding-error" role="alert">{{ collapseError }}</NAlert>
  <div v-if="!isOnboardingCollapsed" id="market-onboarding-cards">
    <AssistantDemoCards :cards="assistantCards" hide-note illustrated @choose="card => emit('assistantDemo', card)" />
  </div>
</section>
<h2 class="market-section-title">{{ t('market.section.title') }}</h2>
<section v-if="!assistantCards?.length && assistantAgentId && canCreate" class="market-onboarding is-compact" :aria-label="t('market.onboarding.compactAriaLabel')">
  <div class="onboarding-header">
    <div class="onboarding-heading">
      <div class="onboarding-title-row"><h2>{{ t('market.onboarding.compactTitle') }}</h2></div>
    </div>
    <div class="onboarding-actions">
      <NButton size="small" type="primary" secondary @click="emit('openAssistant')">{{ t('market.onboarding.openAssistant') }}</NButton>
    </div>
  </div>
</section>
<div class="template-toolbar">
  <nav :aria-label="t('market.toolbar.scopeAriaLabel')">
    <NButton :type="official?'primary':'default'" :aria-pressed="official" :disabled="busy" @click="setScope(true)">{{ t('market.toolbar.official') }}</NButton>
    <NButton :type="!official?'primary':'default'" :aria-pressed="!official" :disabled="busy" @click="setScope(false)">{{ t('market.toolbar.workspace') }}</NButton>
  </nav>
  <NButton v-if="canManage" type="primary" :loading="busy && !panel" @click="edit()">{{ t('market.toolbar.newTemplate') }}</NButton>
</div>
<div class="filters">
  <NInput v-model:value="q" :disabled="busy" :placeholder="t('market.filter.searchPlaceholder')" @keyup.enter="applySearch" />
  <NButton :disabled="busy" @click="applySearch">{{ t('common.action.search') }}</NButton>
  <NSelect v-if="status==='published'" v-model:value="sort" :disabled="busy" :options="sortOptions"/>
  <NSelect v-if="canManage" v-model:value="status" :disabled="busy" :options="statusOptions" :input-props="{ 'aria-label': t('market.filter.statusAriaLabel') }"/>
</div>
<div class="taxonomy-nav">
  <div class="taxonomy-row industry-nav" role="group" :aria-label="t('market.filter.industryAriaLabel')">
    <span class="taxonomy-label">{{ t('market.filter.industryLabel') }}</span>
    <div class="taxonomy-pills">
      <button type="button" class="taxonomy-pill" :class="{ active: !industry }" :aria-pressed="!industry" :disabled="busy" @click="selectIndustry('')">{{ t('market.industry.all') }}</button>
      <button v-for="ind in coreIndustryTabs" :key="ind.key" type="button" class="taxonomy-pill" :class="{ active: industry===ind.key }" :aria-pressed="industry===ind.key" :disabled="busy" @click="selectIndustry(ind.key)">{{ ind.label }}</button>
      <template v-if="visibleExtendedIndustries">
        <button v-for="ind in extendedIndustryTabs" :key="ind.key" type="button" class="taxonomy-pill is-extended" :class="{ active: industry===ind.key }" :aria-pressed="industry===ind.key" :disabled="busy" @click="selectIndustry(ind.key)">{{ ind.label }}</button>
      </template>
      <button v-if="!isExtendedIndustrySelected" type="button" class="taxonomy-pill is-more" :aria-expanded="visibleExtendedIndustries" :disabled="busy" @click="showExtendedIndustries=!showExtendedIndustries">{{ visibleExtendedIndustries ? t('market.industry.lessToggle') : t('market.industry.moreToggle') }}</button>
    </div>
  </div>
  <div v-if="activeIndustryDef && activeSubcategoryTabs.length" class="taxonomy-row subcategory-nav" role="group" :aria-label="t('market.filter.subcategoryAriaLabel')">
    <span class="taxonomy-label">{{ t('market.filter.subcategoryLabel') }}</span>
    <div class="taxonomy-pills">
      <button type="button" class="subcategory-pill" :class="{ active: !category }" :aria-pressed="!category" :disabled="busy" @click="selectSubcategory('')">{{ t('market.subcategory.allInIndustry', { industry: t(activeIndustryDef.labelKey) }) }}</button>
      <button v-for="sub in activeSubcategoryTabs" :key="sub.key" type="button" class="subcategory-pill" :class="{ active: category===sub.key }" :aria-pressed="category===sub.key" :disabled="busy" @click="selectSubcategory(sub.key)">{{ sub.label }}</button>
    </div>
  </div>
  <div v-if="tagFilterGroups.length" class="tag-filter-bar" role="group" :aria-label="t('market.filter.tagAriaLabel')">
    <div class="tag-filter-head">
      <span class="taxonomy-label">{{ t('market.filter.tagLabel') }}</span>
      <span class="tag-filter-hint">{{ t('market.filter.tagHint') }}</span>
      <button v-if="selectedTags.length" type="button" class="tag-clear-btn" :disabled="busy" @click="clearTags">{{ t('market.filter.clearTags') }}</button>
    </div>
    <div class="tag-dimension-list">
      <div v-for="group in tagFilterGroups" :key="group.key" class="tag-dimension-row" :data-dim="group.key">
        <span class="tag-dimension-label"><i class="dim-dot" aria-hidden="true"></i>{{ group.label }}</span>
        <div class="tag-dimension-pills">
          <button v-for="tag in group.tags" :key="tag" type="button" class="tag-pill" :data-dim="group.key" :class="{ active: isTagSelected(tag) }" :aria-pressed="isTagSelected(tag)" :disabled="busy" @click="toggleTag(tag)">{{ formatTagLabel(tag) }}</button>
        </div>
      </div>
    </div>
  </div>
</div>
<NAlert v-if="formError && !panel" type="error">{{formError}}</NAlert>
<NAlert v-if="error" type="error">{{error}}<NButton @click="load">{{ t('common.action.retry') }}</NButton></NAlert><p v-else-if="loading">{{ t('market.list.loading') }}</p><div v-else-if="!items.length" class="empty"><h2>{{ hasActiveFilters ? t('market.list.emptyFiltered') : t('market.list.empty') }}</h2></div>
<div v-else class="grid">
  <article v-for="{ item, display } in displayItems" :key="item.id" class="template-card">
    <TemplateIdentity :template="item" :category="categoryLabel(display.category)" :industry="industryLabel(display.industry, display.category)" />
    <div class="card-body">
      <p v-if="display.role" class="role">{{ display.role }}</p>
      <div v-if="item.content.tags?.length" class="template-tags">
        <button v-for="tag in item.content.tags" :key="tag" type="button" class="template-tag" :data-dim="tagDimension(tag)" :title="tagTooltip(tag)" :class="{ active: isTagSelected(tag) }" :disabled="busy" @click="toggleTag(tag)">#{{ formatTagLabel(tag) }}</button>
      </div>
      <div v-if="display.deliverables" class="deliverables">
        <h3>{{ t('market.field.deliverables') }}</h3>
        <p>{{ display.deliverables }}</p>
      </div>
      <div v-if="status!=='published'" class="status">{{ item.status==='draft' ? t('market.status.draft') : t('market.status.unlisted') }}</div>
    </div>
    <div class="card-actions">
      <div class="template-action-buttons">
        <NButton v-if="status==='published'" secondary size="small" :disabled="busy" @click="detail(item)">{{ t('common.action.viewDetails') }}</NButton>
        <NButton v-if="canManage && !item.builtin_key" secondary size="small" :disabled="busy" @click="edit(item)">{{ t('market.action.editTemplate') }}</NButton>
        <NButton v-if="status==='published' && canCreate && item.is_listed && item.template_version_id" type="primary" secondary size="small" :disabled="busy" @click="start(item)">{{ t('market.action.useTemplate') }}</NButton>
      </div>
    </div>
  </article>
</div>
<NPagination v-if="!loading && !error && total>20" :disabled="busy" v-model:page="page" :item-count="total" :page-size="20"/>
<NDrawer :show="!!panel" :width="'min(900px,96vw)'" :mask-closable="!busy" :close-on-esc="!busy" @update:show="open=>{if(!open)close()}"><NDrawerContent :title="panel==='edit'?t('market.drawer.editTitle'):panel==='create'?t('market.drawer.createTitle'):(selectedDisplay?.name||t('market.drawer.detailTitle'))"><template #header><strong>{{panel==='edit'?t('market.drawer.editHeader'):panel==='create'?t('market.drawer.createHeader'):t('market.drawer.detailTitle')}}</strong><NButton quaternary :disabled="busy" @click="close">{{ t('common.action.close') }}</NButton></template>
<NAlert v-if="formError" type="error">{{formError}}</NAlert>
<template v-if="panel==='detail'&&selected&&selectedDisplay">
  <TemplateIdentity class="detail-identity" :template="selected" :category="categoryLabel(selectedDisplay.category)" :industry="industryLabel(selectedDisplay.industry, selectedDisplay.category)" />
  <div v-if="selected.content.tags?.length" class="detail-tags">
    <span v-for="tag in selected.content.tags" :key="tag" class="template-tag is-static" :data-dim="tagDimension(tag)" :title="tagTooltip(tag)">#{{ formatTagLabel(tag) }}</span>
  </div>
  <p class="detail-role">{{ selectedDisplay.role }}</p><p v-if="selected.builtin_key"><NButton v-if="canManageWorkspaceTemplates" size="small" :disabled="busy" @click="copyToWorkspace">{{ t('market.detail.copyToWorkspace') }}</NButton></p><div v-if="selectedDisplay.deliverables" class="deliverables"><h3>{{ t('market.field.deliverables') }}</h3><p>{{ selectedDisplay.deliverables }}</p></div>
  <h3 v-if="selectedDisplay.packages.length">{{ t('market.detail.presetCapabilities') }}</h3><article v-for="p in selectedDisplay.packages" :key="p.package_key"><h4>{{p.name}}</h4><p>{{p.description}}</p><small>{{p.onboarding_requirement==='deferred'?t('market.detail.onboardingDeferred'):t('market.detail.onboardingRequired')}}</small></article><h3>{{ t('market.detail.prerequisites') }}</h3><p>{{selectedDisplay.model_requirements||t('market.detail.defaultModelRequirements')}}</p><h3 v-if="selectedDisplay.examples.length">{{ t('market.detail.examplesHeading') }}</h3><article v-for="ex in selectedDisplay.examples" :key="ex.key"><h4>{{ex.title}}</h4><pre>{{ex.text}}</pre><h4 v-if="ex.output">{{ t('market.detail.exampleOutput') }}</h4><pre v-if="ex.output" class="example-output">{{ex.output}}</pre></article><details><summary>{{ t('market.field.viewInstruction') }}</summary><pre>{{selectedDisplay.instruction_template}}</pre></details><NAlert type="info">{{ t('market.detail.updateNote') }}</NAlert><NButton v-if="selected.builtin_key==='market-reporter' && canCreate && selected.is_listed" :disabled="busy" @click="tryMarket">{{ t('market.detail.tryMarketReporter') }}</NButton><NButton type="primary" :disabled="!canCreate||!selected.is_listed||busy" @click="start()">{{canCreate?t('market.action.useTemplate'):t('market.detail.memberRequired')}}</NButton></template>
<template v-if="panel==='edit'"><p v-if="selected">{{ selected.published_version_id ? t('market.edit.versionStatusPublished', { version: selected.sequence }) : t('market.edit.versionStatusUnpublished', { version: selected.sequence }) }}</p><NForm :disabled="busy" label-placement="top"><NFormItem :label="t('market.edit.fieldName')"><NInput v-model:value="content.name" maxlength="100"/></NFormItem><NFormItem :label="t('market.edit.fieldRole')"><NInput v-model:value="content.role" type="textarea"/></NFormItem><NFormItem :label="t('market.edit.fieldIndustry')"><NSelect :value="content.industry || null" @update:value="onEditIndustryChange" :options="editIndustryOptions" clearable :placeholder="t('market.edit.industryPlaceholder')"/></NFormItem><NFormItem :label="t('market.edit.fieldCategory')"><NSelect :value="content.category || null" @update:value="v => content.category = v || ''" :options="editSubcategoryOptions" :disabled="busy || !editSubcategoryOptions.length" :placeholder="editSubcategoryOptions.length ? t('market.edit.categoryPlaceholder') : t('market.edit.categorySelectIndustryFirst')"/></NFormItem><NFormItem :label="t('market.filter.tagLabel')"><div class="edit-tag-picker"><p class="edit-tag-guide">{{ t('market.edit.tagsGuide', { count: editSelectedTags.length, max: MAX_TEMPLATE_TAGS, dims: editSelectedDimCount }) }}</p><NAlert v-if="hadLegacyTags" type="warning" class="edit-tag-legacy-alert">{{ t('market.edit.tagsLegacyNotice') }}</NAlert><div v-for="dim in editTagDimensions" :key="dim.key" class="tag-dimension-row" :data-dim="dim.key"><span class="tag-dimension-label"><i class="dim-dot" aria-hidden="true"></i>{{ dim.label }}</span><div class="tag-dimension-pills"><button v-for="item in dim.tags" :key="item.value" type="button" class="tag-pill" :data-dim="dim.key" :class="{ active: isEditTagSelected(item.value) }" :aria-pressed="isEditTagSelected(item.value)" :disabled="busy || (!isEditTagSelected(item.value) && editSelectedTags.length >= MAX_TEMPLATE_TAGS)" @click="toggleEditTag(item.value)">{{ item.label }}</button></div></div></div></NFormItem><NFormItem :label="t('market.edit.fieldAudience')"><NInput v-model:value="content.audience"/></NFormItem><NFormItem :label="t('market.field.deliverables')"><NInput v-model:value="content.deliverables"/></NFormItem><NFormItem :label="t('market.edit.fieldInstruction')"><NInput v-model:value="content.instruction_template" type="textarea" :autosize="{minRows:6}"/></NFormItem>
<h3>{{ t('market.edit.paramsHeading') }}</h3><p>{{ t('market.edit.paramsHint') }}</p><article v-for="(p,i) in content.parameters" :key="i"><NInput v-model:value="p.key" :placeholder="t('market.edit.paramKeyPlaceholder')"/><NInput v-model:value="p.label" :placeholder="t('market.edit.paramLabelPlaceholder')"/><NInput v-model:value="p.description" :placeholder="t('market.edit.paramDescPlaceholder')"/><NSelect v-model:value="p.type" :options="paramTypeOptions"/><NSelect v-if="p.type.includes('select')" :value="p.options||[]" @update:value="v=>p.options=v" multiple filterable tag :placeholder="t('market.edit.paramOptionsPlaceholder')"/><NInput v-if="!p.type.includes('select')" :value="typeof p.default==='string'?p.default:''" @update:value="v=>{if(v)p.default=v;else delete p.default}" :placeholder="t('market.edit.paramDefaultPlaceholder')"/><NCheckbox v-model:checked="p.required">{{ t('common.state.required') }}</NCheckbox><NButton size="small" @click="content.parameters.splice(i,1)">{{ t('market.edit.removeParam') }}</NButton></article><NButton @click="content.parameters.push({key:'',label:'',description:'',type:'short_text',required:true})">{{ t('market.edit.addParam') }}</NButton>
<h3>{{ t('market.edit.packagesHeading') }}</h3>
<p>{{ t('market.edit.packagesHint') }}</p>
<div class="filters">
  <NButton @click="newPackage()">{{ t('market.edit.newPackage') }}</NButton>
  <template v-if="packages.length">
    <NSelect v-model:value="packageChoice" :options="packages.map(p=>({label:p.name,value:p.id}))" :placeholder="t('market.edit.packageTemplatePlaceholder')"/>
    <NButton :disabled="!packageChoice" @click="addPackage">{{ t('market.edit.addPackage') }}</NButton>
  </template>
</div>
<article v-for="p in content.packages" :key="p.package_key">
  <NInput v-model:value="p.name" :placeholder="t('market.edit.packageNamePlaceholder')" maxlength="100"/>
  <NInput v-model:value="p.description" type="textarea" :placeholder="t('market.edit.packageDescPlaceholder')"/>
  <NSelect v-model:value="p.onboarding_requirement" :options="onboardingRequirementOptions"/>
  <NFormItem :label="t('market.edit.fieldSkills')">
    <NSelect multiple filterable :virtual-scroll="skills.length>50" :value="selectedIds(p,'skill')" :options="options(p,'skill')"
      @update:value="ids=>setResources(p,'skill',ids)" :placeholder="t('market.edit.skillsPlaceholder')"/>
  </NFormItem>
  <NFormItem :label="t('market.edit.fieldPlugins')">
    <NSelect multiple filterable :virtual-scroll="plugins.length>50" :value="selectedIds(p,'plugin')" :options="options(p,'plugin')"
      @update:value="ids=>setResources(p,'plugin',ids)" :placeholder="t('market.edit.pluginsPlaceholder')"/>
  </NFormItem>
  <NButton size="small" @click="removePackage(p)">{{ t('market.edit.removePackage') }}</NButton>
</article>
<NFormItem :label="t('market.edit.fieldModelRequirements')"><NInput v-model:value="content.model_requirements" type="textarea"/></NFormItem><h3>{{ t('market.edit.examplesHeading') }}</h3><p>{{ t('market.edit.examplesHint') }}</p><article v-for="(ex,i) in content.examples" :key="i"><NInput v-model:value="ex.title" :placeholder="t('market.edit.exampleTitlePlaceholder')"/><NInput v-model:value="ex.text" type="textarea" :placeholder="t('market.edit.exampleTaskPlaceholder')"/><NInput v-model:value="ex.output" type="textarea" :placeholder="t('market.edit.exampleOutputPlaceholder')"/><NSelect v-model:value="ex.package_keys" multiple :options="content.packages.map(p=>({label:p.name,value:p.package_key}))" :placeholder="t('market.edit.examplePackagesPlaceholder')"/><NButton @click="content.examples.splice(i,1)">{{ t('market.edit.removeExample') }}</NButton></article><NButton @click="content.examples.push({key:'example_'+Date.now(),title:'',text:'',output:'',package_keys:[]})">{{ t('market.edit.addExample') }}</NButton>
</NForm><footer><NButton type="primary" :loading="busy" @click="save">{{ t('market.edit.saveDraft') }}</NButton><NButton v-if="selected" :disabled="dirty||busy" @click="publish">{{selected.is_listed?t('market.edit.publishNewVersion'):t('market.edit.publishAndList')}}</NButton><NButton v-if="selected?.published_version_id" :disabled="dirty||busy" @click="listing">{{selected.is_listed?t('market.edit.unlist'):t('market.edit.relist')}}</NButton><NPopconfirm v-if="selected&&!selected.published_version_id" @positive-click="remove"><template #trigger><NButton :disabled="busy">{{ t('market.edit.deleteUnpublished') }}</NButton></template>{{ t('market.edit.deleteConfirm') }}</NPopconfirm></footer><details v-if="history.length"><summary>{{ t('market.edit.saveHistory') }}</summary><p v-for="v in history" :key="v.id">v{{v.sequence}} · {{v.published_at?t('market.edit.historyEverPublished'):t('market.status.draft')}} {{v.change_note}}</p></details></template>
<template v-if="panel==='create'&&selected&&selectedDisplay"><NSteps :current="step" size="small"><NStep :title="t('market.create.stepRole')"/><NStep :title="t('market.create.stepModel')"/><NStep :title="t('market.create.stepConfirm')"/></NSteps><NForm :disabled="busy" label-placement="top"><div v-if="step===1"><h3>{{selectedDisplay.name}} · v{{selected.sequence}}</h3><NFormItem :label="t('market.create.fieldEmployeeName')"><NInput v-model:value="name" maxlength="100"/></NFormItem><NFormItem v-for="p in selectedDisplay.parameters" :key="p.key" :label="p.label||p.key" :required="p.required"><NSelect v-if="p.type.includes('select')" :value="params[p.key] as string|string[]" @update:value="v=>params[p.key]=v" :multiple="p.type==='multi_select'" :options="(p.options||[]).map(x=>({label:x,value:x}))"/><NInput v-else :value="String(params[p.key]??'')" @update:value="v=>params[p.key]=v" :type="p.type==='long_text'?'textarea':'text'" :placeholder="p.description"/></NFormItem><details><summary>{{ t('market.field.viewInstruction') }}</summary><pre>{{rendered}}</pre><NCheckbox :checked="editedInstruction" @update:checked="v=>{editedInstruction=v;if(v)override=rendered}">{{ t('market.create.customInstruction') }}</NCheckbox><NInput v-if="editedInstruction" v-model:value="override" type="textarea" :autosize="{minRows:6}"/></details></div><div v-if="step===2"><h3>{{ t('market.create.modelStepHeading') }}</h3><NSelect :value="model || null" :options="modelOptions(models)" :placeholder="t('market.create.modelPlaceholder')" @update:value="v=>chooseModel(v||'')"/><NFormItem v-if="modelProtocol" :label="t('workforce.employees.engineLabel')"><EmployeeHarnessField :protocol="modelProtocol" v-model:value="createHarness" /></NFormItem><p>{{selectedDisplay.model_requirements}}</p><p v-if="model.startsWith('platform:') && models.find(m=>choiceValue(m)===model)?.protocol!=='codex_local'">{{ t('market.create.platformModelBillingNote') }}</p><h3>{{ t('market.create.presetPackagesHeading') }}</h3><article v-for="p in selectedDisplay.packages" :key="p.package_key"><h4>{{p.name}}</h4><p>{{p.description}}</p><p>{{p.plugins.length?t('market.create.connectAfterCreation'):t('market.create.noExtraAccount')}} · {{p.onboarding_requirement==='deferred'?t('market.onboardingReq.deferred'):t('market.create.connectBeforeUse')}}</p></article><NAlert v-if="!models.some(m=>canRunModel(m))" type="warning">{{ t('market.create.noModelWarning') }}</NAlert></div><div v-if="step===3"><h3>{{ t('market.create.confirmHeading', { name }) }}</h3><p>{{ t('market.create.summarySource', { name: selectedDisplay.name, version: selected.sequence }) }}</p><p>{{ t('market.create.summaryModel', { name: models.find(m=>choiceValue(m)===model)?.name ?? '' }) }}</p><p>{{ t('market.create.summaryHarness', { name: harnessLabel(createHarness) }) }}</p><p>{{ t('market.create.summaryCapabilities', { capabilities: selectedDisplay.packages.map(p=>p.name).join(listSeparator()) }) }}</p><NAlert type="info">{{ t('market.create.scopeInfoNote') }}</NAlert><pre>{{editedInstruction?override:rendered}}</pre></div></NForm><footer><NButton v-if="step>1" :disabled="busy" @click="step--">{{ t('common.action.prev') }}</NButton><NButton v-if="step<3" type="primary" @click="next">{{ t('common.action.next') }}</NButton><NButton v-else type="primary" :loading="busy" :disabled="busy" @click="create()">{{ t('market.drawer.createHeader') }}</NButton></footer></template>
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
.filters, footer { display: flex; gap: 12px; margin: 16px 0; }
.filters { flex-wrap: wrap; align-items: center; }
.filters > .n-input { flex: 1 1 260px; min-width: 180px; }
.filters .n-select { min-width: 140px; max-width: 210px; }
.taxonomy-nav {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0 0 20px;
  padding: 14px 16px;
  border: 1px solid #e6ebf2;
  border-radius: 12px;
  background: #fafbfd;
}
.taxonomy-row { display: flex; align-items: flex-start; gap: 10px; }
.taxonomy-label {
  flex: 0 0 auto;
  min-width: 44px;
  padding-top: 5px;
  font-size: 12px;
  font-weight: 600;
  color: #596575;
}
.taxonomy-pills { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; flex: 1; min-width: 0; }
.taxonomy-pill, .subcategory-pill {
  appearance: none;
  border: 1px solid #d7e0ea;
  background: #ffffff;
  color: #334155;
  border-radius: 999px;
  padding: 5px 13px;
  font-size: 13px;
  font-weight: 500;
  line-height: 1.35;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}
.taxonomy-pill:hover:not(:disabled), .subcategory-pill:hover:not(:disabled) {
  border-color: #93b4f5;
  color: #1d4ed8;
  background: #f4f8ff;
}
.taxonomy-pill.active {
  background: #1d4ed8;
  border-color: #1d4ed8;
  color: #ffffff;
}
.taxonomy-pill.is-more {
  border-style: dashed;
  color: #64748b;
  background: transparent;
}
.subcategory-nav {
  padding-top: 10px;
  border-top: 1px dashed #e2e8f0;
}
.subcategory-pill {
  padding: 4px 11px;
  font-size: 12px;
}
.subcategory-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.taxonomy-pill:disabled, .subcategory-pill:disabled { opacity: 0.6; cursor: not-allowed; }
.tag-filter-bar {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid #edf0f4;
}
.tag-filter-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.tag-filter-head .taxonomy-label { padding-top: 0; }
.tag-filter-hint { font-size: 12px; color: #7b8794; }
.tag-clear-btn {
  margin-inline-start: auto;
  appearance: none;
  border: 0;
  background: transparent;
  color: #1d4ed8;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 6px;
}
.tag-clear-btn:hover:not(:disabled) { background: #eff6ff; }
.tag-clear-btn:disabled { opacity: 0.5; cursor: not-allowed; }
.tag-dimension-list { display: flex; flex-direction: column; gap: 8px; }
.tag-dimension-row { display: flex; align-items: flex-start; gap: 10px; }
.tag-dimension-label {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 78px;
  padding-top: 4px;
  font-size: 12px;
  font-weight: 500;
  color: #526071;
}
.dim-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #94a3b8;
  flex-shrink: 0;
}
.tag-dimension-row[data-dim="capability"] .dim-dot { background: #2563eb; }
.tag-dimension-row[data-dim="collaboration"] .dim-dot { background: #059669; }
.tag-dimension-row[data-dim="ecosystem"] .dim-dot { background: #7c3aed; }
.tag-dimension-pills { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; flex: 1; min-width: 0; }
.tag-pill {
  appearance: none;
  border: 1px solid #d7e0ea;
  background: #ffffff;
  color: #3a4a5e;
  border-radius: 999px;
  padding: 3px 11px;
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}
.tag-pill:hover:not(:disabled) { border-color: #93b4f5; color: #1d4ed8; background: #f4f8ff; }
.tag-pill[data-dim="capability"]:hover:not(:disabled) { border-color: #93c5fd; color: #1d4ed8; background: #eff6ff; }
.tag-pill[data-dim="collaboration"]:hover:not(:disabled) { border-color: #6ee7b7; color: #047857; background: #ecfdf5; }
.tag-pill[data-dim="ecosystem"]:hover:not(:disabled) { border-color: #c4b5fd; color: #6d28d9; background: #f5f3ff; }
.tag-pill.active { background: #1d4ed8; border-color: #1d4ed8; color: #ffffff; }
.tag-pill[data-dim="capability"].active { background: #1d4ed8; border-color: #1d4ed8; color: #ffffff; }
.tag-pill[data-dim="collaboration"].active { background: #047857; border-color: #047857; color: #ffffff; }
.tag-pill[data-dim="ecosystem"].active { background: #6d28d9; border-color: #6d28d9; color: #ffffff; }
.tag-pill:disabled { opacity: 0.45; cursor: not-allowed; }
.edit-tag-picker {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  background: #fafbfd;
}
.edit-tag-guide { margin: 0; font-size: 12px; color: #526071; line-height: 1.45; }
.edit-tag-legacy-alert { margin: 0; }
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
.template-tag[data-dim="capability"] { background: #eff6ff; border-color: #cfe0fc; color: #1d4ed8; }
.template-tag[data-dim="collaboration"] { background: #ecfdf5; border-color: #bdebd8; color: #047857; }
.template-tag[data-dim="ecosystem"] { background: #f5f3ff; border-color: #ddd6fe; color: #6d28d9; }
.template-tag:hover:not(:disabled):not(.is-static) { filter: brightness(0.96); }
.template-tag.active { background: #1d4ed8; border-color: #1d4ed8; color: #ffffff; font-weight: 500; }
.template-tag[data-dim="collaboration"].active { background: #047857; border-color: #047857; color: #ffffff; }
.template-tag[data-dim="ecosystem"].active { background: #6d28d9; border-color: #6d28d9; color: #ffffff; }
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
  .taxonomy-nav { padding: 12px; }
  .taxonomy-row, .tag-dimension-row { flex-direction: column; gap: 6px; }
  .taxonomy-label, .tag-dimension-label { min-width: 0; padding-top: 0; }
  .grid { gap: 14px; }
}
</style>
