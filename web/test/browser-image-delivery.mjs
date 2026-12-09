import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';

const { chromium } = await import(process.env.KIKO_PLAYWRIGHT_MODULE || 'playwright');
const [server, session, workspace, task, digest] = process.argv.slice(2);
const browser = await chromium.launch({ channel: process.env.KIKO_PLAYWRIGHT_CHANNEL || 'chrome' });
let page;
try {
  const context = await browser.newContext();
  await context.addCookies([{ name: 'kiko_session', value: session, url: server, httpOnly: true }]);
  page = await context.newPage();
  page.on("response", response => {
    if (response.url().includes("/tasks") && !response.ok())
      console.error("Task API response", response.status(), response.url());
  });
  await page.goto(server + '/#/?' + new URLSearchParams({ view: 'tasks', ws: workspace, task }));
  const detail = page.locator('[aria-label="任务详情"]');
  const preview = detail.locator('[data-task-card] [aria-label="已发布文件"]');
  const image = preview.getByRole('img');
  await image.waitFor({timeout:15000});
  const dimensions = await image.evaluate(async (img) => {
    await img.decode();
    return [img.naturalWidth, img.naturalHeight];
  });
  assert.deepEqual(dimensions, [1024, 1024]);
  const event = page.waitForEvent('download');
  await preview.getByRole('link', { name: '下载' }).click();
  const download = await event;
  const bytes = await readFile(await download.path());
  assert.equal(createHash('sha256').update(bytes).digest('hex'), digest);
  console.log('Chrome task detail rendered 1024×1024. Download matched the archived SHA-256.');
} catch (error) {
  console.error("Chrome visible view:", (await page?.locator("body").innerText()).slice(0,1000));
  throw error;
} finally {
  await browser.close();
}
