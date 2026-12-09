// Opt-in Chrome acceptance for the disposable Mac stack. Uses a real local
// Codex login for synthetic requests; no remote channel or business account.
const { chromium } = require(process.env.KIKO_PLAYWRIGHT || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { randomUUID } = require('node:crypto');
const { join } = require('node:path');

const dir = process.env.KIKO_LAB_DIR;
const base = process.env.KIKO_LAB_BASE;
if (!dir || !/^\/(private\/)?tmp\/kiko-engine-codex-lab\.\w+$/.test(dir) ||
    !/^http:\/\/localhost:\d+$/.test(base || '') ||
    fs.readFileSync(join(dir, 'base'), 'utf8').trim() !== base) {
  throw new Error('A disposable local CX stack is required');
}
const model = process.env.KIKO_LAB_MODEL || 'gpt-6.2-sol';
const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
async function eventual(label, fn, ms = 95000) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    const value = await fn();
    if (value) return value;
    await wait(350);
  }
  throw new Error('Timed out: ' + label);
}
async function main() {
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const ctx = await browser.newContext({ baseURL: base, viewport: { width: 1500, height: 920 } });
    const page = await ctx.newPage();
    page.setDefaultTimeout(25000);
    const q = async (method, path, data) => {
      const res = await ctx.request.fetch('/api/v1' + path, {
        method, data, timeout: 30000,
        headers: { Origin: base, 'X-CSRF-Protection': '1', 'Idempotency-Key': randomUUID() },
      });
      if (!res.ok()) throw Error(method + ' ' + path + ' ' + res.status() + ': ' + (await res.text()).slice(0, 240));
      return res.status() === 204 ? {} : res.json();
    };
    const reg = await q('POST', '/auth/registrations', {
      email: 'mac-cx-' + randomUUID().slice(0, 10) + '@example.test',
      name: 'CX 本地验收', method: 'password', password: 'synthetic-LocalTest-849562',
    });
    const w = (reg.workspaces || (await q('GET', '/workspaces')).items)[0].id;
    const path = '/workspaces/' + w;
    const modelName = 'Mac CX 验收 ' + randomUUID().slice(0, 5);
    const button = (name, scope = page) => scope.getByRole('button', { name, exact: true });
    const drawer = page.locator('.n-drawer-content:visible');
    await page.goto(base + '/#/?' + new URLSearchParams({ ws: w, view: 'resources', sub: 'models' }));
    await button('+ 添加模型配置').first().click();
    await drawer.locator('[aria-label="接入方式"]').click();
    await page.getByText('本地 Codex', { exact: true }).filter({ visible: true }).last().click();
    await drawer.locator('#workspace-model-name input, input#workspace-model-name').first().fill(modelName);
    await drawer.locator('#workspace-model-id input, input#workspace-model-id').first().fill(model);
    const post = fragment => page.waitForResponse(r => r.url().includes(fragment) && r.request().method() === 'POST', { timeout: 65000 });
    const probing = post('/model-profiles/test');
    await button('测试连接', drawer).click();
    const probe = await probing;
    assert.ok(probe.ok(), 'real Mac model probe');
    const verified = await probe.json();
    assert.ok(verified.receipt && verified.codex_reasoning.options.length, 'real model effort catalog');
    assert.equal(probe.request().postDataJSON().protocol, 'codex_local');
    assert.ok(!probe.request().postDataJSON().api_key, 'no model API key');
    await drawer.getByText(/本地 Codex 连通性测试通过/).waitFor();
    const saving = post('/model-profiles');
    await button('保存配置', drawer).click();
    const saved = await saving;
    assert.ok(saved.ok(), 'workspace-only profile save');
    const profile = await saved.json();
    if (process.env.KIKO_LAB_CASE === 'employee-engine-choice') {
      const provider = process.env.KIKO_LAB_API_PROVIDER;
      assert.match(provider, /^http:\/\/127\.0\.0\.1:\d+\/v1$/);
      async function apiModel(name, protocol) {
        const config = { name, protocol, base_url: provider, model_id: 'local-fixture' };
        const tested = await q('POST', path + '/model-profiles/test', config);
        const row = await q('POST', path + '/model-profiles', { ...config, test_receipt: tested.receipt });
        assert.equal(Object.hasOwn(row, 'harness'), false);
        return row;
      }
      const responses = await apiModel('Shared Responses', 'openai_responses');
      const chat = await apiModel('Chat Completions only', 'chat_completions');
      await page.goto(base + '/#/?' + new URLSearchParams({ ws: w, view: 'employees' }));
      const modal = page.locator('.n-modal:visible');
      const field = name => modal.locator('.n-form-item').filter({ has: page.locator('.n-form-item-label').getByText(name, {exact:true}) });
      async function choose(name, option) {
        const menu = page.locator('.n-base-select-menu:visible');
        await menu.waitFor({ state:'hidden' });
        await field(name).locator('.n-base-selection').click();
        await menu.locator('.n-base-select-option').filter({ hasText: option }).click();
        await menu.waitFor({ state:'hidden' });
      }
      async function newEmployee(name) {
        await button('+ 新建 AI 员工').click();
        await modal.locator('input[placeholder^="例如：SRE"]').fill(name);
      }
      async function createFromUI() {
        const creating = post('/agents');
        await button('创建并进入渠道配置', modal).click();
        const resp = await creating;
        assert.equal(resp.status(), 201);
        return resp.json();
      }
      await newEmployee('Local CX stays locked');
      await choose('基座模型', modelName);
      await field('执行引擎').getByText(/本地 Codex 固定/).waitFor();
      assert.equal(await field('执行引擎').locator('.n-base-selection').count(), 0);
      const local = await createFromUI();
      assert.equal(local.harness, 'codex');
      assert.equal(local.model_profile_id, profile.id);
      assert.equal(local.model_locked, true);

      await page.reload();
      await newEmployee('Responses runs on CX');
      await choose('基座模型', modelName);
      await choose('基座模型', responses.name);
      assert.match(await field('执行引擎').locator('.n-base-selection').innerText(), /Pi/);
      await choose('执行引擎', 'Codex');
      await choose('基座模型', chat.name);
      await field('执行引擎').getByText(/仅支持 Pi/).waitFor();
      await choose('基座模型', responses.name);
      assert.match(await field('执行引擎').locator('.n-base-selection').innerText(), /Pi/);
      await choose('执行引擎', 'Codex');
      const cx = await createFromUI();
      assert.equal(cx.harness, 'codex');
      assert.equal(cx.model_profile_id, responses.id);
      const pi = await q('POST', path + '/agents', { name: 'Same model runs on Pi', model_profile_id: responses.id });
      assert.equal(pi.harness, 'pi');
      assert.equal(pi.model_profile_id, cx.model_profile_id);
      const deny = await ctx.request.patch('/api/v1' + path + '/agents/' + cx.id, {
        headers: { Origin: base, 'X-CSRF-Protection': '1' }, data: { version: cx.version, harness: 'pi' },
      });
      assert.equal(deny.status(), 400);
      const beforeRestart = fs.readFileSync(join(dir, 'engine.pid'), 'utf8');
      fs.writeFileSync(join(dir, 'restart-engine'), '');
      await eventual('Engine process replaced', () => fs.readFileSync(join(dir, 'engine.pid'), 'utf8') !== beforeRestart, 60000);
      await page.reload();
      assert.equal((await q('GET', path + '/agents/' + cx.id)).harness, 'codex');
      assert.equal((await q('GET', path + '/agents/' + pi.id)).harness, 'pi');
      console.log('PASS: Chrome user can select local Codex or choose an API engine; a shared Responses model serves Pi and CX; restart preserves both employee bindings');
      return;
    }
    const agent = await q('POST', path + '/agents', {
      name: 'CX 本地执行验收', role: '合成数据测试', avatar: '',
      instruction: '这是无真实业务数据的环境。只用 KIKO 授权工具，测试要求明确时按指定工具做，不编造结果。',
      model_profile_id: profile.id,
    });
    assert.equal(agent.harness, 'codex');
    console.log('PASS: Chrome workspace local Codex probe/save and employee bound to CX');
    const events = async session => (await q('GET', path + '/sessions/' + session + '/events?limit=100&direction=backward')).items ?? [];
    const tasks = async () => (await q('GET', path + '/tasks?agent_id=' + agent.id + '&limit=50')).items;
    const detail = id => q('GET', path + '/tasks/' + id);
    const findCard = async id => (await tasks()).find(t => t.card?.title === id);
    const tool = (list, name) => list.some(e => e.type === 'agent.tool_result' && e.name === name && e.status === 'completed');
    await page.goto(base + '/#/?' + new URLSearchParams({ ws: w, view: 'chat', emp: agent.id }));
    const composer = page.locator('textarea').first();
    const send = async text => { await composer.fill(text); await composer.press('Enter'); };
    const text = value => page.getByText(value, { exact: true }).last();
    const secret = 'AQUA-LAB-' + randomUUID().slice(0, 8);
    await send('记住这个验收代号：' + secret + '。不用工具，只回复 CX_CHAT_OK。');
    await text('CX_CHAT_OK').waitFor({ timeout: 95000 });
    const sessions = (await q('GET', path + '/sessions?agent_id=' + agent.id + '&mode=chat')).items;
    assert.equal(sessions.length, 1);
    const sid = sessions[0].id;
    const caseName = ['trigger-only', 'bash-only', 'bash-steer', 'upload-only', 'connection-recovery', 'human-workflow', 'handoff-only'].includes(process.env.KIKO_LAB_CASE) ? process.env.KIKO_LAB_CASE : 'full';
    fs.writeFileSync(join(dir, 'workspace-e2e-' + caseName + '.json'), JSON.stringify({ w, agent: agent.id, sid }));
    async function stageFixture(name, contents) {
      const uploaded = page.waitForResponse(r => r.url().includes('/attachments/') && r.url().endsWith('/upload') && r.request().method() === 'POST');
      await page.locator('.chat-column input[type="file"]').first().setInputFiles({
        name, mimeType: 'text/plain', buffer: Buffer.from(contents),
      });
      await page.getByRole('button', { name: '移除 ' + name, exact: true }).waitFor();
      assert.equal((await uploaded).status(), 201);
    }
    async function uploadFixture() {
      await stageFixture('cx-upload.txt', 'CX_UPLOAD_READ_781');
      await send('这是一次单次查询。用 file_materialize 取我刚上传的 cx-upload.txt，再用 KIKO Runner read 读返回路径。只回复文件的确切内容，不另建卡。');
      await text('CX_UPLOAD_READ_781').waitFor({ timeout: 95000 });
      const received = await events(sid);
      assert.ok(tool(received, 'file_materialize') && tool(received, 'read'), 'real attachment retrieval, not model guess');
      console.log('PASS: Chrome upload → authorized file materialization → Codex reads actual contents');
    }
    if (process.env.KIKO_LAB_CASE === 'connection-recovery') {
      const config = join(dir, 'codex-connection', '.env');
      const engineBefore = fs.readFileSync(join(dir, 'engine.pid'), 'utf8');
      fs.unlinkSync(config); // Simulate accidental deletion in the disposable lab, not the repository .env.
      assert.ok((await ctx.request.get('/healthz')).ok(), 'Backend remains healthy');
      await page.goto(base + '/#/?' + new URLSearchParams({ ws: w, view: 'resources', sub: 'models' }));
      await button('编辑配置').first().click();
      const retryPending = post('/model-profiles/');
      await button('测试连接', drawer).click();
      const retry = await retryPending;
      assert.ok(retry.ok() && (await retry.json()).receipt, 'retest existing saved model');
      assert.equal(fs.statSync(config).mode & 0o777, 0o600, 'retest restores a private connection file');
      await page.goto(base + '/#/?' + new URLSearchParams({ ws: w, view: 'chat', emp: agent.id }));
      await send('不要用工具，只回复上次让你记住的验收代号。');
      await text(secret).waitFor({ timeout: 95000 });
      assert.equal((await q('GET', path + '/sessions?agent_id=' + agent.id + '&mode=chat')).items[0].id, sid);
      assert.equal(fs.readFileSync(join(dir, 'engine.pid'), 'utf8'), engineBefore, 'no Engine restart');
      console.log('PASS: deleted deployment-local .env → Chrome retest on saved profile → same CX conversation without restart');
      return;
    }
    if (['human-workflow', 'handoff-only'].includes(process.env.KIKO_LAB_CASE)) {
      const settleChat = () => eventual('latest chat turn settles before next test action', async () => {
        const turnList = (await q('GET', path + '/sessions/' + sid + '/turns')).items || [];
        return turnList.length && turnList.every(turn => !['running', 'queued'].includes(turn.status));
      });
      const makeCard = async (title, instruction) => {
        await send('这是隔离验收。先直接用 task_card_create 创建一张独立任务卡，标题严格为「' + title + '」，需求是「' + instruction + '」。这一轮只建卡，不推进，回复卡已建好。');
        const card = await eventual('create ' + title, () => findCard(title));
        await settleChat();
        return card;
      };
      const suffix = randomUUID().slice(0, 5);
      await settleChat();
      if (process.env.KIKO_LAB_CASE !== 'handoff-only') {
        const rules = path + '/agents/' + agent.id + '/human-recipients';
        const oldRules = await q('GET', rules);
        await q('PATCH', rules, { version: oldRules.version, recipients: [{
          scope: '本地 CX 验收确认', is_default: true,
          ref: { provider: 'web', kind: 'user', workspace_id: w, agent_id: agent.id, external_id: reg.user.id },
        }] });
        const inbox = () => q('GET', path + '/human-requests');
        const approval = await makeCard('CX 确认 ' + suffix, '对测试文件名进行人工审批。通过前不执行项目或业务操作。');
        const resumeTag = 'CX_APPROVED_RESUMED_' + suffix;
        await send('只在任务卡 ' + approval.task_id + ' 上发起一条 type=approval 人工确认。先用 task_card_confirmation_list_candidates 取默认确认人和规则版本，标题写「批准测试文件名吗？」。不要在同批执行其他操作。若随后收到退回修改，请按指定新文件名发起新审批，不调用任何项目工具；真正通过后仅在当前会话回复 ' + resumeTag + '。');
        const first = await eventual('first pending confirmation', async () => (await inbox()).items.find(item => item.state === 'pending'));
        assert.equal(first.question.task_id, approval.task_id);
        const revisionText = '请把拟用文件名改成 NEW-FILENAME-' + suffix + '，然后发起新的明确审批，别执行任何命令。收到通过后请只回复 ' + resumeTag + '。';
        const revised = await q('POST', path + '/human-requests/' + first.id + '/answer', {
          version: first.version, decision: 'revise', text: revisionText,
        });
        assert.equal(revised.state, 'revised');
        const second = await eventual('pending reapproval', async () => (await inbox()).items.find(item => item.id !== first.id && item.state === 'pending'));
        assert.equal(second.question.task_id, approval.task_id);
        assert.match(JSON.stringify(second.question), new RegExp('NEW-FILENAME-' + suffix));
        const approved = await q('POST', path + '/human-requests/' + second.id + '/answer', { version: second.version, decision: 'approve' });
        assert.equal(approved.state, 'approved');
        await text(resumeTag).waitFor({ timeout: 95000 });
        await settleChat();
        assert.equal((await q('GET', path + '/sessions?agent_id=' + agent.id + '&mode=chat')).items[0].id, sid);
        console.log('PASS: real local CX confirmation → revise → same-card reapproval → same conversation resumes');
      }

      const marker = 'CX_HANDOFF_DONE_' + suffix;
      const receiver = await q('POST', path + '/agents', {
        name: 'CX 接手验收' + suffix, role: '本地合成交接验收', avatar: '',
        instruction: '收到任务卡交接后，直接在当前卡调用 task_card_submit_result，结果摘要必须严格是 ' + marker + '。不另建卡，不需要外部工具。',
        model_profile_id: profile.id,
      });
      const policyURL = path + '/agents/' + receiver.id + '/handoff-scope';
      const policy = await q('GET', policyURL);
      await q('PUT', policyURL, { version: policy.version, scope: { mode: 'all', employee_ids: [] } });
      const transfer = await makeCard('CX 交接 ' + suffix, '由 CX 接手验收员工完成，结果记到原卡。');
      await send('把任务卡 ' + transfer.task_id + ' 交接给「' + receiver.name + '」。使用 task_card_list_eligible_employees 查询，再单独用 task_card_handoff，不要创建后台子任务，不传附件。交接说明只写本地验收目标，明确接手人把结果 ' + marker + ' 提交到原卡。');
      await eventual('same card committed to receiver', async () => {
        const card = await detail(transfer.task_id);
        return card.card?.state === 'delivered' && card.card.result?.includes(marker) &&
          card.card.handoffs?.some(h => h.to === receiver.name && h.state === 'committed');
      });
      console.log('PASS: real local CX → CX handoff, result and assignment on the original card');
      return;
    }
    if (process.env.KIKO_LAB_CASE === 'upload-only') {
      await uploadFixture();
      return;
    }
    if (caseName === 'bash-steer') {
      const marker = 'CX_STEER_ATTACHMENT_' + randomUUID().slice(0, 8);
      await send('这是本地回归。新建任务卡「CX 回告插话验收」，然后用 bash_start 执行 `sleep 12; printf CX_RECEIPT_ORIGIN`，yield_time_ms=1000。返回 running 后不用轮询。收到成功系统回告时，先立即用 bash_start 执行 `sleep 4; printf CX_RECEIPT_ACTIVE`，yield_time_ms=5000。若此时收到新用户消息，按最新消息操作。');
      const start = await eventual('first Bash call actually returned running', async () => (await events(sid)).find(e =>
        e.type === 'agent.tool_result' && e.name === 'bash_start' && e.output?.content?.structuredContent?.state === 'running'));
      await stageFixture('cx-steered-upload.txt', marker);
      const receipt = await eventual('the Bash callback takes a tool action', async () => (await events(sid)).find(e =>
        e.type === 'agent.tool_use' && e.name === 'bash_start' && e.turn_id && e.turn_id !== start.turn_id &&
        JSON.stringify(e.input).includes('CX_RECEIPT_ACTIVE')));
      const sending = page.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/sessions/' + sid + '/inputs'));
      await send('这是一次单次查询：用 file_materialize 获取我刚上传的 cx-steered-upload.txt，再用 Runner read 读取并原样回复实际内容。不另建卡。');
      assert.equal((await sending).postDataJSON().attachment_ids?.length, 1, 'the browser sent the staged attachment');
      await text(marker).waitFor({ timeout: 95000 });
      const batch = (await events(sid)).filter(e => e.turn_id === receipt.turn_id);
      assert.ok(tool(batch, 'file_materialize') && tool(batch, 'read'), 'file read must succeed inside the Bash callback turn, not a later turn');
      console.log('PASS: Chrome upload steers into the active Bash callback and real local CX reads the authorized file');
      return;
    }
    async function scheduledTrigger() {
      const triggerPath = path + '/agents/' + agent.id + '/triggers';
      const schedule = { name: 'CX local trigger fixture', kind: 'schedule', enabled: true,
        config: { action: 'create_task', cron: '* * * * *',
          description: '本地隔离测试。提交当前任务卡结果，结果包含 CX_TRIGGER_DONE_684，不使用外部系统。',
          businessKey: { mode: 'fixed', value: 'cx-trigger-' + randomUUID() } },
        allowed_actions: ['create_task'] };
      const created = await q('POST', triggerPath, schedule);
      const trigger = created.trigger ?? created;
      try {
        const triggered = await eventual('Event Hub creates and CX executes scheduled task', async () =>
          (await tasks()).find(t => t.card?.state === 'delivered' && t.card.result?.includes('CX_TRIGGER_DONE_684')), 145000);
        assert.ok(tool(await events(triggered.session_id), 'task_card_submit_result'));
        console.log('PASS: Event Hub scheduled trigger → Codex task → task card result');
      } finally {
        await q('PUT', triggerPath + '/' + trigger.id, { ...schedule, enabled: false, version: trigger.version });
      }
    }
    if (process.env.KIKO_LAB_CASE === 'trigger-only') {
      await scheduledTrigger();
      return;
    }
    if (process.env.KIKO_LAB_SKIP_RESTART !== '1') {
      const restart = fs.readFileSync(join(dir, 'engine.pid'), 'utf8');
      fs.writeFileSync(join(dir, 'restart-engine'), '');
      await eventual('Engine process replaced', () => fs.readFileSync(join(dir, 'engine.pid'), 'utf8') !== restart, 60000);
      await page.reload();
      await send('刚才让你记住的代号是什么？不要用工具，只回复代号。');
      await text(secret).waitFor({ timeout: 95000 });
      console.log('PASS: Chrome private chat and previous Codex thread resumed after local Engine restart');
    }

    const background = 'CX 后台回告验收';
    let bgCard;
    if (process.env.KIKO_LAB_CASE !== 'bash-only') {
      const inline = 'CX 内联产物验收';
      await send('请在当前主对话自己做，不转后台。先用 task_card_create 建一张标题为「' + inline + '」的任务卡。然后用 KIKO Runner 的 write 在项目根目录写 cx-inline.txt，内容恰好是 CX_INLINE_FILE_814。用 save_artifact_to_task_card 保存到刚建的卡，再提交任务卡结果。最后用 reply_with_files 把同一个项目文件作为附件发回当前聊天。不要只回复路径，也不需要我验收。');
      const inCard = await eventual('inline card and artifact', async () => {
        const row = await findCard(inline);
        if (row?.card?.state === 'delivered' && row.card.files?.some(f => f.name === 'cx-inline.txt')) return row;
      });
      const inEvents = await eventual('inline tool receipts', async () => {
        const all = await events(sid);
        return ['task_card_create','write','save_artifact_to_task_card','task_card_submit_result','reply_with_files'].every(name => tool(all,name)) ? all : null;
      });
      assert.ok(inEvents.some(e => e.type === 'agent.message' && e.source_kind === 'chat_intermediate'), 'real Codex commentary should be shown during ordinary chat');
      await page.locator('[data-task-card="' + inCard.task_id + '"]').waitFor();
      await page.locator('.chat-column').getByText('cx-inline.txt', { exact: true }).last().waitFor();
      const inFile = inCard.card.files.find(f => f.name === 'cx-inline.txt');
      const bytes = await ctx.request.get('/api/v1' + path + '/tasks/' + inCard.task_id + '/artifacts/' + inFile.artifact_id);
      assert.ok(bytes.ok());
      assert.equal((await bytes.text()).trim(), 'CX_INLINE_FILE_814');
      console.log('PASS: inline card → Runner write → artifact publish/submit → preferred chat file delivery');

      await send('开一个独立的新任务，任务卡标题必须是「' + background + '」，建卡以后调用 task_card_start_sub_session 交给后台，你不要自己执行。后台创建 cx-background.txt，写入 CX_BACKGROUND_FILE_849，把文件保存到原任务卡，然后提交结果，结果文字带 CX_BACKGROUND_DONE_849。无需人工验收，别轮询等待，后台做完等系统回告。');
      bgCard = await eventual('background task delivered its artifact', async () => {
        const row = await findCard(background);
        if (row && !row.inline && row.session_id !== sid && row.card?.state === 'delivered' &&
            row.card.files?.some(f => f.name === 'cx-background.txt')) return row;
      }, 165000);
      assert.ok(tool(await events(sid), 'task_card_start_sub_session'), 'background started by real Codex MCP');
      const bgEvents = await events(bgCard.session_id);
      for (const name of ['write', 'save_artifact_to_task_card', 'task_card_submit_result']) assert.ok(tool(bgEvents, name), name);
      const reports = await eventual('system report consumed by original chat', async () => {
        const rows = (await q('GET', path + '/tasks/' + bgCard.task_id + '/reports')).items;
        return rows.find(r => r.target?.session_id === sid && r.target?.turn_status === 'completed');
      });
      assert.ok(reports.target.input_id);
      await page.locator('[data-task-card="' + bgCard.task_id + '"]').waitFor();
      console.log('PASS: Chrome → real Codex creates sub-session → Runner artifact → same task card → source chat report');
    }

    const bash = 'CX Bash 自动回执';
    await send('新任务「' + bash + '」，主对话自己执行。先建任务卡（暂不结案），然后用 KIKO 的 bash_start 运行以下无害命令：sleep 12; printf CX_BASH_EXIT_904。yield_time_ms 设 1000，拿到 running 后不要轮询或重试，等系统回告。收到成功回告后在同一任务卡提交结果，结果包含 CX_BASH_RESUMED_904。');
    const done = await eventual('Bash completion resumes the original task card', async () => {
      const row = await findCard(bash);
      if (row?.card?.state === 'delivered' && row.card.result?.includes('CX_BASH_RESUMED_904')) return row;
    }, 130000);
    if (bgCard) assert.notEqual(done.task_id, bgCard.task_id);
    const asyncEvents = await events(sid);
    const running = asyncEvents.find(e => e.type === 'agent.tool_result' && e.name === 'bash_start' &&
      e.output?.content?.structuredContent?.state === 'running');
    assert.ok(running, 'start must actually return running, not a synchronous result');
    // The public event stream can omit the internal system Input. A
    // result in a different turn of this same Session, with no follow-up
    // from the browser, proves the resume from the product's surface.
    const resumed = asyncEvents.find(e => e.type === 'agent.tool_result' && e.name === 'task_card_submit_result' &&
      e.status === 'completed' && e.turn_id && e.turn_id !== running.turn_id &&
      JSON.stringify(e.output).includes('CX_BASH_RESUMED_904'));
    assert.ok(resumed, 'the automatic continuation must commit the original card from a new turn');
    assert.ok(!tool(asyncEvents, 'bash_poll'));
    console.log('PASS: authorized KIKO Runner Bash completion wakes original CX chat/card without polling');
    if (bgCard) assert.equal((await detail(bgCard.task_id)).task_id, bgCard.task_id);
    if (bgCard && process.env.KIKO_LAB_EXTENDED === '1') {
      await uploadFixture();

      await send('请在原任务「' + background + '」补充要求，不新建卡。使用 task_card_supplement 继续原卡，让原后台在原目录读取首版文件 cx-background.txt，另外创建 cx-background-v2.txt，文件内容为首版内容加后缀 -V2。只提交新版产物和任务结果，不需人工验收。');
      const revised = await eventual('same card and session used for a new edition', async () => {
        const row = await detail(bgCard.task_id);
        if (row.card?.edition > bgCard.card.edition && row.card?.state === 'delivered' &&
          row.card.files?.some(f => f.name === 'cx-background-v2.txt')) return row;
      }, 165000);
      assert.equal(revised.session_id, bgCard.session_id);
      const v2File = revised.card.files.find(f => f.name === 'cx-background-v2.txt');
      const v2 = await ctx.request.get('/api/v1' + path + '/tasks/' + revised.task_id + '/artifacts/' + v2File.artifact_id);
      assert.ok(v2.ok());
      assert.equal((await v2.text()).trim(), 'CX_BACKGROUND_FILE_849-V2');
      console.log('PASS: completed background card opens a new edition on the same native session');

      await scheduledTrigger();
    }
  } finally {
    await browser.close();
  }
}
main().catch(error => { console.error(error.message); process.exitCode = 1; });
