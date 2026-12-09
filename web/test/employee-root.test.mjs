import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import {Window} from 'happy-dom';
import {parse,compileScript} from '@vue/compiler-sfc';
import esbuild from 'esbuild';
const window=new Window({url:'http://127.0.0.1:5173/#/?ws=w&view=employees'});
for(const name of ['Event','EventTarget','PointerEvent','location','history','window','document','navigator','HTMLElement','Element','SVGElement','Node','Text','Comment','Image','InputEvent','MouseEvent','KeyboardEvent','HTMLInputElement','Document','MutationObserver','ResizeObserver','getComputedStyle','requestAnimationFrame','cancelAnimationFrame']){
 if(name==='window')globalThis.window=window;else if(window[name]!==undefined)Object.defineProperty(globalThis,name,{configurable:true,writable:true,value:typeof window[name]==='function'&&['getComputedStyle','requestAnimationFrame','cancelAnimationFrame'].includes(name)?window[name].bind(window):window[name]});
}
const built=await esbuild.build({stdin:{contents:"export {default as RootApp} from './src/App.vue'; export {default as EmployeeAvatar} from './src/direction2/components/D2EmployeeAvatar.vue'; export {activeWorkspaceId} from './src/direction2/api/client'; export {createApp,h,nextTick,ref} from 'vue'; export {NMessageProvider,NDialogProvider} from 'naive-ui';",resolveDir:process.cwd(),loader:'ts'},bundle:true,write:false,format:'esm',platform:'node',loader:{'.css':'empty'},define:{'import.meta.env.VITE_PLATFORM_REAL':'true','import.meta.env.DEV':'false'},plugins:[{name:'vue-test',setup(build){build.onLoad({filter:/\.vue$/},async({path})=>{const source=await fs.readFile(path,'utf8');const {descriptor}=parse(source);return {contents:compileScript(descriptor,{id:path,inlineTemplate:true}).content,loader:'ts'};});}}]});
const {RootApp,EmployeeAvatar,activeWorkspaceId,createApp,h,NMessageProvider,NDialogProvider,nextTick,ref}=await import(`data:text/javascript;base64,${Buffer.from(built.outputFiles[0].text).toString('base64')}`);
const pause=async()=>{await new Promise(r=>setTimeout(r,40));await nextTick()};
test('Actual root app provides dialog context and employee page remains mounted through dirty-close confirmation',async()=>{
 const errors=[],requests=[];
 const agent={id:'a',name:'Original Employee',role:'Engineering',avatar:'cn-v2-02',instruction:'',model_profile_id:'m',model_name:'Model',model_available:true,enabled:true,version:3,config_version:2,admission_epoch:1,harness:'pi'};
 globalThis.fetch=async(url,init={})=>{
 requests.push({url,init});
  if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test'}});
  if(url.includes('/api/v1/workspaces?'))return Response.json({items:[{id:'w',name:'Workspace',role:'owner',version:1}],total:1});
  if(url.includes('/model-profiles'))return Response.json({items:[{id:'m',name:'Model',enabled:true,validated:true,is_default:true}],total:1,page:1,page_size:20});
  if(url.includes('/agents?'))return Response.json({items:[agent],total:1,page:1,page_size:20});
  if(url.endsWith('/agents/a'))return Response.json(agent);
  if(url.endsWith('/usage-config'))return Response.json({version:2,usage_config:{access:{mode:'all',allow:[],deny:[],group_members_enabled:true},history:{}}});
  if(url.endsWith('/trigger-rules'))return Response.json({version:1,rules:[]});
  if(url.includes('/capability-packages'))return Response.json({items:[],total:0,page:1,page_size:20});
  if(url.endsWith('/triggers'))return Response.json({items:[]});
  if(url.includes('/trigger-notification-targets'))return Response.json({items:[],truncated:false});
  if(url.endsWith('/channels/feishu/registration'))return Response.json({registration:null,permissions:[]});
  if(/\/channels\/(feishu|dingtalk|wecom)$/.test(url))return Response.json({error:{code:'channel_not_configured',message:'not configured'}},{status:404});
  if(url==='/api/v1/workspaces/w')return Response.json({id:'w',name:'Workspace',role:'owner',version:1});
  return Response.json({error:{message:'not implemented'}},{status:404});
 };
 const host=document.createElement('div');document.body.appendChild(host);
 // No test-created providers: use exactly App -> Direction2App as production does.
 const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
 try{
  await pause();await pause();
  const button=text=>[...document.querySelectorAll('button')].find(b=>b.textContent.trim()===text);
  assert.deepEqual(errors,[]);assert.ok(button('管理配置'));
  assert.ok(document.querySelector('article')); // Original directory, not the replacement page.
  assert.equal(document.title,'AI 员工 · Workspace · KIKO 企业级AI员工云平台');
  assert.equal(document.querySelector('.brand-logo').title,'KIKO 企业级AI员工云平台');
  assert.equal(document.querySelector('.brand-logo .platform-tag').textContent,'企业级AI员工云平台');
  assert.equal(document.querySelector('.brand-logo img').getAttribute('src'),'/brand/mark.svg');
  assert.equal(document.querySelector('.d2-page-header h1').textContent,'AI 员工');
  button('管理配置').click();await pause();
  const persona=[...document.querySelectorAll('.n-tabs-tab')].find(t=>t.textContent.trim()==='设定与模型');assert.ok(persona);persona.click();await pause();
  const input=document.querySelector('.emp-name-input input');assert.ok(input);input.value='Draft';input.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();
  button('← 返回员工列表').click();await pause();assert.match(document.body.textContent,/存在未保存的配置草稿/);assert.ok(button('继续编辑'));assert.ok(document.querySelector('.employee-detail-container'));assert.deepEqual(errors,[]);
  button('继续编辑').click();await pause();assert.equal(document.querySelector('.emp-name-input input').value,'Draft');assert.ok(document.querySelector('.employee-detail-container'));
  assert.ok(requests.every(r=>r.url.startsWith('/api/v1/')));assert.equal(requests.some(r=>r.init.method && r.init.method!=='GET'),false);assert.deepEqual(errors,[]);
 }finally{app.unmount();host.remove();await pause()}
});

