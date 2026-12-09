import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const { chromium } = await import(process.env.KIKO_PLAYWRIGHT_MODULE || 'playwright');
const [server, workspace, employee, phase, mode, task, request] = process.argv.slice(2);
assert.ok(server && workspace && employee && ['begin', 'approve', 'verify'].includes(phase));
const session = (await readFile('/dev/stdin', 'utf8')).trim();
assert.ok(session);
const browser = await chromium.launch({ channel: process.env.KIKO_PLAYWRIGHT_CHANNEL || 'chrome' });
try {
  const context = await browser.newContext({ viewport: { width: 1480, height: 980 } });
  await context.addCookies([{ name: 'kiko_session', value: session, url: server, httpOnly: true }]);
  const page = await context.newPage();
  page.setDefaultTimeout(45000);
  const open = params => page.goto(server + '/#/?' + new URLSearchParams({ ws: workspace, ...params }));
  if (phase === 'approve') {
    assert.ok(task && request);
    await open({view: 'tasks', sub: 'approvals', appr: request});
    const approval = page.locator('[id="approval-card-' + request + '"]');
    await approval.getByText('批准提交报表吗？', { exact: true }).waitFor();
    await approval.locator('small[title="' + task + '"]').waitFor();
    const answered = page.waitForResponse(response =>
      response.request().method() === 'POST' &&
      new URL(response.url()).pathname.endsWith('/human-requests/' + request + '/answer')
    );
    await approval.getByRole('button', { name: '同意', exact: true }).click();
    const reply = await answered;
    assert.ok(reply.ok(), 'Browser approval returned HTTP ' + reply.status());
    await approval.getByRole('button', { name: '同意', exact: true }).waitFor({ state: 'hidden' });
  } else {
    await open({ view: 'chat', emp: employee });
    const composer = page.locator('textarea').first();
    const send = async text => {
      await composer.fill(text);
      await composer.press('Enter');
    };
    const card = page.locator('[data-task-card]').filter({ hasText: 'E2E confirmation' });
    if (phase === 'begin') {
      await send('card-human-create');
      await page.getByText('CARD-CREATED', { exact: true }).waitFor();
      await card.waitFor();
      const id = await card.getAttribute('data-task-card');
      assert.match(id ?? '', /^[0-9a-f-]{36}$/);
      const action = mode === 'background' ? 'card-human-send:' : 'card-human-ask:';
      await send(action + id);
      const expected = mode === 'background' ? 'CARD-DELEGATED' : 'CARD-CONFIRMATION-ACK';
      await page.getByText(expected, { exact: true }).waitFor();
    } else {
      await card.waitFor();
      assert.equal(await card.getAttribute('data-task-card'), task);
      assert.equal(await card.count(), 1);
    }
  }
  console.log('browser confirmation', mode, phase, 'verified');
} finally {
  await browser.close();
}
