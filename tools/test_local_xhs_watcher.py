"""Isolated host-to-launcher handoff tests; no actual Docker commands."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import unittest


WATCHER = Path(__file__).resolve().with_name("local-xhs-watcher.sh")


class TestLocalXHSWatcher(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        (self.root / "tools").mkdir()
        shutil.copy2(WATCHER, self.root / "tools/local-xhs-watcher.sh")
        self.state = self.root / ".kiko-local"
        self.state.mkdir(mode=0o700)
        self.mail = self.state / "xhs-activation"
        self.mail.mkdir(mode=0o700)
        (self.mail / "enabled").mkdir(mode=0o700)
        self.trace = self.root / "trace"
        launcher = self.root / "start.sh"
        launcher.write_text(
            '#!/bin/sh\n[ "$#" = 1 ] && [ "$1" = xhs ] || exit 2\n'
            'printf "%s\\n" "$1" >> "$TRACE"\n'
            '[ ! -e "$FAIL" ]\n'
        )
        launcher.chmod(0o700)
        self.fail = self.root / "fail"
        self.proc = subprocess.Popen(
            ["/bin/sh", self.root / "tools/local-xhs-watcher.sh"],
            env={**os.environ, "TRACE": str(self.trace), "FAIL": str(self.fail)},
            stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
        )
        self.addCleanup(self.stop)
        self.until(lambda: (self.state / "xhs-watcher.lock/pid").is_file())

    def until(self, predicate, window=5):
        end = time.monotonic() + window
        while not predicate() and self.proc.poll() is None and time.monotonic() < end:
            time.sleep(0.05)
        self.assertTrue(predicate(), "watcher did not reach expected state")

    def stop(self):
        if self.proc.poll() is None:
            self.proc.terminate()
        self.proc.communicate(timeout=5)

    def test_only_fresh_empty_marker_triggers_fixed_command(self):
        requested = self.mail / "requested"
        requested.write_text("no arguments are allowed from a mailbox")
        self.until(lambda: not requested.exists())
        self.assertFalse(self.trace.exists())
        requested.touch()
        old = time.time() - 180
        os.utime(requested, (old, old))
        self.until(lambda: not requested.exists())
        self.assertFalse(self.trace.exists())
        requested.touch()
        self.until(lambda: self.trace.exists() and not (self.mail / "starting").exists())
        self.assertEqual(self.trace.read_text().splitlines(), ["xhs"])
        (self.mail / "enabled").rmdir()
        self.proc.communicate(timeout=5)
        self.assertEqual(self.proc.returncode, 0)

    def test_failure_propagates_without_automatic_restart_loop(self):
        self.fail.touch()
        (self.mail / "requested").touch()
        self.until(lambda: (self.mail / "failed").is_dir())
        self.assertEqual(self.trace.read_text().splitlines(), ["xhs"])
        self.assertFalse((self.mail / "requested").exists())


if __name__ == "__main__":
    unittest.main()