test('Employee directory quick create preselects only a usable Pi model and keeps CX selectable',async()=>{
 const local={id:'local-cx',name:'Mac Codex',protocol:'codex_local',harness:'codex',enabled:true,validated:true,is_default:false};
 const cx={...local,id:'responses-cx',name:'Responses CX',protocol:'openai_responses'};
 const pi={...cx,id:'responses-pi',name:'Responses Pi',harness:'pi'};
 for(const models of [[local,cx,{...pi,id:'disabled-pi',enabled:false},pi],[local,cx]]){
  const calls=[];
  globalThis.fetch=async(url,init={})=>{
   if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test'}});
   if(url.includes('/api/v1/workspaces?'))return Response.json({items:[{id:'w',name:'Workspace',role:'owner',version:1}],total:1});
   if(url==='/api/v1/workspaces/w')return Response.json({id:'w',name:'Workspace',role:'owner',version:1});
   if(url.includes('/model-profiles'))return Response.json({items:models,total:models.length,page:1,page_size:20});
   if(url.includes('/agents?'))return Response.json({items:[],total:0,page:1,page_size:20});
   if(url.endsWith('/agents')&&init.method==='POST'){
    const body=JSON.parse(init.body);calls.push(body);
    return Response.json({id:'new-agent',...body,model_name:'New model',enabled:true,version:1,config_version:1,admission_epoch:1,harness:models.find(m=>m.id===body.model_profile_id)?.harness});
   }
   return Response.json({error:{message:'not implemented'}},{status:404});
  };
  window.history.replaceState(null,'','/#/?ws=w&view=employees');
  const host=document.createElement('div');document.body.appendChild(host);
  const errors=[];
  const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
  const button=text=>[...document.querySelectorAll('button')].find(b=>b.textContent.trim()===text);
  try {
   await pause();await pause();
   button('+ 新建 AI 员工').click();await pause();await pause();
   const field=document.querySelector('.n-modal input[placeholder^="例如：SRE"]');
   assert.ok(field);field.value='New employee';field.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();
   if(models.length===2){
    assert.ok(button('创建并进入渠道配置').disabled);
    const selection=document.querySelector('.n-modal .n-base-selection');
    assert.ok(selection);selection.dispatchEvent(new window.MouseEvent('click',{bubbles:true}));await pause();
    selection.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Enter',bubbles:true}));await pause();
   }else{
    assert.match(document.querySelector('.n-modal .n-base-selection').textContent,/Responses Pi/);
   }
   button('创建并进入渠道配置').click();await pause();
   assert.equal(calls.length,1);
   assert.equal(calls[0].model_profile_id,models.length===2?local.id:pi.id);
   assert.equal('harness' in calls[0],false);
   assert.deepEqual(errors,[]);
  }finally{app.unmount();host.remove();await pause()}
 }
});

test('Market is the first and default destination, but explicit links still open their view',async()=>{
 const ws={id:'w',name:'Workspace',role:'owner',version:1};
 globalThis.fetch=async url=>{
  if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test'}});
  if(url.includes('/api/v1/workspaces?'))return Response.json({items:[ws],total:1});
  if(url==='/api/v1/workspaces/w')return Response.json(ws);
  if(url.includes('agent-templates'))return Response.json({items:[],total:0,page:1,page_size:20});
  return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
 };
 window.localStorage.setItem('kiko:d2:sidebar-collapsed','0'); // An old expanded preference must not carry over.
 for(const [initial,expected,view] of [
  ['/','首页','market'],
  ['/#/?ws=w','首页','market'],
  ['/#/?ws=w&view=settings','设置','settings'],
  ['/#/?ws=w&view=home','首页','home']
 ]) {
  window.history.replaceState(null,'',initial);
  const host=document.createElement('div');document.body.appendChild(host);
  const errors=[];
  const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
  try{
   await pause();await pause();
   const sidebar=host.querySelector('.d2-rail-nav');
   assert.ok(sidebar.classList.contains('collapsed'));
   assert.equal(sidebar.querySelector('.rail-collapse-btn'),null);
   const rail=[...host.querySelectorAll('nav[aria-label="主导航"] button')];
   assert.equal(rail[0]?.getAttribute('aria-label'),'首页');
   assert.equal(rail[0]?.getAttribute('aria-current'),view==='market'?'page':null);
   assert.equal(rail.filter(button=>button.getAttribute('aria-label')==='首页').length,1);
   assert.ok(rail.some(button=>button.getAttribute('aria-label')==='AI 员工'));
   assert.equal(document.title,`${expected} · Workspace · KIKO 企业级AI员工云平台`);
   assert.equal(window.location.hash,`#/?ws=w&view=${view}`);
   if(view==='market')assert.equal(host.querySelector('.market-section-title')?.textContent,'AI 员工市场');
   if(view==='home'){
    host.querySelector('.brand-logo').click();await pause();
    assert.equal(window.location.hash,'#/?ws=w&view=market');
    assert.equal(host.querySelector('.market-section-title')?.textContent,'AI 员工市场');
    assert.ok(sidebar.classList.contains('collapsed')); // Desktop rail remains fixed collapsed across navigation.
   }
   assert.deepEqual(errors,[]);
  }finally{app.unmount();host.remove();await pause()}
 }
});

