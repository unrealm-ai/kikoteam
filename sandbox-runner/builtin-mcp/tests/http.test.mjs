import assert from 'node:assert/strict';
import { test } from 'node:test';
import { randomUUID, randomBytes } from 'node:crypto';
import { mkdtemp, mkdir, writeFile, readFile, rm, stat } from 'node:fs/promises';
import { join } from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { request } from 'node:http';
import { once } from 'node:events';
import { setTimeout as delay } from 'node:timers/promises';
import {
  Client,
  StreamableHTTPClientTransport,
  fromJsonSchema,
} from '@modelcontextprotocol/client';

function manage(socketPath, method, path, value) {
  return new Promise((resolve, reject) => {
    const req = request(
      { socketPath, method, path, headers: { 'content-type': 'application/json' } },
      (res) => {
        let text = '';
        res.on('data', (data) => {
          text += data;
        });
        res.on('end', () => resolve({ status: res.statusCode, body: JSON.parse(text) }));
      },
    );
    req.on('error', reject);
    req.end(value ? JSON.stringify(value) : undefined);
  });
}

async function fixture(t, { recoveryOnly = false } = {}) {
  const root = await mkdtemp('/tmp/builtin-http-');
  const cwd = join(root, 'work');
  await mkdir(cwd);
  const state = join(root, 'state-'.repeat(20));
  const args = [
    '--cwd',
    cwd,
    '--workspace-id',
    randomUUID(),
    '--session-id',
    randomUUID(),
    '--sandbox-instance-id',
    randomUUID(),
    '--runner-boot-id',
    randomUUID(),
    '--state-dir',
    state,
    '--runtime-dir',
    root,
    '--connection-id',
    randomUUID(),
    '--binding-id',
    'builtin',
    '--config-revision',
    '1',
  ];
  const discovery = randomBytes(32).toString('hex');
  const config = join(root, 'launch.json');
  const clients = [];
  const socket = join(root, 'm.sock');
  let child, url, logs;
  async function launch() {
    await writeFile(
      config,
      JSON.stringify({
        launch_args: args,
        host: '127.0.0.1',
        port: 0,
        allowed_hosts: ['127.0.0.1'],
        discovery_token: discovery,
      }),
      { mode: 0o600 },
    );
    child = spawn(
      process.execPath,
      [
        '--disable-warning=ExperimentalWarning',
        recoveryOnly ? 'tests/recovery-http-server.mjs' : 'dist/http-main.js',
        '--config',
        config,
      ],
      { cwd: new URL('..', import.meta.url), stdio: ['ignore', 'ignore', 'pipe'] },
    );
    logs = '';
    child.stderr.on('data', (data) => {
      logs += data;
    });
    let port;
    for (let n = 0; n < (recoveryOnly ? 600 : 200); n++) {
      const line = logs.split('\n').find((line) => line.includes('Builtin HTTP MCP ready'));
      if (line) {
        port = JSON.parse(line).port;
        break;
      }
      if (child.exitCode !== null) throw new Error('HTTP startup failed: ' + logs);
      await delay(50);
    }
    assert.ok(port, 'HTTP did not become ready: ' + logs);
    url = new URL(`http://127.0.0.1:${port}/mcp`);
  }
  t.after(async () => {
    await Promise.allSettled(clients.map((client) => client.close()));
    if (child && child.exitCode === null && child.signalCode === null) {
      const exited = once(child, 'exit');
      child.kill('SIGTERM');
      const killed = setTimeout(() => child.kill('SIGKILL'), 14000);
      await exited;
      clearTimeout(killed);
    }
    await rm(root, { recursive: true, force: true });
  });
  await launch();
  async function client(token, headers = {}) {
    const result = new Client(
      { name: 'builtin-http-test', version: '1' },
      { capabilities: {}, versionNegotiation: { mode: { pin: '2026-07-28' } } },
    );
    clients.push(result);
    await result.connect(
      new StreamableHTTPClientTransport(url, {
        requestInit: { headers: { Authorization: 'Bearer ' + token, ...headers } },
      }),
      { timeout: 10000 },
    );
    return result;
  }
  const window = {
    control_revision: 2,
    assignment_id: randomUUID(),
    generation: 1,
    harness_instance_id: randomUUID(),
    turn_id: randomUUID(),
    open: true,
    access_token: randomBytes(32).toString('hex'),
  };
  return {
    get child() {
      return child;
    },
    root,
    cwd,
    logs: () => logs,
    get url() {
      return url;
    },
    client,
    discovery,
    window,
    manage: (method, path, value) => manage(socket, method, path, value),
    async restart() {
      const exited = once(child, 'exit');
      child.kill('SIGKILL');
      await exited;
      await rm(socket);
      args[args.indexOf('--runner-boot-id') + 1] = randomUUID();
      args[args.indexOf('--connection-id') + 1] = randomUUID();
      await launch();
    },
  };
}

