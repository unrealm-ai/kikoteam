import { execFileSync } from 'node:child_process';
import { readFileSync, statSync } from 'node:fs';
import type { ProcessRecord } from './model.js';

// A Runner boot UUID identifies its application process, not the namespace
// in which a saved PGID is meaningful. Do not equate changed namespaces
// with destruction of the old one (the ledger may live on shared storage).
export function processDomain(): string | undefined {
  try {
    if (process.platform === 'linux') {
      const boot = readFileSync('/proc/sys/kernel/random/boot_id', 'utf8').trim();
      // This procfs magic link names the kernel PID namespace object.
      const ns = statSync('/proc/self/ns/pid', { bigint: true });
      return /^[0-9a-f-]{36}$/i.test(boot) ? `linux:${boot}:${ns.dev}:${ns.ino}` : undefined;
    }
    if (process.platform === 'darwin') {
      const boot = execFileSync('/usr/sbin/sysctl', ['-n', 'kern.bootsessionuuid'], {
        encoding: 'utf8',
        timeout: 1000,
        maxBuffer: 256,
      }).trim();
      if (/^[0-9a-f-]{36}$/i.test(boot)) return `darwin:${boot}`;
    }
  } catch {
    // A partial identity is not a recovery witness.
  }
  return undefined;
}

export function recoveredGroupGone(record: ProcessRecord, domain?: string): boolean {
  if (record.group_quiescent === true) return true;
  if (!domain || record.process_domain !== domain) return false;
  if (
    record.pid === null ||
    !Number.isSafeInteger(record.pid) ||
    record.pid < 2 ||
    !record.process_identity
  )
    return false;
  try {
    // Signal 0 only checks existence. A reused group also yields "exists"
    // (or EPERM), neither of which proves the original incarnation gone.
    process.kill(-record.pid, 0);
    return false;
  } catch (error) {
    return (error as NodeJS.ErrnoException).code === 'ESRCH';
  }
}
