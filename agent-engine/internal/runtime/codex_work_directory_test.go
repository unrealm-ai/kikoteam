package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
)

func TestCodexWorkDirectoriesSharePiDataLayout(t *testing.T) {
	root, temp := t.TempDir(), t.TempDir()
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", temp)
	workspace := NewID()
	for _, session := range []string{NewID(), NewID()} {
		data := filepath.Join(root, "workspaces", workspace, "sessions", session)
		pi := (&Worker{Root: root}).nativeDirectory(repository.Work{WorkspaceID: workspace, Assignment: repository.Assignment{SessionID: session}})
		if pi != filepath.Join(data, "pi") {
			t.Fatalf("legacy Pi layout changed: %q", pi)
		}
		want := codexSessionDirectories{work: filepath.Join(temp, session, "work"), record: filepath.Join(data, "cx")}
		for range 2 {
			got, err := prepareCodexSessionDirectories(root, workspace, session, false, false)
			if err != nil || got != want {
				t.Fatalf("API CX directory = %+v, %v; want %+v", got, err, want)
			}
		}
		if err := requirePrivateDir(want.work); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCodexHostMountContainsOnlyWorkspaces(t *testing.T) {
	t.Setenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT", "")
	t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", "")
	root := t.TempDir()
	hostRoot := filepath.Join(t.TempDir(), "host-data")
	mount := filepath.Join(t.TempDir(), "workspaces-mount")
	for _, path := range []string{hostRoot, mount} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", hostRoot)
	t.Setenv("KIKO_ENGINE_DATA_HOST_ROOT", filepath.Join(t.TempDir(), "engine-data"))
	t.Setenv("KIKO_LOCAL_CODEX_WORKSPACES_MOUNT", mount)
	workspace, first := NewID(), NewID()
	for _, session := range []string{first, NewID()} {
		relative := filepath.Join("workspaces", workspace, "sessions", session, "cx")
		for range 2 {
			got, err := prepareCodexSessionDirectories(root, workspace, session, true, true)
			want := codexSessionDirectories{work: filepath.Join(hostRoot, relative, "work"), record: filepath.Join(mount, workspace, "sessions", session, "cx")}
			if err != nil || got != want {
				t.Fatalf("Host CX directory = %+v, %v; want %+v", got, err, want)
			}
			if err := requirePrivateDir(filepath.Join(got.record, "work")); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := prepareCodexSessionDirectories(root, workspace, first, true, false)
	if err != nil || got.work != filepath.Join(hostRoot, "workspaces", workspace, "sessions", first, "cx", "work") {
		t.Fatalf("native local App Server should use the same relative path: %+v, %v", got, err)
	}
}

func TestLocalCodexReusesOnlyCWDWhenCheckoutChanges(t *testing.T) {
	engineRoot := t.TempDir()
	cwdMount := filepath.Join(t.TempDir(), "cwd-mount")
	if err := os.Mkdir(cwdMount, 0700); err != nil {
		t.Fatal(err)
	}
	cwdRoot := filepath.Join(t.TempDir(), "host-only-cwd")
	t.Setenv("KIKO_ENGINE_DATA_HOST_ROOT", engineRoot)
	t.Setenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT", cwdRoot)
	t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", cwdMount)
	workspace, session := NewID(), NewID()
	want := filepath.Join(cwdRoot, workspace, session, "work")
	for range 2 {
		checkoutRoot := filepath.Join(t.TempDir(), "checkout-state")
		recordMount := filepath.Join(t.TempDir(), "records-mount")
		if err := os.Mkdir(recordMount, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", checkoutRoot)
		t.Setenv("KIKO_LOCAL_CODEX_WORKSPACES_MOUNT", recordMount)
		got, err := prepareCodexSessionDirectories(engineRoot, workspace, session, true, true)
		if err != nil || got.work != want || got.record != filepath.Join(recordMount, workspace, "sessions", session, "cx") {
			t.Fatalf("changed checkout changed cwd or mixed session records: %+v, %v", got, err)
		}
		if _, err := os.Lstat(filepath.Join(got.record, "work")); !os.IsNotExist(err) {
			t.Fatalf("managed cwd also appeared under checkout record: %v", err)
		}
	}
	if err := requirePrivateDir(filepath.Join(cwdMount, workspace, session, "work")); err != nil {
		t.Fatal(err)
	}
	other, err := prepareCodexSessionDirectories(engineRoot, workspace, NewID(), true, true)
	if err != nil || other.work == want {
		t.Fatalf("different sessions share cwd: %+v, %v", other, err)
	}
	other, err = prepareCodexSessionDirectories(engineRoot, NewID(), session, true, true)
	if err != nil || other.work == want {
		t.Fatalf("different workspaces share cwd: %+v, %v", other, err)
	}
	if _, err := os.Lstat(cwdRoot); !os.IsNotExist(err) {
		t.Fatalf("container accessed host-only cwd path instead of its mount: %v", err)
	}
	temp := t.TempDir()
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", temp)
	builtin, err := prepareCodexSessionDirectories(engineRoot, workspace, session, false, false)
	if err != nil || builtin.work != filepath.Join(temp, session, "work") {
		t.Fatalf("built-in CX picked up the host-only cwd: %+v, %v", builtin, err)
	}
	t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", "")
	if _, err := prepareCodexSessionDirectories(engineRoot, workspace, session, true, true); err == nil {
		t.Fatal("host cwd without its mount was accepted")
	}
}

func TestLocalCodexStableCWDRejectsSymlink(t *testing.T) {
	engineRoot := t.TempDir()
	hostRoot, cwdRoot := filepath.Join(t.TempDir(), "host-data"), filepath.Join(t.TempDir(), "cwd")
	for _, path := range []string{hostRoot, cwdRoot} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", hostRoot)
	t.Setenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT", cwdRoot)
	t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", "")
	workspace, session := NewID(), NewID()
	if err := os.Symlink(t.TempDir(), filepath.Join(cwdRoot, workspace)); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareCodexSessionDirectories(engineRoot, workspace, session, true, false); err == nil {
		t.Fatal("symlinked cwd workspace was accepted")
	}
}

// Exercise the actual turn start, not just the Backend model probe. It must
// prepare the mount before reaching the host bridge, with no network I/O.
func TestCodexHostAliasesUseMountedWorkspacesAndHostBridge(t *testing.T) {
	for _, alias := range []string{"host.docker.internal", "kiko-local-codex.invalid"} {
		t.Run(alias, func(t *testing.T) {
			engineRoot := t.TempDir()
			mount := filepath.Join(t.TempDir(), "workspaces")
			if err := os.Mkdir(mount, 0700); err != nil {
				t.Fatal(err)
			}
			hostRoot := filepath.Join(t.TempDir(), "visible-only-on-host")
			t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", hostRoot)
			t.Setenv("KIKO_ENGINE_DATA_HOST_ROOT", engineRoot)
			t.Setenv("KIKO_LOCAL_CODEX_WORKSPACES_MOUNT", mount)
			t.Setenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT", "")
			t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", "")
			t.Setenv(localcodex.DirectoryEnv, "")
			t.Setenv(localcodex.ActivationEnv, "")
			t.Setenv(localcodex.AddressEnv, "ws://"+alias+":4186/")
			t.Setenv(localcodex.TokenEnv, "fixture-capability")

			// Only the inside address is configured. Reaching the missing
			// host address proves the inside route was not used.
			bridge, err := codexlab.NewMCPBridge("http://127.0.0.1:4188", "", "http://127.0.0.1:8080")
			if err != nil {
				t.Fatal(err)
			}
			work := repository.Work{WorkspaceID: NewID(), Assignment: repository.Assignment{SessionID: NewID()}}
			worker := &Worker{Root: engineRoot, CodexMCP: bridge}
			var cfg integration.HarnessConfig
			cfg.Configuration.Protocol = "codex_local"
			client, err := worker.startCodex(t.Context(), work, repository.Input{}, cfg, "", "", nil)
			if client != nil {
				_ = client.Close()
			}
			if err == nil || err.Error() != "host Codex MCP bridge is not configured" {
				t.Fatalf("wanted host route after directory preparation, got %v", err)
			}
			if err := requirePrivateDir(filepath.Join(mount, work.WorkspaceID, "sessions", work.SessionID, "cx", "work")); err != nil {
				t.Fatalf("mounted session cwd was not prepared: %v", err)
			}
			if _, err := os.Lstat(hostRoot); !os.IsNotExist(err) {
				t.Fatalf("Engine accessed the host-only directory: %v", err)
			}
		})
	}
}

func TestCodexRejectsUnsafeSessionPaths(t *testing.T) {
	t.Setenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT", "")
	t.Setenv("KIKO_LOCAL_CODEX_CWD_MOUNT", "")
	engineRoot := t.TempDir()
	hostRoot := filepath.Join(t.TempDir(), "host-data")
	mount := filepath.Join(t.TempDir(), "workspaces-mount")
	for _, path := range []string{hostRoot, mount} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", hostRoot)
	t.Setenv("KIKO_ENGINE_DATA_HOST_ROOT", engineRoot)
	t.Setenv("KIKO_LOCAL_CODEX_WORKSPACES_MOUNT", mount)

	for _, tc := range []struct {
		name, workspaces string
		local, onHost    bool
	}{
		{"builtin", filepath.Join(engineRoot, "workspaces"), false, false},
		{"localNative", filepath.Join(hostRoot, "workspaces"), true, false},
		{"localMounted", mount, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspace, session := NewID(), NewID()
			dir := filepath.Join(tc.workspaces, workspace, "sessions", session)
			if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), dir); err != nil {
				t.Fatal(err)
			}
			if _, err := prepareCodexSessionDirectories(engineRoot, workspace, session, tc.local, tc.onHost); err == nil {
				t.Fatal("symlinked Session directory was accepted")
			}
			if _, err := prepareCodexSessionDirectories(engineRoot, "../invalid", NewID(), tc.local, tc.onHost); err == nil {
				t.Fatal("invalid Workspace ID was accepted")
			}
			if _, err := prepareCodexSessionDirectories(engineRoot, workspace, "../invalid", tc.local, tc.onHost); err == nil {
				t.Fatal("invalid Session ID was accepted")
			}
		})
	}
	t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", "relative")
	if _, err := prepareCodexSessionDirectories(engineRoot, NewID(), NewID(), true, true); err == nil {
		t.Fatal("invalid host path was accepted")
	}
}

func TestCodexRecordIsPrivateAndHasNoHistoryOrCredentials(t *testing.T) {
	const nativeID = "fixture-native-thread"
	dir := t.TempDir()
	for range 2 {
		if err := writeCodexSessionRecord(dir, nativeID, "codex_local"); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "session.json")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("record was not private: %v %v", info, err)
	}
	raw, err := os.ReadFile(file)
	var values map[string]string
	if err != nil || json.Unmarshal(raw, &values) != nil || len(values) != 2 ||
		values["native_thread_id"] != nativeID || values["protocol"] != "codex_local" {
		t.Fatalf("unexpected record: %s, %v", raw, err)
	}
}

func TestCodexHostStateRootCannotOverlapEngineData(t *testing.T) {
	engine := filepath.Join(t.TempDir(), "engine")
	for _, root := range []string{engine, filepath.Join(engine, "local"), filepath.Dir(engine)} {
		if err := validateSeparateCodexRoots(engine, root); err == nil {
			t.Fatalf("overlapping Codex data root accepted: %q", root)
		}
	}
}
