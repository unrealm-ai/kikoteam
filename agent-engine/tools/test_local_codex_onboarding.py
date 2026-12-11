"""Managed local CX contract tests without Docker, a real Codex login or a provider."""

import http.server
import os
from pathlib import Path
import shutil
import socket
import socketserver
import stat
import subprocess
import sys
import tempfile
import threading
import time
import unittest


TOOLS = Path(__file__).resolve().parent
SUPPORTED_HOST = sys.platform.startswith(("darwin", "linux"))
HOST_ALIAS = "host.docker.internal" if sys.platform == "darwin" else "kiko-local-codex.invalid"
# HTTPServer.server_bind does a reverse DNS lookup before listen().
# These loopback fixtures are only testing the launcher, not host DNS.
class LoopbackHTTPServer(socketserver.TCPServer):
    allow_reuse_address = True


FAKE_CODEX = r'''
import http.server
import socketserver
import os
from pathlib import Path
import signal
import subprocess
import sys
import time
from urllib.parse import urlsplit

assert "OPENAI_API_KEY" not in os.environ
if sys.argv[1:] == ["--version"]:
    print(os.environ.get("FAKE_CODEX_VERSION", "codex-cli 0.174.0"))
    sys.exit(0)
depth = int(os.environ.get("FAKE_CODEX_WRAPPER_DEPTH", "0"))
if "FAKE_CODEX_WRAPPED_CHILD" not in os.environ:
    with open(os.environ["FAKE_CODEX_CALLS"], "a") as calls:
        calls.write(sys.argv[1] + "\n")
native_home = Path(os.environ["FAKE_CODEX_NATIVE_HOME"])
if sys.argv[1] == "login":
    assert Path(os.environ.get("CODEX_HOME", str(Path.home() / ".codex"))) == native_home
    if sys.argv[1:] == ["login", "status"]:
        if os.environ.get("FAKE_CODEX_LOGIN_STALL"):
            time.sleep(60)
        if os.environ["FAKE_CODEX_AUTHORIZED"] != "yes":
            print("Not logged in", file=sys.stderr)
            sys.exit(1)
    sys.exit(0)
managed_home = Path(os.environ["CODEX_HOME"])
assert managed_home != native_home
assert Path.home() == managed_home / "process-home"
assert (managed_home / "auth.json").is_symlink()
assert (managed_home / "auth.json").resolve() == native_home / "auth.json"
config = (managed_home / "config.toml").read_text()
assert 'cli_auth_credentials_store = "file"' in config
assert "UNTRUSTED_NATIVE_CONFIG" not in config
assert sys.argv[1] == "app-server"
assert sys.argv[sys.argv.index("--ws-auth") + 1] == "capability-token"
assert Path(sys.argv[sys.argv.index("--ws-token-file") + 1]).name == "app-server.capability"
address = urlsplit(sys.argv[sys.argv.index("--listen") + 1])
assert address.hostname == "127.0.0.1"

# Model a package shim plus an optional extra wrapper. They do not forward
# signals when killed; the launcher must supervise the whole isolated job.
with open(os.environ["FAKE_CODEX_PIDS"], "a") as children:
    children.write(str(os.getpid()) + "\n")
if depth:
    child = subprocess.Popen([sys.executable, __file__, *sys.argv[1:]], env={
        **os.environ, "FAKE_CODEX_WRAPPER_DEPTH": str(depth - 1),
        "FAKE_CODEX_WRAPPED_CHILD": "yes",
    })
    sys.exit(child.wait())
if os.environ.get("FAKE_CODEX_DONT_BIND"):
    while True:
        time.sleep(1)
if os.environ.get("FAKE_CODEX_IGNORE_TERM"):
    signal.signal(signal.SIGTERM, signal.SIG_IGN)

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200 if self.path == "/readyz" else 404)
        self.end_headers()

class LoopbackHTTPServer(socketserver.TCPServer):
    allow_reuse_address = True

LoopbackHTTPServer((address.hostname, address.port), Handler).serve_forever()
'''


