import assert from 'node:assert/strict';
import { test } from 'node:test';
import { mkdtemp, mkdir, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { ProcessStore } from '../dist/process/store.js';
import { DatabaseSync } from 'node:sqlite';

async function fixture(t, activitySource) {
  const root = await mkdtemp(join(tmpdir(), 'builtin-activity-store-'));
  const cwd = join(root, 'work');
  await mkdir(cwd);
  const config = {
    workspace_id: 'ws-test',
    session_id: 'sess-test',
    environment_instance_id: 'env-test',
    executor_boot_id: 'boot',
    state_directory: join(root, 'private'),
    cwd,
    activity_source: activitySource,
  };
  let store = new ProcessStore(config);
  t.after(() => {
    store.close();
    return rm(root, { recursive: true, force: true });
  });
  return {
    get store() {
      return store;
    },
    config,
    reopen(edit) {
      store.close();
      if (edit) {
        const db = new DatabaseSync(join(config.state_directory, 'processes.sqlite'));
        try {
          edit(db);
        } finally {
          db.close();
        }
      }
      store = new ProcessStore(config);
    },
  };
}

function record(id, changes = {}) {
  return {
    process_id: id,
    created_at: '2026-10-29T00:00:00.000Z',
    state: 'exited',
    group_quiescent: true,
    output_closed: true,
    ...changes,
  };
}

test('management activity summarizes every record, including lost groups and tail output', async (t) => {
  const { store } = await fixture(t);
  store.transaction(() => {
    for (let i = 0; i < 150; i++) {
      store.putProcess(record(`lost-${i}`, { state: 'lost', group_quiescent: null }));
    }
    store.putProcess(record('descendants', { group_quiescent: false }));
    store.putProcess(record('tail', { output_closed: false }));
    store.putProcess(record('quiet'));
  });
  const observed = store.activity();
  assert.equal(observed.active, 1);
  assert.equal(observed.unknown, 150);
  assert.equal(observed.pending_writes, 1);
  assert.ok(Number.isSafeInteger(observed.revision));
  assert.deepEqual(store.activity(), observed, 'management reads must not count as activity');
});

test('lost result stops contributing unknown activity only with both settled facts', async (t) => {
  const { store } = await fixture(t);
  const facts = () => {
    const { unknown, pending_writes } = store.activity();
    return [unknown, pending_writes];
  };
  for (const [group_quiescent, output_closed, expected] of [
    [null, true, [1, 0]],
    [false, true, [1, 0]],
    [true, false, [1, 1]],
    [true, null, [1, 1]],
    [1, true, [1, 0]],
    [true, 1, [1, 0]],
    [true, true, [0, 0]],
  ]) {
    store.transaction(() =>
      store.putProcess(record('lost', { state: 'lost', group_quiescent, output_closed })),
    );
    assert.deepEqual(facts(), expected);
  }
  const effect = {
    operation_id: 'write-lost',
    process_id: 'lost',
    tool: 'bash_write',
    phase: 'effect_pending',
  };
  store.transaction(() => {
    store.putOperation(effect);
    store.beginFileCall();
  });
  assert.deepEqual(facts(), [0, 2], 'settled process does not erase pending effects');
  store.transaction(() => {
    store.putOperation({ ...effect, phase: 'complete' });
    store.finishFileCall(true);
  });
  assert.deepEqual(facts(), [1, 0], 'file-write uncertainty is independent of a settled process');
});

test('activity revision records a complete idle-busy-idle interval between observations', async (t) => {
  const { store } = await fixture(t);
  const initial = store.activity();
  store.transaction(() => {
    store.putProcess(record('process', { state: 'running', group_quiescent: false }));
  });
  store.transaction(() => store.putProcess(record('process')));
  const final = store.activity();
  assert.equal(final.active, 0);
  assert.equal(final.unknown, 0);
  assert.equal(final.pending_writes, 0);
  assert.ok(final.revision >= initial.revision + 2);
  assert.deepEqual(store.activity(), final);
});

test('failed activity mutation rolls back and the poisoned store cannot report idle', async (t) => {
  const f = await fixture(t);
  const { store } = f;
  const initial = store.activity();
  assert.throws(() =>
    store.transaction(() => {
      store.putProcess(record('uncommitted', { state: 'running', group_quiescent: false }));
      throw new Error('synthetic commit boundary failure');
    }),
  );
  assert.throws(() => store.activity());
  f.reopen();
  assert.deepEqual(
    f.store.activity(),
    initial,
    'revision and process write must roll back together',
  );
});

test('file-worker pending effects and uncertainty survive the management process restarting', async (t) => {
  const f = await fixture(t);
  const initial = f.store.activity();
  f.store.transaction(() => f.store.beginFileCall());
  assert.equal(f.store.activity().pending_writes, 1);
  f.reopen();
  assert.equal(f.store.activity().pending_writes, 1);
  f.store.transaction(() => f.store.recoverFileCalls());
  assert.equal(f.store.activity().pending_writes, 0);
  assert.equal(f.store.activity().unknown, 1);
  f.store.transaction(() => f.store.beginFileCall());
  f.store.transaction(() => f.store.finishFileCall(false));
  assert.equal(
    f.store.activity().unknown,
    1,
    'a later successful call cannot clear old uncertainty',
  );
  f.reopen();
  assert.equal(f.store.activity().unknown, 1);
  assert.ok(f.store.activity().revision > initial.revision);
});

test('version one migration preserves old process facts and revision exhaustion cannot wrap', async (t) => {
  const f = await fixture(t);
  f.store.transaction(() =>
    f.store.putProcess(record('old', { state: 'lost', group_quiescent: null })),
  );
  f.reopen((db) => {
    db.exec(
      "UPDATE meta SET value='1' WHERE key='version'; DELETE FROM meta WHERE key='activity_revision'",
    );
  });
  assert.equal(f.store.activity().unknown, 1);
  f.reopen((db) => {
    db.prepare('UPDATE meta SET value=? WHERE key=?').run(
      String(Number.MAX_SAFE_INTEGER),
      'activity_revision',
    );
  });
  assert.throws(() => f.store.transaction(() => f.store.putProcess(record('too-late'))));
  f.reopen();
  assert.equal(f.store.activity().revision, Number.MAX_SAFE_INTEGER);
  assert.equal(f.store.process('too-late'), undefined);
});

test('a running start receipt registers exactly one replayable completion after all output settles', async (t) => {
  const f = await fixture(t, { connection_id: 'managed-test' });
  const settled = record('background', {
    origin_turn_id: 'turn-original',
    stop_reason: null,
    exit_code: 0,
    termination_signal: null,
  });
  const running = { ...settled, state: 'running', group_quiescent: false, output_closed: false };
  const op = { operation_id: 'op-bg', tool: 'bash_start', process_id: 'background' };
  f.store.transaction(() => f.store.putProcess(running));
  f.store.finish(op, { content: [], structuredContent: { state: 'running' } });
  f.store.acknowledgeCompletions(['background']);
  f.store.transaction(() => f.store.putProcess({ ...settled, output_closed: false }));
  assert.deepEqual(f.store.pendingCompletions(), []);
  f.reopen();
  f.store.transaction(() => f.store.putProcess(settled));
  f.store.expire(settled);
  f.reopen();
  const want = [
    {
      process_id: 'background',
      origin_turn_id: 'turn-original',
      outcome: 'succeeded',
      exit_code: 0,
    },
  ];
  assert.deepEqual(f.store.pendingCompletions(), want);
  assert.deepEqual(f.store.pendingCompletions(), want, 'lost responses permit repeat delivery');
  f.store.acknowledgeCompletions(['background', 'not-present']);
  f.store.acknowledgeCompletions(['background']);
  f.reopen();
  assert.deepEqual(f.store.pendingCompletions(), []);
});

test('terminal races preserve outcomes, synchronous and failed starts do not register', async (t) => {
  const f = await fixture(t, { connection_id: 'managed-test' });
  const observed = (state) => ({ content: [], structuredContent: { state } });
  const variants = [
    ['background-success', {}, observed('running'), 'succeeded'],
    ['background-failure', { exit_code: 7 }, observed('running'), 'failed'],
    ['background-timeout', { stop_reason: 'deadline_reached' }, observed('running'), 'timed_out'],
    ['background-cancel', { stop_reason: 'user_requested' }, observed('running'), 'cancelled'],
    ['background-recovered', { state: 'lost', exit_code: 7 }, observed('running'), 'unknown'],
    ['synchronous', {}, observed('exited')],
    ['rpc-error', {}, { ...observed('running'), isError: true }],
  ];
  for (const [id, changes, result] of variants) {
    // The process can finish before persistence of the running response.
    f.store.transaction(() =>
      f.store.putProcess(
        record(id, {
          origin_turn_id: 'turn-original',
          stop_reason: null,
          exit_code: 0,
          termination_signal: null,
          ...changes,
        }),
      ),
    );
    f.store.finish({ operation_id: `op-${id}`, tool: 'bash_start', process_id: id }, result);
  }
  assert.deepEqual(
    f.store
      .pendingCompletions()
      .map(({ process_id, outcome, exit_code }) => [process_id, outcome, exit_code]),
    variants
      .filter((item) => item[3])
      .map(([id, changes, , outcome]) => [
        id,
        outcome,
        outcome === 'unknown' ? null : (changes.exit_code ?? 0),
      ])
      .sort(([a], [b]) => a.localeCompare(b)),
  );
});

test('upgrade of an old ledger does not register historic running receipts', async (t) => {
  const f = await fixture(t, { connection_id: 'managed-test' });
  f.store.transaction(() => f.store.putProcess(record('historic')));
  f.store.finish(
    { operation_id: 'old-op', tool: 'bash_start', process_id: 'historic' },
    { content: [], structuredContent: { state: 'running' } },
  );
  f.reopen((db) => db.exec('DROP TABLE pending_process_completions'));
  assert.equal(f.store.operation('old-op').result.structuredContent.state, 'running');
  assert.deepEqual(f.store.pendingCompletions(), []);
});

test('completion batches are bounded and acknowledging the head exposes the remainder', async (t) => {
  const f = await fixture(t, { connection_id: 'managed-test' });
  for (let i = 0; i < 20; i++) {
    const id = String(i).padStart(2, '0');
    f.store.transaction(() =>
      f.store.putProcess(
        record(id, {
          origin_turn_id: 'turn-original',
          exit_code: 0,
          termination_signal: null,
        }),
      ),
    );
    f.store.finish(
      { operation_id: `op-${id}`, tool: 'bash_start', process_id: id },
      { content: [], structuredContent: { state: 'running' } },
    );
  }
  const first = f.store.pendingCompletions().map(({ process_id }) => process_id);
  assert.equal(first.length, 16);
  assert.equal(first.at(-1), '15');
  f.store.acknowledgeCompletions(first);
  assert.deepEqual(
    f.store.pendingCompletions().map(({ process_id }) => process_id),
    ['16', '17', '18', '19'],
  );
});