test('Registration opens the correct home for direct, referral and workspace invites; existing login preserves deep links',async()=>{
 const ws={id:'new-personal',name:'Personal',role:'owner',version:1};
 const invited={id:'invited-team',name:'Invited Team',role:'member',version:1};
 for(const [entry,initial] of [
  ['password','/#/?ws=previous&view=settings&sub=platform-admin'],
  ['code','/#/?ws=previous&view=settings&sub=members'],
  ['referral','/r/34a8a019-934c-4ae2-9300-12aae338a4cf#/?ws=previous&view=settings'],
  ['workspace-link','/invite/team-token#/?ws=previous&view=settings'],
  ['workspace-email','/?invitation_token=team-token#/?ws=previous&view=settings'],
  ['login','/#/?ws=new-personal&view=settings'],
 ]){
  const code=['code','referral','workspace-email'].includes(entry), requests=[], errors=[];
  const workspaceInvite=entry.startsWith('workspace-');
  let registered=false, accepted=false;
  const session={user:{id:'new-user',name:'Test',email:'new@example.test'},workspaces:[ws]};
  globalThis.fetch=async(url,init={})=>{
   if(url==='/api/v1/me')return registered?Response.json({user:session.user}):Response.json({error:{code:'unauthorized'}},{status:401});
   if(url.includes('/api/v1/workspaces?'))return Response.json({items:accepted?[ws,invited]:[ws]});
   if(url==='/api/v1/invitations/team-token')return Response.json({kind:entry==='workspace-email'?'email':'link',status:'valid',workspace_name:invited.name});
   if(url==='/api/v1/invitations/team-token/accept'){
    assert.ok(registered);assert.equal(init.method,'POST');accepted=true;return Response.json({workspace_id:invited.id});
   }
   if(url==='/api/v1/auth/options')return Response.json({registration_verification_required:code,email_code_enabled:code,password_registration_enabled:!code});
   if(url==='/api/v1/auth/email-codes')return Response.json({challenge_id:'fixture-code',expires_at:'2099-01-01T00:00:00Z',resend_after:1});
   if(url==='/api/v1/auth/registrations'||url==='/api/v1/auth/sessions'){
    requests.push([url,JSON.parse(init.body)]);registered=true;return Response.json(session);
   }
   if(url==='/api/v1/workspaces/new-personal')return Response.json(ws);
   if(url==='/api/v1/workspaces/invited-team')return Response.json(invited);
   if(url.includes('agent-templates'))return Response.json({items:[],total:0,page:1,page_size:20});
   return Response.json({error:{code:'not_found'}},{status:404});
  };
  activeWorkspaceId.value='';
  window.history.replaceState(null,'',initial);
  const host=document.createElement('div');document.body.appendChild(host);
  const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
  const until=async(predicate)=>{
   for(let attempt=0;attempt<50;attempt++){if(predicate())return;await pause();}
   assert.ok(predicate(),entry);
  };
  try{
   if(workspaceInvite){
    const inviteLogin=()=>[...host.querySelectorAll('button')].find(button=>button.textContent.trim()==='登录或注册后加入');
    await until(inviteLogin);inviteLogin().click();
   }
   await until(()=>host.querySelector('form'));
   if(entry!=='login'&&entry!=='referral'){
    const register=[...host.querySelectorAll('.n-tabs-tab')].find(tab=>tab.textContent.trim()==='注册');
    assert.ok(register);register.click();
   }
   const formSelector=entry==='login'?'form input[autocomplete=current-password]':'form input[autocomplete=name]';
   await until(()=>host.querySelector(formSelector));
   const form=host.querySelector(formSelector).closest('form');
   const edit=(selector,value)=>{
    const input=form.querySelector(selector);assert.ok(input,selector);
    input.value=value;input.dispatchEvent(new window.Event('input',{bubbles:true}));
   };
   edit('input[type=email]',session.user.email);
   if(entry!=='login')edit('input[autocomplete=name]','Test');
   if(code){
    await until(()=>{const button=form.querySelector('.send-code-btn');return button&&!button.disabled;});
    const send=form.querySelector('.send-code-btn');send.click();
    await until(()=>send.textContent.includes('1s 后重发'));
    edit('input[autocomplete=one-time-code]','123456');
   }else edit('input[type=password]','fixture-password');
   form.dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true}));
   await until(()=>host.querySelector('nav[aria-label="主导航"]'));
   assert.equal(window.location.pathname,'/');
   assert.equal(window.location.search,'');
   assert.equal(window.location.hash,'#/?ws='+(workspaceInvite?invited.id:ws.id)+'&view='+(entry==='login'?'settings':'market'));
   assert.equal(accepted,workspaceInvite);
   assert.equal(requests.length,1);
   assert.equal(requests[0][0],entry==='login'?'/api/v1/auth/sessions':'/api/v1/auth/registrations');
   if(entry==='referral')assert.equal(requests[0][1].referral_code,'34a8a019-934c-4ae2-9300-12aae338a4cf');
   if(entry!=='login')assert.equal(host.querySelector('.market-section-title')?.textContent,'AI 员工市场');
   assert.deepEqual(errors,[]);
  }finally{app.unmount();host.remove();await pause()}
 }
});