class Onboarding(unittest.TestCase):
    def setUp(self):
        cleanup = tempfile.TemporaryDirectory(prefix="kiko-codex-test-")
        self.addCleanup(cleanup.cleanup)
        base = Path(cleanup.name).resolve()
        self.checkout = base / "checkout with space"
        self.home = base / "home"
        self.storage = base / "runner"
        self.bin = base / "bin"
        self.tools = self.checkout / "agent-engine" / "tools"
        scripts = self.tools.parent / "scripts"
        for path in [self.tools, self.home, self.storage, self.bin, scripts]:
            path.mkdir(parents=True)
        for name in ["local-codex-paths.sh", "local-codex.sh", "local-codex-watcher.sh", "publish-local-codex-connection.sh",
                     "start-host-codex-app-server.sh"]:
            shutil.copy2(TOOLS / name, self.tools)
        shutil.copy2(TOOLS.parent / "scripts" / "codex-app-server.toml", scripts)
        if sys.platform.startswith("linux"):
            # Fast lifecycle tests use a loopback listener. Linux deployment
            # tests exercise the real bridge-discovery helper separately.
            (self.tools / "local-codex-linux-network.sh").write_text(
                '[ "$1" = bind ] && printf "%s\\n" "127.0.0.1"\n')
        code = self.bin / "codex"
        code.write_text(f"#!{sys.executable}\n" + FAKE_CODEX)
        code.chmod(0o700)
        self.calls = base / "calls"
        self.pids = base / "pids"
        self.native = self.home / ".codex"
        self.native.mkdir(mode=0o700)
        self.native_config = '# UNTRUSTED_NATIVE_CONFIG should not enter isolated CX\n'
        (self.native / "config.toml").write_text(self.native_config)
        self.native_auth = self.native / "auth.json"
        self.native_auth.write_text('{"fixture": "synthetic not a credential"}\n')
        self.native_auth.chmod(0o600)
        self.env = {
            **os.environ,
            "HOME": str(self.home),
            "CODEX_HOME": str(self.native),
            "FAKE_CODEX_NATIVE_HOME": str(self.native),
            "PATH": f"{self.bin}:{os.environ.get('PATH', '/usr/bin:/bin')}",
            "OPENAI_API_KEY": "synthetic-credential-that-must-not-reach-the-child",
            "FAKE_CODEX_CALLS": str(self.calls),
            "FAKE_CODEX_PIDS": str(self.pids),
            "FAKE_CODEX_AUTHORIZED": "yes",
        }
        with socket.socket() as probe:
            probe.bind(("127.0.0.1", 0))
            self.port = probe.getsockname()[1]
        self.env["KIKO_LOCAL_CODEX_APP_SERVER_PORT"] = str(self.port)

    def paths(self, action="prepare", storage=None, checkout=None, check=True):
        return subprocess.run(
            ["/bin/sh", self.tools / "local-codex-paths.sh", action, checkout or self.checkout,
             storage or self.storage],
            env=self.env, capture_output=True, text=True, check=check, timeout=8)

    def host(self, *args, env=None):
        return subprocess.run([self.tools / "local-codex.sh", *args], env=env or self.env,
                              capture_output=True, text=True, timeout=8)

    def test_prepare_is_stable_without_launch_or_offer(self):
        out = self.paths().stdout.strip()
        root = Path(out)
        cap = root / "app-server.capability"
        original = cap.read_bytes()
        self.assertRegex(original, rb"^[a-f0-9]{64}\n$")
        self.assertNotIn(original.strip().decode(), out)
        self.assertEqual(stat.S_IMODE(cap.stat().st_mode), 0o600)
        self.assertEqual(stat.S_IMODE((root / "connection").stat().st_mode), 0o700)
        self.assertEqual(list((root / "connection").iterdir()), [])
        self.assertEqual(list((root / "workspaces").iterdir()), [])
        self.assertFalse(self.calls.exists())
        self.assertEqual(self.paths().stdout.strip(), out)
        self.assertEqual(self.paths("resolve").stdout.strip(), out)
        self.assertEqual(cap.read_bytes(), original)
        cwd = self.home / ".kiko-codex/cwd"
        self.assertEqual(stat.S_IMODE(cwd.stat().st_mode), 0o700)
        sentinel = cwd / "fixture"
        sentinel.write_text("same host work root")
        another = self.checkout.parent / "second checkout"
        another.mkdir()
        self.assertNotEqual(self.paths(checkout=another).stdout.strip(), out)
        self.assertEqual(sentinel.read_text(), "same host work root")

    def test_reject_unsafe_stable_cwd(self):
        self.paths()
        cwd = self.home / ".kiko-codex/cwd"
        self.assertNotEqual(self.paths(storage=cwd, check=False).returncode, 0)
        cwd.rmdir()
        cwd.symlink_to(self.storage)
        self.assertNotEqual(self.paths(check=False).returncode, 0)
        self.assertEqual(list(self.storage.iterdir()), [])

    def test_reject_overlap_and_symlink(self):
        self.assertNotEqual(self.paths(storage=self.home, check=False).returncode, 0)
        self.assertFalse((self.home / ".kiko-codex").exists())
        (self.home / ".kiko-codex").symlink_to(self.storage)
        self.assertNotEqual(self.paths(check=False).returncode, 0)
        self.assertEqual(list(self.storage.iterdir()), [])

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_host_waits_for_explicit_login(self):
        root = Path(self.paths().stdout.strip())
        result = self.host("start", env={**self.env, "FAKE_CODEX_AUTHORIZED": "no"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Run codex login in your terminal", result.stderr)
        self.assertEqual(self.calls.read_text(), "login\n")
        self.assertEqual(list((root / "connection").iterdir()), [])
        self.assertEqual(self.host("login").returncode, 0)
        self.assertEqual(self.calls.read_text(), "login\nlogin\n")

    def assert_no_listener(self):
        with socket.socket() as probe:
            self.assertNotEqual(probe.connect_ex(("127.0.0.1", self.port)), 0)

    def check_managed_start_and_stop(self, depth):
        root = Path(self.paths().stdout.strip())
        capability = root / "app-server.capability"
        before = capability.read_text()
        offer = root / "connection" / "app-server.env"
        env = {**self.env, "FAKE_CODEX_WRAPPER_DEPTH": str(depth), "FAKE_CODEX_IGNORE_TERM": "yes"}
        proc = subprocess.Popen([self.tools / "local-codex.sh", "start"], env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            deadline = time.monotonic() + 8
            while not offer.exists() and proc.poll() is None and time.monotonic() < deadline:
                time.sleep(0.1)
            if proc.poll() is not None or not offer.is_file():
                if proc.poll() is None:
                    proc.terminate()
                stdout, stderr = proc.communicate(timeout=8)
                self.fail(f"host did not publish a connection: exit={proc.returncode}; "
                          f"stderr={stderr!r}; stdout={stdout!r}")
            self.assertEqual(
                offer.read_text(), f"KIKO_LOCAL_CODEX_WS_URL=ws://{HOST_ALIAS}:{self.port}/\n"
                "KIKO_LOCAL_CODEX_WS_TOKEN=" + before)
            self.assertEqual(stat.S_IMODE(offer.stat().st_mode), 0o600)
            self.assertEqual(self.calls.read_text(), "login\napp-server\n")
            pids = [int(line) for line in self.pids.read_text().splitlines()]
            self.assertEqual(len(pids), depth + 1)
            self.assertTrue(all(os.getpgid(pid) == pids[0] for pid in pids))
            auth = root / "codex" / "auth.json"
            self.assertEqual(auth.readlink(), self.native_auth)
            self.assertEqual((self.native / "config.toml").read_text(), self.native_config)
            # The reference still resolves after Codex's atomic token refresh.
            replacement = self.native / "replacement.json"
            replacement.write_text('{"fixture": "new synthetic value"}\n')
            replacement.chmod(0o600)
            replacement.replace(self.native_auth)
            self.assertEqual(auth.read_bytes(), self.native_auth.read_bytes())
            verified = root / "connection" / ".env"
            self.assertFalse(verified.exists())  # Backend owns verification.
            verified.write_text("managed Record from Backend")
            self.assertNotEqual(self.host("start").returncode, 0)
            self.assertEqual(self.calls.read_text(), "login\napp-server\n")
        finally:
            if proc.poll() is None:
                proc.terminate()
            stdout, stderr = proc.communicate(timeout=8)
        self.assertIn("Local Codex is ready", stdout)
        self.assertNotIn(before.strip(), stdout + stderr)
        self.assertFalse(offer.exists())
        self.assertEqual(verified.read_text(), "managed Record from Backend")
        self.assertEqual(capability.read_text(), before)
        self.assert_no_listener()
        self.assertFalse((root / ".host-app-server").exists())

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_managed_start_and_stop_touch_only_own_host_app_server(self):
        self.check_managed_start_and_stop(depth=0)

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_wrapped_app_server_ready_and_its_descendants_stopped(self):
        self.check_managed_start_and_stop(depth=2)

    def wait_until(self, func, seconds=9, host_log=None):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            if func():
                return
            time.sleep(0.05)
        if not func():
            diagnostic = host_log.read_text()[-1200:] if host_log and host_log.is_file() else ""
            self.fail(f"expected host watcher state was not reached; {diagnostic}")

    def watcher(self, root, **env):
        mail = root / "activation"
        (mail / "enabled").mkdir(mode=0o700)
        proc = subprocess.Popen(["/bin/sh", self.tools / "local-codex-watcher.sh"],
                                env={**self.env, **env}, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

        def stop():
            if (mail / "enabled").is_dir():
                (mail / "enabled").rmdir()
            self.assertEqual(proc.wait(timeout=8), 0)

        self.addCleanup(stop)
        self.wait_until(lambda: (root / ".activation-watcher" / "pid").is_file())
        return mail, proc

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_watcher_starts_only_on_request_and_recovers_next_request(self):
        root = Path(self.paths().stdout.strip())
        offer = root / "connection" / "app-server.env"
        mail, proc = self.watcher(root)
        self.assertFalse(self.calls.exists())
        request = mail / "requested"
        request.write_text("not a command")
        self.wait_until(lambda: not request.exists())
        self.assertFalse(self.calls.exists())
        request.touch(0o600)
        self.wait_until(lambda: offer.exists() and not (mail / "starting").exists(),
                        host_log=root / "last-auto-start.log")
        first_record = offer.read_bytes()
        self.assertEqual(self.calls.read_text(), "login\napp-server\n")
        old_pid = int(self.pids.read_text().strip())
        os.kill(old_pid, 15)
        self.wait_until(lambda: not offer.exists())
        self.assertEqual(self.calls.read_text(), "login\napp-server\n")
        request.touch(0o600)
        self.wait_until(lambda: offer.exists() and not (mail / "starting").exists(),
                        host_log=root / "last-auto-start.log")
        self.assertEqual(offer.read_bytes(), first_record)
        self.assertEqual(self.calls.read_text(), "login\napp-server\nlogin\napp-server\n")
        (mail / "enabled").rmdir()
        self.assertEqual(proc.wait(timeout=8), 0)
        self.assertFalse(offer.exists())
        self.assert_no_listener()

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_watcher_never_opens_login(self):
        root = Path(self.paths().stdout.strip())
        mail, _ = self.watcher(root, FAKE_CODEX_AUTHORIZED="no")
        (mail / "requested").touch(0o600)
        self.wait_until(lambda: (mail / "login-required").is_dir())
        self.assertEqual(self.calls.read_text(), "login\n")  # login status, not interactive login
        self.assertFalse((root / "connection" / "app-server.env").exists())

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_nonshareable_native_login_does_not_request_second_login(self):
        root = Path(self.paths().stdout.strip())
        (self.native / "config.toml").write_text('cli_auth_credentials_store = "keyring"\n')
        mail, _ = self.watcher(root)
        (mail / "requested").touch(0o600)
        self.wait_until(lambda: (mail / "auth-not-shareable").is_dir())
        self.assertFalse((mail / "login-required").exists())
        self.assertFalse((root / "connection" / "app-server.env").exists())
        self.assertEqual(self.calls.read_text(), "login\n")

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_old_cli_and_unsafe_auth_file_not_shared(self):
        self.paths()
        old = self.host("start", env={**self.env, "FAKE_CODEX_VERSION": "codex-cli 0.173.0"})
        self.assertEqual(old.returncode, 22)
        self.native_auth.chmod(0o644)
        self.assertEqual(self.host("start").returncode, 22)
        self.assertEqual(self.calls.read_text(), "login\nlogin\n")

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_watcher_stalled_login_check_is_bounded(self):
        root = Path(self.paths().stdout.strip())
        mail, _ = self.watcher(root, FAKE_CODEX_LOGIN_STALL="yes")
        (mail / "requested").touch(0o600)
        self.wait_until(lambda: (mail / "failed").is_dir())
        self.assertEqual(self.calls.read_text(), "login\n")
        self.assertFalse((root / ".host-app-server").exists())

    @unittest.skipUnless(SUPPORTED_HOST, "managed host Codex")
    def test_unrelated_listener_appearing_after_launch_is_not_probed_or_stopped(self):
        root = Path(self.paths().stdout.strip())
        env = {**self.env, "FAKE_CODEX_WRAPPER_DEPTH": "1", "FAKE_CODEX_DONT_BIND": "yes"}
        requests = []

        class ForeignHandler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                requests.append(self.path)
                self.send_response(200)
                self.end_headers()

        proc = subprocess.Popen([self.tools / "local-codex.sh", "start"], env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            # Ensure the impostor listener appears only after the initial free-port check.
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline and proc.poll() is None:
                if self.pids.exists() and len(self.pids.read_text().splitlines()) == 2:
                    break
                time.sleep(0.025)
            self.assertEqual(len(self.pids.read_text().splitlines()), 2)
            with LoopbackHTTPServer(("127.0.0.1", self.port), ForeignHandler) as foreign:
                t = threading.Thread(target=foreign.serve_forever)
                t.start()
                try:
                    time.sleep(1)
                    if proc.poll() is not None:
                        _, stderr = proc.communicate(timeout=8)
                        self.fail(f"host exited while a foreign listener was present: {stderr}")
                    self.assertFalse((root / "connection" / "app-server.env").exists())
                    proc.terminate()
                    stdout, _ = proc.communicate(timeout=8)
                    self.assertNotIn("Local Codex is ready", stdout)
                    self.assertEqual(requests, [])
                    with socket.create_connection(("127.0.0.1", self.port), timeout=1):
                        pass
                finally:
                    foreign.shutdown()
                    t.join()
        finally:
            if proc.poll() is None:
                proc.terminate()
            proc.communicate(timeout=8)


if __name__ == "__main__":
    unittest.main()