const supported = { skip: !['linux', 'darwin'].includes(process.platform) };
test(
  'launch rejects a missing, overlong or occupied runtime directory and preserves the live socket',
  supported,
  async (t) => {
    const f = await fixture(t);
    const config = JSON.parse(await readFile(join(f.root, 'launch.json'), 'utf8'));
    const args = config.launch_args;
    args[args.indexOf('--state-dir') + 1] = join(f.root, 'other-state');
    args.splice(args.indexOf('--runtime-dir'), 2);
    const second = join(f.root, 'second.json');
    for (const [flags, reason] of [
      [[], /--runtime-dir requires an absolute path/],
      [['--runtime-dir', join(f.root, '路'.repeat(32))], /too long for Unix sockets/],
      [['--runtime-dir', f.root], /initialization/],
    ]) {
      await writeFile(second, JSON.stringify({ ...config, launch_args: [...args, ...flags] }), {
        mode: 0o600,
      });
      const child = spawnSync(process.execPath, ['dist/http-main.js', '--config', second], {
        cwd: new URL('..', import.meta.url),
        encoding: 'utf8',
        timeout: 10000,
      });
      assert.equal(child.status, 1);
      assert.match(child.stderr, reason);
      assert.equal((await f.manage('GET', '/state')).status, 200);
    }
  },
);

test(
  'a later Turn of the same runtime can manage background work after HTTP disconnect',
  supported,
  async (t) => {
    const f = await fixture(t);
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    const first = await f.client(f.window.access_token);
    const started = await first.callTool({
      name: 'bash_start',
      arguments: { command: 'sleep 60', yield_time_ms: 0 },
    });
    assert.ok(!started.isError);
    await first.close();
    const closed = await f.manage('POST', '/execution-window', {
      ...f.window,
      open: false,
      control_revision: 3,
    });
    assert.equal(closed.status, 202);
    const next = {
      ...f.window,
      control_revision: 4,
      turn_id: randomUUID(),
      access_token: f.window.access_token,
    };
    const switched = await f.manage('POST', '/execution-window', next);
    assert.ok(
      [200, 202].includes(switched.status),
      JSON.stringify({ switched, state: await f.manage('GET', '/state') }),
    );
    const second = await f.client(next.access_token);
    const listed = await second.callTool({ name: 'bash_list', arguments: {} });
    const process = listed.structuredContent.items.find(
      (item) => item.process_id === started.structuredContent.process_id,
    );
    assert.equal(process.origin_turn_id, f.window.turn_id);
    assert.equal(process.state, 'running');
    const stopped = await second.callTool({
      name: 'bash_terminate',
      arguments: { process_id: process.process_id },
    });
    assert.ok(!stopped.isError);
    await second.callTool({
      name: 'bash_poll',
      arguments: { process_id: process.process_id, yield_time_ms: 1000 },
    });
  },
);

