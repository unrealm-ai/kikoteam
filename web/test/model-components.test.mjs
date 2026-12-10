import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import {Window} from 'happy-dom';
import {parse,compileScript} from '@vue/compiler-sfc';
import esbuild from 'esbuild';
const window=new Window({url:'http://127.0.0.1:5173/'});
for(const name of ['window','document','navigator','HTMLElement','Element','SVGElement','Node','Text','Comment','Image','InputEvent','MouseEvent','KeyboardEvent','HTMLInputElement','Document','MutationObserver','ResizeObserver','getComputedStyle','requestAnimationFrame','cancelAnimationFrame']){
 if(name==='window')globalThis.window=window;else if(window[name]!==undefined)Object.defineProperty(globalThis,name,{configurable:true,writable:true,value:typeof window[name]==='function'&&['getComputedStyle','requestAnimationFrame','cancelAnimationFrame'].includes(name)?window[name].bind(window):window[name]});
}
const built=await esbuild.build({stdin:{contents:"export {default as PlatformModelsPanel} from './src/direction2/views/PlatformModelsPanel.vue'; export {default as OfficialModelsView} from './src/direction2/views/OfficialModelsView.vue'; export {modelOptions} from './src/direction2/api/models'; export {activeWorkspaceId} from './src/direction2/api/client'; export {createApp,h,nextTick} from 'vue'; export {NMessageProvider} from 'naive-ui';",resolveDir:process.cwd(),loader:'ts'},bundle:true,write:false,format:'esm',platform:'node',define:{'import.meta.env.VITE_PLATFORM_REAL':'true','import.meta.env.DEV':'false'},plugins:[{name:'vue-test',setup(build){build.onLoad({filter:/\.vue$/},async({path})=>{const source=await fs.readFile(path,'utf8');const {descriptor}=parse(source);return {contents:compileScript(descriptor,{id:path,inlineTemplate:true}).content,loader:'ts'};});}}]});
const {PlatformModelsPanel,OfficialModelsView,modelOptions,activeWorkspaceId,createApp,h,NMessageProvider,nextTick}=await import(`data:text/javascript;base64,${Buffer.from(built.outputFiles[0].text).toString('base64')}`);
const pause=async()=>{await new Promise(r=>setTimeout(r,40));await nextTick()};
const profile={id:'p',name:'Existing',description:'',protocol:'chat_completions',base_url:'https://model.example/v1',model_id:'m',version:3,has_key:true,vision_status:'unknown',enabled:true,is_default:false};
const result=(text='passed',image='unknown')=>({receipt:text==='passed'?'receipt':'',expires_at:new Date(Date.now()+60000).toISOString(),text:{status:text,output:'ACTUAL TEXT OUTPUT',duration_ms:4},image:{status:image,output:'ACTUAL IMAGE OUTPUT',issue:image==='unknown'?'timeout':'',duration_ms:8}});
const button=(text)=>[...document.querySelectorAll('button')].find(b=>b.textContent.trim()===text);
async function mount({role='owner',items=[profile],testResponse=result(),testHandler,saveHandler,developerMode=true,codexModels=[]}={}){
 const calls=[];
 globalThis.fetch=async(url,init={})=>{
  calls.push({url,init,body:init.body?JSON.parse(init.body):null});
  if(url.endsWith('/local-codex/discover'))return Response.json({items:codexModels});
  if(url.endsWith('/test'))return testHandler?testHandler():Response.json(testResponse);
  if(init.method==='PATCH'||init.method==='POST')return saveHandler?saveHandler():Response.json(profile);
  if(url.includes('/model-profiles'))return Response.json({items,total:items.length,page:1,page_size:20,developer_mode_enabled:developerMode});
  return Response.json({role});
 };
 activeWorkspaceId.value='w';
 const host=document.createElement('div');document.body.appendChild(host);
 const app=createApp({render:()=>h(NMessageProvider,null,{default:()=>h(PlatformModelsPanel)})});app.mount(host);await pause();
 return {calls,async cleanup(){app.unmount();host.remove();await pause();}};
}
async function edit(){button('编辑配置').click();await pause()}
test('Actual case outputs visible; unknown image permits saving after passed text',async()=>{
 const m=await mount();try{await edit();assert.ok(button('保存配置').disabled);button('测试连接').click();await pause();assert.match(document.body.textContent,/ACTUAL TEXT OUTPUT/);assert.match(document.body.textContent,/ACTUAL IMAGE OUTPUT/);assert.match(document.body.textContent,/图片测试 · 不确定/);assert.equal(button('保存配置').disabled,false);button('保存配置').click();await pause();const save=m.calls.find(c=>c.init.method==='PATCH');assert.ok(save);assert.equal(save.body.test_receipt,'receipt');assert.equal(save.body.version,3);assert.equal('api_key' in save.body,false);}finally{await m.cleanup()}
});
test('Failed text cannot save even if image passed; unsupported image does not block passed text',async()=>{
 for(const [text,image,disabled]of[['failed','passed',true],['passed','unsupported',false]]){const m=await mount({testResponse:result(text,image)});try{await edit();button('测试连接').click();await pause();assert.equal(button('保存配置').disabled,disabled);}finally{await m.cleanup()}}
});
test('Editing during in-flight probe ignores late success and cannot save stale config',async()=>{
 let finish;const pending=new Promise(r=>{finish=r});const m=await mount({testHandler:()=>pending});try{await edit();button('测试连接').click();await pause();const input=[...document.querySelectorAll('input')].find(i=>i.value==='m');input.value='changed';input.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();finish(Response.json(result()));await pause();assert.ok(button('保存配置').disabled);assert.doesNotMatch(document.body.textContent,/ACTUAL TEXT OUTPUT/);}finally{await m.cleanup()}
});
test('Expired receipt cannot save; members cannot mutate model configurations',async()=>{
 let m=await mount({testResponse:{...result(),expires_at:'2000-01-01T00:00:00Z'}});try{await edit();button('测试连接').click();await pause();assert.ok(button('保存配置').disabled);assert.match(document.body.textContent,/测试结果已过期/);}finally{await m.cleanup()}
 m=await mount({role:'member'});try{assert.equal(button('+ 添加模型配置'),undefined);assert.equal(button('编辑配置'),undefined);assert.match(document.body.textContent,/当前仅可查看/);}finally{await m.cleanup()}
});
test('Workspace switch closes editor and discards old test result',async()=>{
 let finish;const pending=new Promise(r=>{finish=r});const m=await mount({testHandler:()=>pending});try{await edit();button('测试连接').click();await pause();activeWorkspaceId.value='new-workspace';await pause();finish(Response.json(result()));await pause();assert.doesNotMatch(document.body.textContent,/ACTUAL TEXT OUTPUT/);assert.ok(m.calls.some(c=>c.url.includes('/workspaces/new-workspace/model-profiles')));}finally{await m.cleanup()}
});
test('Changing name invalidates receipt and entering a replacement key needs no checkbox',async()=>{
 const m=await mount();try{await edit();button('测试连接').click();await pause();assert.equal(button('保存配置').disabled,false);const input=[...document.querySelectorAll('input')].find(i=>i.value==='Existing');input.value='Renamed';input.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();assert.ok(button('保存配置').disabled);
 assert.equal(document.querySelector('[role=checkbox]'), null);
 fillKey('replacement-key');
 await pause();
 button('测试连接').click();
 await pause();
 const probe=m.calls.filter(c=>c.url.endsWith('/test')).at(-1);
 assert.equal(probe.body.api_key,'replacement-key');

 }finally{await m.cleanup()}
});
test('Successful save remains successful when the following list refresh fails',async()=>{
 const m=await mount();try{await edit();button('测试连接').click();await pause();const original=globalThis.fetch;globalThis.fetch=async(url,init={})=>init.method==='PATCH'?original(url,init):Response.json({error:{message:'refresh-only-failed'}},{status:503});button('保存配置').click();await pause();assert.match(document.body.textContent,/模型配置已保存/);assert.match(document.body.textContent,/refresh-only-failed/);assert.doesNotMatch(document.body.textContent,/保存失败/);}finally{await m.cleanup()}
});
test('Changed Base URL must explicitly replace credentials before any probe is sent',async()=>{
 const m=await mount();try{await edit();const input=[...document.querySelectorAll('input')].find(i=>i.value==='https://model.example/v1');input.value='https://other.example/v1';input.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();button('测试连接').click();await pause();assert.equal(m.calls.some(c=>c.url.endsWith('/test')),false);assert.match(document.body.textContent,/避免将旧密钥发往其他服务/);fillKey('new-key');await pause();button('测试连接').click();await pause();const probe=m.calls.find(c=>c.url.endsWith('/test'));assert.ok(probe);assert.equal(probe.body.api_key,'new-key');}finally{await m.cleanup()}
});
test('Revoked/unvalidated profile cannot simply be enabled without retesting',async()=>{
 const m=await mount({items:[{...profile,validated:false,has_key:false,enabled:false}]});try{assert.ok(button('启用').disabled);assert.match(document.body.textContent,/待重新测试/);assert.ok(button('编辑配置'));}finally{await m.cleanup()}
});

