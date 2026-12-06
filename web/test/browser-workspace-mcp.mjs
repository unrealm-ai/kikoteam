import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const { chromium } = await import(process.env.KIKO_PLAYWRIGHT_MODULE || 'playwright');
const [origin, workspace, conversation, task] = process.argv.slice(2);
const token = (await readFile('/dev/stdin', 'utf8')).trim();
const browser = await chromium.launch({ channel: process.env.KIKO_PLAYWRIGHT_CHANNEL || 'chrome' });
try {
  const ctx = await browser.newContext({ viewport: { width: 1450, height: 940 }, permissions: ['clipboard-read', 'clipboard-write'] });
  await ctx.addCookies([{ name: 'kiko_session', value: token, url: origin, httpOnly: true }]);
  const page = await ctx.newPage();
  page.setDefaultTimeout(15000);
  await page.goto(conversation);
  const card = page.locator('[data-task-card="' + task + '"]').first();
  await card.getByText('工作区接入验收', {exact: true}).first().waitFor();
  await card.getByText('mcp-report.txt', {exact: true}).first().waitFor();
  const detail = await (await ctx.request.get(origin + '/api/v1/workspaces/' + workspace + '/tasks/' + task)).json();
  const file = detail.card.files[0];
  const artifact = await ctx.request.get(origin + '/api/v1/workspaces/' + workspace + '/sessions/' + file.session_id + '/artifacts/' + file.artifact_id + '/content');
  assert.equal(artifact.status(), 200);
  assert.equal(await artifact.text(), 'workspace MCP verified');
  await page.getByRole('button', {name: /接入 MCP/}).first().click();
  await page.getByText('此链接拥有工作区全部权限', {exact:true}).waitFor();
  await page.getByText('永久有效', {exact:true}).waitFor();
  const copy = async () => {
    await page.getByRole('button', {name: '复制链接', exact: true}).click();
    await page.getByText('链接已复制', {exact:true}).waitFor();
    return page.evaluate(() => navigator.clipboard.readText());
  };
  const old = await copy();
  assert.ok(old.startsWith(origin + '/mcp/workspace/'));
  assert.equal(await page.locator('body').innerText().then(text => text.includes(old)), false);
  await page.getByRole('button', {name:'重建链接',exact:true}).click();
  await page.getByRole('button', {name:'确认重建',exact:true}).click();
  await page.getByText('新链接已生成，旧链接已失效').waitFor();
  const fresh = await copy();
  assert.ok(fresh !== old);
  assert.equal((await ctx.request.post(old)).status(),401);
  await page.getByRole('button', {name:'删除链接',exact:true}).click();
  await page.getByRole('button', {name:'确认删除',exact:true}).click();
  await page.getByText('链接已删除', {exact:true}).waitFor();
  assert.equal((await ctx.request.post(fresh)).status(),401);
  await page.getByRole('button', {name:'生成 MCP 链接'}).click();
  await page.getByText('链接已生成', {exact:true}).waitFor();
  await page.keyboard.press('Escape');
  await page.goto(origin + '/#/?' + new URLSearchParams({view:'settings', ws:workspace}));
  await page.locator('.settings-card').filter({hasText:'工作区 MCP 接入'}).getByRole('button', {name:'接入 MCP'}).click();
  await page.getByRole('button', {name:'复制链接',exact:true}).waitFor();
  await ctx.close();
} finally {
  await browser.close();
}