test(
  'crashed HTTP builtin keeps the gate until the original group exits; never replays',
  { ...supported, timeout: 90_000 },
  async (t) => {
    const f = await fixture(t, { recoveryOnly: true });
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    const first = await f.client(f.window.access_token);
    const started = await first.callTool({
      name: 'bash_start',
      arguments: {
        command:
          'trap "" TERM; printf once >> count; printf "%s" "$PPID" > supervisor; while test ! -e finish; do sleep .05; done',
        yield_time_ms: 50,
      },
    });
    assert.equal(started.structuredContent.state, 'running');
    for (let n = 0; n < 100; n++) {
      if (await stat(join(f.cwd, 'supervisor')).catch(() => undefined)) break;
      await delay(20);
    }
    assert.equal(await readFile(join(f.cwd, 'count'), 'utf8'), 'once');
    await first.close();
    const supervisor = Number(await readFile(join(f.cwd, 'supervisor'), 'utf8'));
    assert.ok(Number.isSafeInteger(supervisor) && supervisor > 1);
    const owned = spawnSync('/bin/ps', ['-p', String(supervisor), '-o', 'command='], {
      encoding: 'utf8',
    }).stdout;
    assert.match(owned, /supervisor-entry\.js/);
    assert.ok(owned.includes(f.root));

    // Hold this test's actual supervisor until the new HTTP process opens.
    // Its real five-second cleanup deadline is unrelated to fixture startup time.
    process.kill(supervisor, 'SIGSTOP');
    try {
      await f.restart();
      const live = (await f.manage('GET', '/state')).body;
      assert.equal(live.verified, true);
      assert.equal(live.unknown, 1, 'old group still exists');
      assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 409);
    } finally {
      try {
        await writeFile(join(f.cwd, 'finish'), '');
      } finally {
        process.kill(supervisor, 'SIGCONT');
      }
    }
    let settled;
    for (let n = 0; n < 130; n++) {
      settled = (await f.manage('GET', '/state')).body;
      if (settled.verified && settled.unknown === 0 && settled.pending_writes === 0) break;
      await delay(50);
    }
    assert.equal(
      settled.active + settled.unknown + settled.pending_writes,
      0,
      JSON.stringify(settled),
    );
    assert.equal(settled.completions[0].outcome, 'unknown');
    assert.equal(settled.completions[0].exit_code, null);
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    const resumed = await f.client(f.window.access_token);
    const result = await resumed.callTool({
      name: 'bash_poll',
      arguments: { process_id: started.structuredContent.process_id },
    });
    assert.equal(result.structuredContent.state, 'lost');
    assert.equal(result.structuredContent.group_quiescent, true);
    assert.equal(result.structuredContent.output_complete, false);
    assert.equal(await readFile(join(f.cwd, 'count'), 'utf8'), 'once');
  },
);

