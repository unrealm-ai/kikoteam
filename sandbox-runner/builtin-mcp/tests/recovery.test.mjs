import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { test } from 'node:test';
import { processDomain, recoveredGroupGone } from '../dist/process/recovery.js';

test(
  'only a matching boot and PID namespace attest to a recovered group',
  {
    skip: !['darwin', 'linux'].includes(process.platform),
  },
  async () => {
    const domain = processDomain();
    assert.ok(domain);
    const child = spawn('/bin/sleep', ['15'], { detached: true, stdio: 'ignore' });
    const exited = once(child, 'exit');
    try {
      await once(child, 'spawn');
      const record = {
        pid: child.pid,
        process_identity: '[recorded at attach]',
        process_domain: domain,
        group_quiescent: null,
      };
      assert.equal(recoveredGroupGone(record, domain), false);
      child.kill('SIGTERM');
      await exited;
      assert.equal(recoveredGroupGone(record, domain), true);
      assert.equal(recoveredGroupGone(record, 'other-execution-domain'), false);
      assert.equal(recoveredGroupGone({ ...record, process_domain: undefined }, domain), false);
      assert.equal(recoveredGroupGone({ ...record, pid: null }, domain), false);
      assert.equal(recoveredGroupGone({ ...record, group_quiescent: true }), true);
    } finally {
      if (child.exitCode === null && child.signalCode === null) child.kill('SIGTERM');
      await exited;
    }
  },
);