test('Public task link mounts the task page without the workbench sidebar',async()=>{
 const requests=[];
 globalThis.fetch=async url=>{
  requests.push(url);
  return Response.json({error:{code:'not_found',message:'任务已失效'}},{status:404});
 };
 window.history.replaceState(null,'','/tasks/synthetic-token');
 const host=document.createElement('div');document.body.appendChild(host);
 const app=createApp(RootApp);app.mount(host);
 try{
  await pause();
  assert.ok(host.querySelector('.public-task'));
  assert.equal(host.querySelector('.d2-rail-nav'),null);
  assert.equal(host.querySelector('nav[aria-label="主导航"]'),null);
  assert.equal(host.querySelector('.public-task-signin a')?.getAttribute('target'),'_blank');
  assert.deepEqual(requests,['/api/v1/public/task-detail']);
 }finally{app.unmount();host.remove();window.history.replaceState(null,'','/');await pause()}
});

test('Platform administration is a standalone page with top-level user management for real platform administrators only',async()=>{
 const ws={id:'w',name:'Workspace',role:'owner',version:1};
 for(const scenario of [
  {admin:true,link:'view=settings',failWorkspace:false,expectedHash:'#/?ws=w&view=settings'},
  {admin:true,link:'view=settings',failWorkspace:true,expectedHash:'#/?ws=w&view=settings'},
  {admin:true,link:'view=platform-admin',failWorkspace:true,expectedHash:'#/?ws=w&view=platform-admin'},
  {admin:true,link:'view=settings&sub=platform-admin',failWorkspace:false,expectedHash:'#/?ws=w&view=platform-admin'},
  {admin:true,link:'view=platform-admin&sub=registration',failWorkspace:false,expectedHash:'#/?ws=w&view=platform-admin&sub=registration'},
  {admin:true,link:'view=platform-admin&sub=accounts',failWorkspace:false,expectedHash:'#/?ws=w&view=platform-admin'},
  {admin:false,link:'view=platform-admin',failWorkspace:false,expectedHash:'#/?ws=w&view=settings'},
  {admin:false,link:'view=settings&sub=platform-admin',failWorkspace:false,expectedHash:'#/?ws=w&view=settings'}
 ]) {
  const canOpen=scenario.admin;
  const opensAdminDirectly=canOpen&&scenario.link!=='view=settings';
  const opensRegistrationDirectly=scenario.link==='view=platform-admin&sub=registration';
  const requests=[];
  const accountRequests=()=>requests.filter(url=>url.includes('/accounts?'));
  const creditSettingRequests=()=>requests.filter(url=>url.endsWith('/credit-settings'));
  globalThis.fetch=async url=>{
   requests.push(url);
   if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test',is_platform_admin:scenario.admin}});
   if(url.includes('/api/v1/workspaces?'))return Response.json({items:[ws],total:1});
   if(url==='/api/v1/workspaces/w'&&!scenario.failWorkspace)return Response.json(ws);
   if(url.includes('/accounts?'))return Response.json({items:[],total:0});
   if(url.endsWith('/credit-settings'))return Response.json({signup_bonus:'0',version:1});
   if(url.endsWith('/platform/referral-settings'))return Response.json({enabled:false,version:0});
   if(url.endsWith('/platform/mail-settings'))return Response.json({
    version:0,source:'unset',enabled:false,registration_verification_required:false,
    address:'',host:'',username:'',from:'',implicit_tls:false,password_configured:false
   });
   return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
  };
  window.history.replaceState(null,'',`/#/?ws=w&${scenario.link}`);
  const host=document.createElement('div');document.body.appendChild(host);
  const errors=[];
  const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
  const button=(root,label)=>[...root.querySelectorAll('button')].find(node=>node.textContent.trim()===label);
  try{
   await pause();await pause();
   const adminRailBtn=host.querySelector('nav[aria-label="主导航"] [aria-label="平台管理"]');
   const settingsRailBtn=host.querySelector('nav[aria-label="主导航"] [aria-label="设置"]');
   assert.equal(Boolean(adminRailBtn),canOpen);
   assert.ok(settingsRailBtn);
   assert.equal(window.location.hash,scenario.expectedHash);
   if(!canOpen){
    assert.deepEqual([...host.querySelectorAll('.settings-main-tabs .n-tabs-tab')].map(t=>t.textContent.trim()),['工作区设置','成员与权限']);
    assert.equal(host.querySelector('.accounts'),null);
    assert.deepEqual(accountRequests(),[]);
    assert.deepEqual(creditSettingRequests(),[]);
    window.history.replaceState(null,'','/#/?ws=w&view=settings&sub=platform-admin');
    window.dispatchEvent(new window.Event('hashchange'));await pause();
    assert.equal(window.location.hash,'#/?ws=w&view=settings');
    assert.equal(host.querySelector('.accounts'),null);
   }else{
    if(!opensAdminDirectly){
     if(scenario.failWorkspace){
      assert.match(host.textContent,/无法加载工作区设置/);
      assert.equal(host.querySelectorAll('.settings-main-tabs .n-tabs-tab').length,0);
     }else{
      assert.deepEqual([...host.querySelectorAll('.settings-main-tabs .n-tabs-tab')].map(t=>t.textContent.trim()),['工作区设置','成员与权限']);
     }
     assert.deepEqual(accountRequests(),[]);
     assert.deepEqual(creditSettingRequests(),[]);
     adminRailBtn.click();await pause();
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin');
    }else if(scenario.failWorkspace){
     assert.equal(requests.includes('/api/v1/workspaces/w'),false);
    }
    assert.equal(host.querySelector('.d2-page-header h1')?.textContent,'平台管理');
    assert.match(document.title,/^平台管理 · Workspace/);
    assert.equal(adminRailBtn.getAttribute('aria-current'),'page');
    const sectionLabels=[...host.querySelectorAll('.admin-subnav button')].map(node=>node.textContent.trim());
    assert.equal(sectionLabels[0],'用户管理');
    assert.equal(sectionLabels[1],'注册与邀请');
    assert.equal(sectionLabels.includes('账户与注册'),false);
    if(opensRegistrationDirectly){
     assert.equal(accountRequests().length,0);
     assert.equal(creditSettingRequests().length,1);
     button(host,'用户管理').click();await pause();
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin');
     assert.equal(accountRequests().length,1);
    }else{
     assert.equal(accountRequests().length,1);
     assert.equal(creditSettingRequests().length,0);
    }
    if(scenario.link==='view=settings'&&!scenario.failWorkspace){
     // Verify avatar popover also exposes synced entry for platform admin.
     host.querySelector('.unified-account-card').click();await pause();
     const menu=document.querySelector('.account-popover-menu');
     assert.deepEqual([...menu.querySelectorAll('.popover-nav-list button')].map(b=>b.textContent.trim()),['工作区设置','平台管理','我的积分','退出登录']);
     host.querySelector('.unified-account-card').click();await pause();

     // Dirty edits survive section switching and hashchange within platform-admin, and trigger shell guard on view leave.
     button(host,'注册与邀请').click();await pause();
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin&sub=registration');
     assert.equal(creditSettingRequests().length,1);
     const customSMTP=[...host.querySelectorAll('.n-radio')].find(node=>node.textContent.trim()==='自定义 SMTP');
     assert.ok(customSMTP);
     customSMTP.click();await pause();
     const field=host.querySelector('#platform-smtp-address');
     assert.ok(field);
     field.value='smtp.example.test:587';field.dispatchEvent(new window.Event('input',{bubbles:true}));await pause();
     assert.equal(button(host,'注册与邀请').classList.contains('has-unsaved-dot'),true);

     // Switching back to top-level 用户管理 keeps draft without modal.
     window.history.replaceState(null,'','/#/?ws=w&view=platform-admin');
     window.dispatchEvent(new window.Event('hashchange'));await pause();
     assert.doesNotMatch(document.body.textContent,/存在未保存的配置/);
     assert.equal(button(host,'注册与邀请').classList.contains('has-unsaved-dot'),true);

     // Leaving platform-admin triggers unified shell unsaved guard.
     settingsRailBtn.click();await pause();
     assert.match(document.body.textContent,/存在未保存的配置/);
     assert.match(document.body.textContent,/「平台管理」/);
     assert.ok(host.querySelector('.accounts'));
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin');
     button(document,'取消 (继续编辑)').click();await pause();
     button(host,'注册与邀请').click();await pause();
     assert.equal(host.querySelector('#platform-smtp-address').value,'smtp.example.test:587');
     settingsRailBtn.click();await pause();
     button(document,'放弃修改并离开').click();await pause();
     assert.equal(host.querySelector('.accounts'),null);
     assert.equal(window.location.hash,'#/?ws=w&view=settings');

     // Legacy hashchange link redirects admin to standalone platform-admin page.
     window.history.replaceState(null,'','/#/?ws=w&view=settings&sub=platform-admin');
     window.dispatchEvent(new window.Event('hashchange'));await pause();
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin');
     assert.ok(host.querySelector('.accounts'));

     // Avatar menu entry also navigates cleanly from settings to platform-admin.
     settingsRailBtn.click();await pause();
     host.querySelector('.unified-account-card').click();await pause();
     const popoverAdminBtn=button(document.querySelector('.account-popover-menu'),'平台管理');
     assert.ok(popoverAdminBtn);
     popoverAdminBtn.click();await pause();
     assert.equal(window.location.hash,'#/?ws=w&view=platform-admin');
     settingsRailBtn.click();await pause();
    }else{
     settingsRailBtn.click();await pause();
    }
    assert.equal(host.querySelector('.accounts'),null);
    assert.equal(window.location.hash,'#/?ws=w&view=settings');
   }
   assert.ok(!requests.includes('/api/v1/auth/options'));
   assert.deepEqual(errors,[]);
  }finally{app.unmount();host.remove();await pause()}
 }
});