test(
  'production HTTP exposes all eleven tools, binds identity, and stops managed commands',
  supported,
  async (t) => {
    const f = await fixture(t);
    assert.equal((await fetch(f.url, { method: 'POST' })).status, 401);
    const discovery = await f.client(f.discovery);
    assert.equal((await discovery.listTools()).tools.length, 11);
    await assert.rejects(
      discovery.callTool({
        name: 'bash_start',
        arguments: { command: 'touch forbidden' },
      }),
    );
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    const client = await f.client(f.window.access_token);
    const call = (name, args) => client.callTool({ name, arguments: args }, { timeout: 15000 });
    await assert.rejects(
      client.request(
        { method: 'builtin/processes/activity', params: {} },
        fromJsonSchema({ type: 'object' }),
      ),
      /Method not found/,
    );
    const created = await call('write', { path: 'nested/demo.txt', content: 'alpha\nbeta\n' });
    assert.ok(!created.isError, JSON.stringify(created));
    const edited = await call('edit', {
      path: 'nested/demo.txt',
      edits: [{ oldText: 'beta', newText: 'gamma' }],
    });
    assert.ok(!edited.isError, JSON.stringify(edited));
    for (const [name, args] of [
      ['read', { path: 'nested/demo.txt' }],
      ['grep', { pattern: 'gamma', path: 'nested' }],
      ['find', { pattern: '**/*.txt' }],
      ['ls', { path: 'nested' }],
    ]) {
      const result = await call(name, args);
      assert.ok(!result.isError, name + JSON.stringify(result));
      assert.match(
        JSON.stringify(result),
        name === 'read' || name === 'grep' ? /gamma/ : /demo.txt/,
      );
    }
    assert.equal(await readFile(join(f.cwd, 'nested/demo.txt'), 'utf8'), 'alpha\ngamma\n');
    const cx = await f.client(f.window.access_token, { 'X-Kiko-Runner-Profile': 'codex' });
    const piTools = (await client.listTools()).tools;
    const cxTools = (await cx.listTools()).tools;
    assert.deepEqual(
      cxTools.filter(({ name }) => name !== 'apply_patch'),
      piTools.filter(({ name }) => name !== 'edit'),
    );
    const patch = [
      '*** Begin Patch',
      '*** Update File: nested/demo.txt',
      '@@',
      '-gamma',
      '+delta',
      '*** End Patch',
    ].join('\n');
    await assert.rejects(call('apply_patch', { patch }), /Unknown builtin tool/);
    await assert.rejects(
      cx.callTool({ name: 'edit', arguments: { path: 'nested/demo.txt', edits: [] } }),
      /Unknown builtin tool/,
    );
    const patched = await cx.callTool({ name: 'apply_patch', arguments: { patch } });
    assert.ok(!patched.isError, JSON.stringify(patched));
    assert.equal(await readFile(join(f.cwd, 'nested/demo.txt'), 'utf8'), 'alpha\ndelta\n');

    const started = await call('bash_start', {
      command: 'read line; printf "received:%s" "$line"',
      stdin_open: true,
      yield_time_ms: 0,
    });
    const pid = started.structuredContent.process_id;
    assert.match(pid, /^[0-9a-f-]{36}$/);
    const written = await call('bash_write', {
      process_id: pid,
      text: 'hello\n',
      close_stdin: true,
    });
    assert.equal(written.structuredContent.input_state, 'accepted');
    const polled = await call('bash_poll', { process_id: pid, yield_time_ms: 1000 });
    assert.match(JSON.stringify(polled), /received:hello/);
    const long = await call('bash_start', { command: 'sleep 60', yield_time_ms: 0 });
    assert.ok(
      (await call('bash_list', {})).structuredContent.items.some(
        (item) => item.process_id === long.structuredContent.process_id,
      ),
    );
    await call('bash_terminate', { process_id: long.structuredContent.process_id });
    await call('bash_poll', { process_id: long.structuredContent.process_id, yield_time_ms: 1000 });
    const stopping = await call('bash_start', { command: 'sleep 60', yield_time_ms: 0 });
    assert.ok(!stopping.isError);
    assert.equal(
      (
        await f.manage('POST', '/execution-window', {
          ...f.window,
          control_revision: 3,
          harness_instance_id: randomUUID(),
          access_token: randomBytes(32).toString('hex'),
        })
      ).status,
      409,
    );
    const stop = { ...f.window, control_revision: 3, open: false };
    assert.ok([200, 202].includes((await f.manage('POST', '/stop', stop)).status));
    let state;
    for (let i = 0; i < 160; i++) {
      state = (await f.manage('GET', '/state')).body;
      if (state.verified && !state.active && !state.unknown && !state.pending_writes) break;
      await delay(50);
    }
    assert.equal(state.verified, true);
    assert.equal(state.active + state.unknown + state.pending_writes, 0);
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 409);
    await assert.rejects(call('bash_start', { command: 'touch forbidden' }));
    const next = {
      ...f.window,
      control_revision: 4,
      turn_id: randomUUID(),
      access_token: f.window.access_token,
    };
    assert.equal(
      (
        await f.manage('POST', '/execution-window', {
          ...next,
          access_token: randomBytes(32).toString('hex'),
        })
      ).status,
      409,
    );
    assert.equal((await f.manage('POST', '/execution-window', next)).status, 200);
    assert.notEqual(
      (
        await fetch(f.url, {
          method: 'POST',
          headers: { Authorization: 'Bearer ' + f.window.access_token },
        })
      ).status,
      401,
    );
    const current = await f.client(next.access_token);
    const result = await current.callTool({
      name: 'bash_start',
      arguments: { command: 'printf after-stop' },
      _meta: { 'builtin-mcp/call': { session_id: randomUUID() } },
    });
    assert.ok(!result.isError, JSON.stringify(result));
    assert.match(JSON.stringify(result), /after-stop/);
    const listed = await current.callTool({ name: 'bash_list', arguments: {} });
    assert.equal(
      listed.structuredContent.items.find(
        (item) => item.process_id === result.structuredContent.process_id,
      ).origin_turn_id,
      next.turn_id,
    );
    const shutdownWork = await current.callTool({
      name: 'bash_start',
      arguments: { command: 'sleep 60', yield_time_ms: 0 },
    });
    assert.ok(!shutdownWork.isError);
    assert.ok(!f.logs().includes(next.access_token));
    f.child.kill('SIGTERM');
    const [exit] = await once(f.child, 'exit');
    assert.equal(exit, 0, f.logs());
  },
);