function fillKey(value) {
 const input = document.querySelector('input[type=password]');
 assert.ok(input);
 input.value = value;
 input.dispatchEvent(new window.Event('input', {bubbles:true}));
}
test('New and previously keyless models require a nonblank credential before probing', async () => {
 for (const existing of [false, true]) {
  const m = await mount({items:existing ? [{...profile, has_key:false}] : []});
  try {
   button(existing ? '编辑配置' : '+ 添加模型配置').click();
   await pause();
   fillKey('  ');
   button('测试连接').click();
   await pause();
   assert.match(document.body.textContent, /请填写 API Key/);
   assert.equal(m.calls.some(c => c.url.endsWith('/test')), false);
   assert.equal(button('保存配置').disabled, true);
  } finally { await m.cleanup(); }
 }
});

async function chooseLocalCodex(){
 const tab=[...document.querySelectorAll('[role="tab"]')].find(t=>t.textContent.trim()==='本地 Codex');
 assert.ok(tab,'本地 Codex tab');
 tab.click(); await pause();
}
async function inputValue(id,value){
 const input=document.getElementById(id);
 assert.ok(input,id);
 input.value=value;
 input.dispatchEvent(new window.Event('input',{bubbles:true}));
 await pause();
}

test('Catalog discovery on add gives API-only and local Codex tabs; catalog save needs no separate probe', async()=>{
 const models=[{id:'gpt-6-sol',is_default:true},{id:'gpt-6-astra',reasoning:{options:['low','high','ultra'],default:'high'}}];
 const m=await mount({items:[],codexModels:models});
 try {
  assert.equal(m.calls.filter(c=>c.url.endsWith('/local-codex/discover')).length,0);
  button('+ 添加模型配置').click(); await pause();
  assert.ok(document.querySelector('input[type=password]'));
  fillKey('discarded-provider-key');
  const protocol=document.querySelector('.n-base-selection');
  protocol.dispatchEvent(new window.MouseEvent('click',{bubbles:true})); await pause();
  const options=[...document.querySelectorAll('.n-base-select-option')];
  assert.equal(options.length,3);
  assert.ok(!options.some(n=>n.textContent.includes('本地 Codex')));
  await chooseLocalCodex();
  assert.equal(document.querySelector('input[type=password]'),null);
  assert.equal(document.getElementById('workspace-model-id'),null);
  assert.equal(button('测试连接'),undefined);
  assert.equal(button('保存配置').disabled,false);
  const select=document.querySelector('[data-testid="local-codex-model-select"] .n-base-selection');
  select.dispatchEvent(new window.MouseEvent('click',{bubbles:true})); await pause();
  const astra=[...document.querySelectorAll('.n-base-select-option')].find(n=>n.textContent.trim()==='gpt-6-astra');
  assert.ok(astra); astra.click(); await pause();
  const effort=document.querySelector('[data-testid="codex-model-default-effort"] .n-base-selection');
  assert.ok(effort);
  effort.dispatchEvent(new window.MouseEvent('click',{bubbles:true})); await pause();
  const ultra=[...document.querySelectorAll('.n-base-select-option')].find(n=>n.textContent.trim()==='ultra');
  assert.ok(ultra); ultra.click(); await pause();
  button('保存配置').click(); await pause();
  assert.equal(m.calls.filter(c=>c.url.endsWith('/local-codex/discover')).length,1);
  assert.equal(m.calls.some(c=>c.url.endsWith('/test')),false);
  assert.deepEqual(m.calls.find(c=>c.url.endsWith('/local-codex')).body, {
    name:'', description:'', model_id:'gpt-6-astra', codex_default_effort:'ultra',
  });
  button('+ 添加模型配置').click(); await pause();
  assert.equal(m.calls.filter(c=>c.url.endsWith('/local-codex/discover')).length,2);
 } finally { await m.cleanup(); }
});