test('KIKO assistant shortcut renders in global topbar-right instead of left main nav and toggles active state', async () => {
 const ws={id:'w',name:'Workspace',role:'owner',version:1};
 const assistantAgent={id:'a',name:'KIKO 助手',role:'体验助手',avatar:'cn-v2-01',instruction:'',model_profile_id:'m',model_name:'Model',model_available:true,enabled:true,version:1,config_version:1,admission_epoch:1,harness:'pi'};
 const otherAgent={...assistantAgent,id:'b',name:'普通员工'};
 const directRequests=[];
 globalThis.fetch=async (url,init={})=>{
  if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test'}});
  if(url.includes('/api/v1/workspaces?'))return Response.json({items:[ws],total:1});
  if(url==='/api/v1/workspaces/w')return Response.json(ws);
  if(url==='/api/v1/workspaces/w/assistant')return Response.json({agent_id:'a',cards:[]});
  if(url.includes('agent-templates'))return Response.json({items:[],total:0,page:1,page_size:20});
  if(url.includes('/agents?'))return Response.json({items:[assistantAgent,otherAgent],total:2,page:1,page_size:20});
  if(url.includes('/conversations?'))return Response.json({items:[],next_cursor:null});
  if(url.endsWith('/conversations/group-a'))return Response.json({id:'group-a',agent_id:'a',chat_session_id:null,lifecycle:'active'});
  if(url.endsWith('/web-direct')){
   const {agent_id}=JSON.parse(init.body);
   directRequests.push(agent_id);
   return Response.json({id:'direct-'+agent_id,agent_id,chat_session_id:null,lifecycle:'active'});
  }
  if(url.includes('/sessions?'))return Response.json({items:[],next_cursor:null});
  return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
 };
 window.history.replaceState(null,'','/#/?ws=w&view=market');
 const host=document.createElement('div');document.body.appendChild(host);
 const errors=[];
 const mount=()=>{const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);return app};
 let app=mount();
 try{
  await pause();await pause();
  const rail=host.querySelector('nav[aria-label="主导航"]');
  assert.equal(rail?.querySelector('[aria-label="KIKO 助手"]'),null);
  const topbarBtn=host.querySelector('.d2-topbar .topbar-center .assistant-pill-btn');
  const railAnchor=host.querySelector('.d2-rail-nav .rail-kiko-anchor');
  assert.ok(topbarBtn);
  assert.ok(railAnchor);
  assert.equal(topbarBtn.getAttribute('aria-label'),'KIKO 助手');
  assert.equal(topbarBtn.querySelector('img').getAttribute('src'),'/brand/kiko-assistant-nav.svg');
  assert.equal(topbarBtn.classList.contains('is-active'),false);
  assert.equal(railAnchor.classList.contains('active'),false);
  assert.ok(host.querySelector('.market-onboarding.is-compact'));
  topbarBtn.click();await pause();await pause();
  assert.equal(window.location.hash,'#/?ws=w&view=chat&emp=a');
  assert.equal(topbarBtn.classList.contains('is-active'),true);
  assert.equal(railAnchor.classList.contains('active'),true);
  assert.equal(host.querySelector('.unified-fallback-header img').getAttribute('src'),'/brand/kiko-assistant-idle.svg');
  const conversations=host.querySelector('.conversation-workspace');
  assert.ok(conversations.classList.contains('mobile-chat'),'shortcut opens the chat even on first list load');
  host.querySelector('.unified-fallback-header .back').click();await pause();
  assert.equal(conversations.classList.contains('mobile-chat'),false);
  topbarBtn.click();await pause();
  assert.ok(conversations.classList.contains('mobile-chat'),'same shortcut reopens chat after returning to the mobile list');
  window.history.replaceState(null,'','/#/?ws=w&view=chat&sub=group-a&emp=a');
  window.dispatchEvent(new window.Event('hashchange'));await pause();await pause();
  assert.equal(window.location.hash,'#/?ws=w&view=chat&sub=group-a&emp=a');
  assert.equal(topbarBtn.classList.contains('is-active'),false,'a source conversation is not the assistant private chat');
  const startChatBtn=[...host.querySelectorAll('button')].find(b=>b.textContent.includes('发起对话'));
  assert.ok(startChatBtn);startChatBtn.click();await pause();
  const otherBtn=[...document.querySelectorAll('.modal-agent-item')].find(b=>b.textContent.includes('普通员工'));
  assert.ok(otherBtn);otherBtn.click();await pause();
  assert.equal(window.location.hash,'#/?ws=w&view=chat&emp=b');
  assert.equal(topbarBtn.classList.contains('is-active'),false);
  assert.equal(directRequests.at(-1),'b');
  app.unmount();
  directRequests.length=0;
  app=mount();await pause();await pause();
  assert.equal(directRequests.at(-1),'b','refresh opens the newly selected direct conversation');
  assert.equal(host.textContent.includes('来源对话与员工不匹配'),false);
  assert.deepEqual(errors,[]);
 }finally{app.unmount();host.remove();await pause()}
});