test(
  'management alone receives a minimal acknowledged background completion',
  supported,
  async (t) => {
    const f = await fixture(t);
    assert.equal((await f.manage('POST', '/execution-window', f.window)).status, 200);
    const client = await f.client(f.window.access_token);
    const call = (name, args) => client.callTool({ name, arguments: args }, { timeout: 15000 });
    const quick = await call('bash_start', { command: 'exit 0' });
    assert.equal(quick.structuredContent.state, 'exited');
    const start = await call('bash_start', {
      command: 'read line; printf "not-in-completion-%s" "$line"; exit 7',
      stdin_open: true,
      yield_time_ms: 0,
    });
    assert.equal(start.structuredContent.state, 'running');
    const id = start.structuredContent.process_id;
    const pending = () => f.manage('GET', '/state');
    const ack = (process_ids) => f.manage('POST', '/process-completions/ack', { process_ids });
    assert.equal((await pending()).body.completions, undefined);
    assert.equal((await ack([id])).status, 200, 'an early ack cannot consume pending work');
    assert.equal((await ack(['malformed'])).status, 400);
    const result = await call('bash_write', { process_id: id, text: 'test\n', close_stdin: true });
    assert.equal(result.structuredContent.input_state, 'accepted');
    let state;
    for (let i = 0; i < 100; i++) {
      state = await pending();
      if (state.body.completions) break;
      await delay(50);
    }
    assert.deepEqual(state.body.completions, [
      {
        process_id: id,
        origin_turn_id: f.window.turn_id,
        outcome: 'failed',
        exit_code: 7,
      },
    ]);
    // Command evidence is independent of the mutable execution window and not a
    // public tool. Command output is still available through its original handle.
    const poll = await call('bash_poll', { process_id: id });
    assert.match(JSON.stringify(poll.structuredContent), /not-in-completion-test/);
    assert.equal(
      (
        await fetch(new URL('/process-completions/ack', f.url), {
          method: 'POST',
          headers: { Authorization: 'Bearer ' + f.window.access_token },
          body: JSON.stringify({ process_ids: [id] }),
        })
      ).status,
      404,
    );
    assert.deepEqual((await pending()).body.completions, state.body.completions);
    assert.equal((await ack([id])).status, 200);
    assert.equal((await ack([id])).status, 200);
    assert.equal((await pending()).body.completions, undefined);
  },
);
