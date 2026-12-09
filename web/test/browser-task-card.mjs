import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const {chromium}=await import(process.env.KIKO_PLAYWRIGHT_MODULE || 'playwright');
const [server,workspace,agent,original]=process.argv.slice(2);
const token=(await readFile('/dev/stdin','utf8')).trim();
const browser=await chromium.launch({channel:process.env.KIKO_PLAYWRIGHT_CHANNEL||'chrome'});
try {
  const ctx=await browser.newContext({viewport:{width:1480,height:980}});
  await ctx.addCookies([{name:'kiko_session',value:token,url:server,httpOnly:true}]);
  const page=await ctx.newPage();
  page.setDefaultTimeout(60000);
  await page.goto(server+'/#/?'+new URLSearchParams({view:'chat',ws:workspace,emp:agent}));
  const composer=page.locator('textarea').first();
  async function send(text){await composer.fill(text);await composer.press('Enter')}
  await page.getByRole('button',{name:'基于此版修改'}).first().click();
  await send('CARD-FILE 取回我选中的原图。');
  await page.getByText('已取回选定版本。',{exact:true}).waitFor();
  assert.equal(await page.locator('[data-task-card]').count(),0);
  await send('CARD-BEGIN 用这份原图分步做好海报，我来验收。原图 '+original);
  const card=page.locator('[data-task-card]');
  await card.getByText('执行计划',{exact:true}).click();
  await card.getByRole('region',{name:'当前进展'}).getByText('核对原图',{exact:true}).waitFor();
  await card.locator('img').waitFor();
  const id=await card.getAttribute('data-task-card');
  assert.ok(id);
  async function supplement(text){await card.getByRole('button',{name:'继续修改'}).click();await send(text)}
  await supplement('CARD-HANDOFF 转到后台接着做。');
  await page.getByRole('button',{name:'执行实况',exact:true}).click();
  const live=page.locator('[aria-label="子会话执行实况"]');
  try {
    await live.getByText('执行命令',{exact:true}).first().waitFor({timeout:25000});
  } catch (err) {
    console.error('子会话实况:', await live.textContent({timeout:2000}).catch(()=>'未显示'), (await page.locator('body').innerText()).slice(-1900));
    throw err;
  }
  await page.getByRole('button',{name:'任务概览',exact:true}).click();
  assert.equal(await card.getAttribute('data-task-card'),id);
  assert.equal(await page.locator('.chat-column [data-task-card]').count(),0);
  await supplement('CARD-INSPECT 查子会话现在做到了哪里。');
  await page.getByText('已核对后台工具活动。',{exact:true}).waitFor();
  await page.setViewportSize({width:1480,height:560});
  const history=page.locator('.chat-column .messages');
  // Hold the actual task snapshot so we measure across a known step update.
  const received=Promise.withResolvers(), release=Promise.withResolvers();
  const tasksURL='**/tasks?**';
  await page.route(tasksURL,async route=>{
    const reply=await route.fetch();
    if ((await reply.json()).items?.some(task=>task.reported_progress?.summary==='已核对本版交付')) {
      received.resolve();
      await release.promise;
    }
    await route.fulfill({response:reply});
  });
  await supplement('CARD-AMEND 请按原图交付。');
  const deadline=setTimeout(()=>received.reject(new Error('step update was not observed')),60000);
  try { await received.promise; } finally { clearTimeout(deadline); }
  await history.evaluate(el=>{el.scrollTop=40});
  const before=await history.evaluate(el=>({top:el.scrollTop,overflow:el.scrollHeight-el.clientHeight}));
  assert.ok(before.overflow>80,'chat overflows and can be read away from the bottom');
  release.resolve();
  const stepUpdate=card.getByText('已核对本版交付',{exact:true});
  await stepUpdate.waitFor({state:'attached'});
  assert.equal(await history.evaluate(el=>el.scrollTop),before.top,'live step update moved the chat');
  await page.unroute(tasksURL);
  await card.getByRole('button',{name:'确认验收'}).click();
  await card.getByText('已交付',{exact:true}).waitFor();
  assert.equal(await history.evaluate(el=>el.scrollTop),before.top,'task update moved the chat');
  await page.setViewportSize({width:1480,height:980});
  const first=await card.locator('img').first().getAttribute('src');
  await card.getByRole('button',{name:'基于此版修改'}).first().click();
  await send('CARD-REVISE 用选中的版本导出 JPEG，保留 PNG。');
  await card.getByText('第二版 PNG 和 JPEG 已发布。',{exact:true}).waitFor();
  await card.getByRole('button',{name:'确认验收'}).click();
  await card.getByText('已交付',{exact:true}).waitFor();
  await page.reload();
  await card.getByText('第二版 PNG 和 JPEG 已发布。',{exact:true}).waitFor();
  assert.equal(await card.count(),1);
  assert.equal(await card.getAttribute('data-task-card'),id);
  await card.getByText('历史交付',{exact:true}).click();
  const old=await ctx.request.get(new URL(first,server).href);
  assert.equal(old.status(),200);
  assert.equal(old.headers()['content-type'],'image/png');
  const second=card.getByText('poster-revised.jpg',{exact:true}).locator('..').locator('..').getByRole('link',{name:'下载'});
  const jpg=await ctx.request.get(new URL(await second.getAttribute('href'),server).href);
  assert.equal(jpg.headers()['content-type'],'image/jpeg');
  assert.equal((await jpg.body()).readUInt16BE(0),0xffd8);
  await page.setViewportSize({width:390,height:844});
  await page.reload();
  const toggle=page.getByRole('button',{name:'任务与文件'});
  await toggle.click();
  await card.getByText('已交付',{exact:true}).waitFor();
  assert.equal(await card.getAttribute('data-task-card'),id);
  const rect=await card.boundingBox();
  assert.ok(rect.x>=0 && rect.x+rect.width<=391,'mobile task drawer fits the viewport');
  await page.getByRole('button',{name:'收起任务栏'}).click();
  await toggle.click();
  await card.waitFor();
} finally {await browser.close()}