test('KIKO avatar uses distinct fixed SVGs and animates busy transitions only in chat', async () => {
 const host=document.createElement('div');
 document.body.appendChild(host);
 const busy=ref(false);
 const app=createApp({render:()=>h('div',[
  h(EmployeeAvatar,{name:'KIKO',assistant:true,assistantBusy:busy.value}),
  h(EmployeeAvatar,{name:'KIKO',assistant:true}),
  h(EmployeeAvatar,{name:'普通员工',preset:'cn-v2-01'})
 ])});
 app.mount(host);
 try{
  const [chat,nav,normal]=host.querySelectorAll('.d2-emp-avatar');
  const src=avatar=>avatar.querySelector('img').getAttribute('src');
  assert.equal(src(chat),'/brand/kiko-assistant-idle.svg');
  assert.equal(src(nav),'/brand/kiko-assistant-nav.svg');
  assert.equal(src(normal),'/employee-avatars/cn-v2-01.webp');
  assert.equal(chat.classList.contains('kiko-avatar-to-idle'),false);
  busy.value=true;await nextTick();
  assert.equal(src(chat),'/brand/kiko-assistant-work.svg');
  assert.equal(chat.classList.contains('kiko-avatar-to-work'),true);
  assert.equal(src(nav),'/brand/kiko-assistant-nav.svg');
  busy.value=false;await nextTick();
  assert.equal(src(chat),'/brand/kiko-assistant-idle.svg');
  assert.equal(chat.classList.contains('kiko-avatar-to-idle'),true);
  assert.equal(chat.classList.contains('kiko-avatar-to-work'),false);
  assert.equal(nav.classList.contains('kiko-avatar-to-idle'),false);
 }finally{app.unmount();host.remove()}
});