test('Unavailable local Codex leaves the API form unchanged without switching tabs',async()=>{
 const m=await mount({items:[],codexModels:[]});
 try {
  button('+ 添加模型配置').click(); await pause();
  assert.equal(document.querySelector('[role="tab"]'),null);
  assert.ok(document.getElementById('workspace-model-id'));
  assert.ok(document.querySelector('input[type=password]'));
  assert.ok(button('测试连接'));
  assert.equal(m.calls.filter(c=>c.url.endsWith('/local-codex/discover')).length,1);
 } finally { await m.cleanup(); }
});

test('Official models offer API protocols only and keep usage receipt and prices',async()=>{
 const calls=[];
 globalThis.fetch=async(url,init={})=>{
  calls.push({url,method:init.method,body:init.body?JSON.parse(init.body):null});
  if(url.endsWith('/test'))return Response.json({connected:true,usage_available:true,receipt:'api-verified',expires_at:new Date(Date.now()+60000).toISOString()});
  if(init.method==='POST')return Response.json({});
  return Response.json({items:[],total:0});
 };
 const host=document.createElement('div'); document.body.appendChild(host);
 const app=createApp({render:()=>h(OfficialModelsView)});
 app.mount(host);
 try {
  await pause();
  button('添加官方模型').click(); await pause();
  const selection=document.querySelector('.n-base-selection');
  assert.ok(selection);
  selection.dispatchEvent(new window.MouseEvent('click',{bubbles:true})); await pause();
  const options=[...document.querySelectorAll('.n-base-select-option')];
  assert.equal(options.length,3);
  assert.ok(!options.some(n=>n.textContent.includes('本地 Codex')));
  const responses=options.find(n=>n.textContent.includes('Responses'));
  assert.ok(responses);
  responses.click(); await pause();
  assert.ok(document.querySelector('input[type=password]'));
  await inputValue('official-model-name','Hosted Responses');
  await inputValue('official-model-id','gpt-model');
  await inputValue('official-model-input-price','120');
  await inputValue('official-model-output-price','450');
  button('测试连接').click(); await pause();
  assert.match(document.body.textContent,/已收到流式计费用量/);
  assert.equal(calls.find(c=>c.url.endsWith('/test')).body.protocol,'openai_responses');
  button('保存').click(); await pause();
  const save=calls.find(c=>c.method==='POST'&&c.url.endsWith('/platform-models'));
  assert.equal(save.body.test_receipt,'api-verified');
  assert.equal('harness' in save.body,false);
  assert.doesNotMatch(document.body.textContent,/执行引擎/);
  assert.equal(save.body.prices.input,'120');
  assert.equal(save.body.prices.output,'450');
 } finally { app.unmount(); host.remove(); await pause(); }
});


test('Switch off hides local Codex for new models and leaves saved profiles visible', async () => {
 const stored={...profile,id:'local',name:'Saved local profile',protocol:'codex_local',base_url:'',has_key:false,validated:true};
 const m=await mount({items:[profile,stored],developerMode:false});
 try {
  assert.match(document.body.textContent,/Saved local profile/);
  assert.match(document.body.textContent,/开发者模式已关闭/);
  button('+ 添加模型配置').click(); await pause();
  document.querySelector('.n-base-selection').dispatchEvent(new window.MouseEvent('click',{bubbles:true})); await pause();
  const options=[...document.querySelectorAll('.n-base-select-option')].map(n=>n.textContent.trim());
  assert.ok(options.includes('OpenAI Responses'));
  assert.ok(!options.includes('本地 Codex'));
  assert.equal(m.calls.some(c=>c.url.endsWith('/local-codex/discover')),false);
 } finally { await m.cleanup(); }
});
