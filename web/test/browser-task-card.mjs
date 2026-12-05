import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const {chromium}=await import(process.env.KIKO_PLAYWRIGHT_MODULE || 'playwright');
const [server,workspace,agent,original]=process.argv.slice(2);
const token=(await readFile('/dev/stdin','utf8')).trim();
const browser=await chromium.launch({channel:process.env.KIKO_PLAYWRIGHT_CHANNEL||'chrome'});
try {
  const ctx=await browser.newContext();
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
  await card.getByText('核对原图',{exact:true}).waitFor();
  await card.locator('img').waitFor();
  const id=await card.getAttribute('data-task-card');
  assert.ok(id);
  async function supplement(text){await card.getByRole('button',{name:'继续修改'}).click();await send(text)}
  await supplement('CARD-HANDOFF 转到后台接着做。');
  await card.getByText('后台已接手，等待补充导出要求',{exact:true}).waitFor();
  await supplement('CARD-AMEND 请按原图交付。');
  await card.getByRole('button',{name:'确认验收'}).click();
  await card.getByText('已交付',{exact:true}).waitFor();
  const first=await card.locator('img').first().getAttribute('src');
  await card.getByRole('button',{name:'基于此版修改'}).first().click();
  await send('CARD-REVISE 用选中的版本导出 JPEG，保留 PNG。');
  await card.getByText('第二版 PNG 和 JPEG 已发布。',{exact:true}).waitFor();
  await card.getByRole('button',{name:'确认验收'}).click();
  await card.getByText('已交付',{exact:true}).waitFor();
  await page.reload();
  // A long task can push its origin outside the most recent history page.
  await page.getByText('加载更早历史消息').or(card).first().waitFor();
  if (await card.count()===0) await page.getByRole('button',{name:'收到后台回报 · 查看任务'}).last().click();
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
} finally {await browser.close()}