test('avatar menu separates workspace selection and creation from account actions',async()=>{
 const workspaces=[{id:'w',name:'Workspace',role:'owner',version:1},{id:'other',name:'Other team',role:'member',version:1}];
 const created={id:'new-workspace',name:'New workspace',role:'owner',version:1};
 const requests=[];
 globalThis.fetch=async (url,init={})=>{
  requests.push({url,init});
  if(url==='/api/v1/workspaces'&&init.method==='POST')return Response.json(created);
  if(url==='/api/v1/workspaces/'+created.id)return Response.json(created);
  if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test',auth_provider:'email'}});
  if(url.includes('/api/v1/workspaces?'))return Response.json({items:workspaces,total:2});
  const workspace=workspaces.find(w=>url==='/api/v1/workspaces/'+w.id);
  if(workspace)return Response.json(workspace);
  if(url.includes('agent-templates')||url.includes('/members?'))return Response.json({items:[],total:0,page:1,page_size:20});
  return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
 };
 window.history.replaceState(null,'','/#/?ws=w&view=market');
 const host=document.createElement('div');document.body.appendChild(host);
 const app=createApp(RootApp);app.mount(host);
 const open=async()=>{
  host.querySelector('.unified-account-card').click();await pause();
  const menu=document.querySelector('.account-popover-menu');
  assert.ok(menu);
  return menu;
 };
 try{
  await pause();await pause();
  const menu=await open();
  const work=menu.querySelector('[aria-label="切换工作区"]');
  const add=work.querySelector('.popover-workspaces-header [aria-label="创建工作区"]');
  assert.ok(add?.querySelector('svg'));
  assert.equal(work.querySelector('[aria-current="true"]').textContent.trim(),'Workspace✓');
  assert.deepEqual([...menu.querySelectorAll('.popover-nav-list button')].map(b=>b.textContent.trim()),['工作区设置','我的积分','退出登录']);
  assert.doesNotMatch(menu.textContent,/邮箱账号登录|Google OAuth|owner@example.test/);
  add.click();await pause();
  assert.ok(document.querySelector('.n-modal input[placeholder="工作区名称"]'));
  document.querySelector('.n-modal .n-base-close').click();await pause();
  const workspaceMenu=await open();
  const other=[...workspaceMenu.querySelectorAll('.workspace-list button')].find(b=>b.textContent.trim()==='Other team');
  assert.ok(other);other.click();await pause();
  assert.equal(activeWorkspaceId.value,'other');
  const settingsMenu=await open();
  settingsMenu.querySelector('.popover-nav-list button').click();await pause();
  assert.equal(window.location.hash,'#/?ws=other&view=settings');
  const creditsMenu=await open();
  creditsMenu.querySelectorAll('.popover-nav-list button')[1].click();await pause();
  assert.equal(window.location.hash,'#/?ws=other&view=credits');
  const createMenu=await open();
  createMenu.querySelector('[aria-label="创建工作区"]').click();await pause();
  const field=document.querySelector('.n-modal input[placeholder="工作区名称"]');
  field.value=created.name;
  field.dispatchEvent(new window.Event('input',{bubbles:true}));
  await pause();
  const createButton=[...document.querySelectorAll('.n-modal button')].find(b=>b.textContent.trim()==='创建');
  assert.ok(createButton&&!createButton.disabled);
  createButton.click();await pause();await pause();
  assert.equal(activeWorkspaceId.value,created.id);
  assert.equal(window.location.hash,'#/?ws=new-workspace&view=market');
  assert.equal(host.querySelector('.market-section-title')?.textContent,'AI 员工市场');
  const request=requests.find(r=>r.url==='/api/v1/workspaces'&&r.init.method==='POST');
  assert.deepEqual(JSON.parse(request.init.body),{name:created.name,description:''});
 }finally{app.unmount();host.remove();await pause()}
});

test('accepting link and email invitations lands on the invited workspace home without a success prompt',async()=>{
 const personal={id:'personal',name:'Personal workspace',role:'owner',version:1};
 const invited={id:'invited',name:'Invited workspace',role:'member',version:1};
 for(const [kind,entryURL] of [
  ['link','/invite/member-test#/?ws=personal&view=chat&emp=old'],
  ['email','/?invitation_token=member-test#/?ws=personal&view=settings&sub=members'],
 ]){
  let accepts=0, acceptedAt=0;
  const requests=[];
  globalThis.fetch=async (url,init={})=>{
   requests.push(url);
   if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Member',email:'member@example.test'}});
   if(url.includes('/api/v1/workspaces?'))return Response.json({items:accepts?[personal,invited]:[personal]});
   if(url==='/api/v1/invitations/member-test')return Response.json({kind,status:'valid',workspace_name:invited.name});
   if(url==='/api/v1/invitations/member-test/accept'&&init.method==='POST'){
    accepts++;acceptedAt=requests.length;
    return Response.json({workspace_id:invited.id});
   }
   if(url==='/api/v1/workspaces/invited')return Response.json(invited);
   if(url.includes('agent-templates'))return Response.json({items:[],total:0,page:1,page_size:20});
   return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
  };
  activeWorkspaceId.value='';
  window.history.replaceState(null,'',entryURL);
  const host=document.createElement('div');document.body.appendChild(host);
  const errors=[];
  const app=createApp(RootApp);app.config.errorHandler=e=>errors.push(String(e));app.mount(host);
  try{
   await pause();await pause();
   assert.equal(accepts,1);
   assert.equal(activeWorkspaceId.value,invited.id);
   assert.equal(window.location.pathname+window.location.search+window.location.hash,'/#/?ws=invited&view=market');
   assert.equal(host.querySelector('.market-section-title')?.textContent,'AI 员工市场');
   assert.doesNotMatch(document.body.textContent,/已加入|加入成功/);
   assert.ok(!requests.slice(acceptedAt).some(url=>url.includes('/workspaces/personal/')));
   assert.deepEqual(errors,[]);
  }finally{app.unmount();host.remove();await pause()}
 }
});

test('topbar highlight switches exclusively between referral invite and pending approvals, and chat uses full sheet', async () => {
 const ws = { id: 'w', name: 'Workspace', role: 'owner', version: 1 };
 let pending = 2;
 globalThis.fetch = async url => {
  if (url === '/api/v1/me') return Response.json({ user: { id: 'u', name: 'Owner', email: 'owner@example.test' } });
  if (url.includes('/api/v1/workspaces?')) return Response.json({ items: [ws], total: 1 });
  if (url === '/api/v1/workspaces/w') return Response.json(ws);
  if (url === '/api/v1/workspaces/w/human-requests/summary?scope=mine') return Response.json({ pending });
  if (url === '/api/v1/referrals/me') return Response.json({ enabled: true, code: 'ref123' });
  if (url.includes('agent-templates') || url.includes('/agents?') || url.includes('/conversations?')) {
   return Response.json({ items: [], total: 0, page: 1, page_size: 20, next_cursor: null });
  }
  return Response.json({ error: { code: 'not_found', message: '接口不存在' } }, { status: 404 });
 };
 window.history.replaceState(null, '', '/#/?ws=w&view=chat');
 const host = document.createElement('div');
 document.body.appendChild(host);
 const app = createApp(RootApp);
 app.mount(host);
 try {
  await pause(); await pause();
  const invite = () => host.querySelector('.referral-trigger');
  const reminder = () => host.querySelector('.reminder-pill-btn');
  assert.ok(host.querySelector('.d2-main-content.is-chat-sheet'));
  assert.ok(reminder()?.classList.contains('has-pending'));
  assert.ok(invite()?.classList.contains('is-muted'));

  pending = 0;
  host.querySelector('.brand-logo').click();
  await pause();
  assert.equal(host.querySelector('.d2-main-content.is-chat-sheet'), null);
  activeWorkspaceId.value = '';
  await nextTick();
  activeWorkspaceId.value = 'w';
  await pause(); await pause();
  assert.equal(reminder()?.classList.contains('has-pending'), false);
  assert.equal(invite()?.classList.contains('is-muted'), false);
 } finally {
  app.unmount();
  host.remove();
  await pause();
 }
});

test('Top search opens on focus, uses the real workspace endpoint, and labels partial failure',async()=>{
 const ws={id:'w',name:'Workspace',role:'owner',version:1};
 const requests=[];
 const waitSearch=async()=>{await new Promise(r=>setTimeout(r,230));await nextTick();await pause()};
 globalThis.fetch=async (url,init={})=>{
  requests.push({url,init});
  if(url==='/api/v1/me')return Response.json({user:{id:'u',name:'Owner',email:'owner@example.test'}});
  if(url.includes('/api/v1/workspaces?'))return Response.json({items:[ws],total:1});
  if(url==='/api/v1/workspaces/w')return Response.json(ws);
  if(url.includes('agent-templates'))return Response.json({items:[],total:0,page:1,page_size:20});
  if(url.startsWith('/api/v1/workspaces/w/search?')) {
   if(url.endsWith('q=unavailable')) return Response.json({error:{code:'dependency_unavailable'}},{status:503});
   return Response.json({query:'report',items:[{id:'task-1',kind:'task',title:'Report task',subtitle:'AI 员工'}],unavailable:['conversation']});
  }
  return Response.json({error:{code:'not_found',message:'接口不存在'}},{status:404});
 };
 window.history.replaceState(null,'','/#/?ws=w');
 const host=document.createElement('div');document.body.appendChild(host);
 const app=createApp(RootApp);app.mount(host);
 try {
  await pause();await pause();
  const input=host.querySelector('.global-search input');
  assert.match(input.placeholder,/员工、任务或对话/);
  assert.doesNotMatch(input.placeholder,/飞书|钉钉|群/);
  input.focus();await pause();
  assert.match(document.body.textContent,/输入员工名称、任务标题或对话名称/);
  input.value='report';input.dispatchEvent(new window.Event('input',{bubbles:true}));await waitSearch();
  assert.ok(requests.some(r=>r.url==='/api/v1/workspaces/w/search?q=report'));
  assert.match(document.body.textContent,/Report task/);
  assert.match(document.body.textContent,/对话暂时无法搜索/);
  input.value='unavailable';input.dispatchEvent(new window.Event('input',{bubbles:true}));await waitSearch();
  assert.match(document.body.textContent,/搜索失败/);
  assert.doesNotMatch(document.body.textContent,/Report task/);
 } finally {app.unmount();host.remove();await pause()}
});
