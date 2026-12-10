package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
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

func TestCodexMacMountContainsOnlyWorkspaces(t *testing.T) {
	root := t.TempDir()
	hostRoot := filepath.Join(t.TempDir(), "mac-data")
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
				t.Fatalf("Mac CX directory = %+v, %v; want %+v", got, err, want)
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

func TestCodexRejectsUnsafeSessionPaths(t *testing.T) {
	root, workspace, session := t.TempDir(), NewID(), NewID()
	if err := os.MkdirAll(filepath.Dir(sessionDataDirectory(root, workspace, session)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), sessionDataDirectory(root, workspace, session)); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareCodexSessionDirectories(root, workspace, session, true, false); err == nil {
		t.Fatal("symlinked Session directory was accepted")
	}
	if _, err := prepareCodexSessionDirectories(root, "../invalid", NewID(), true, false); err == nil {
		t.Fatal("invalid Workspace ID was accepted")
	}
	if _, err := prepareCodexSessionDirectories(root, workspace, "../invalid", true, false); err == nil {
		t.Fatal("invalid Session ID was accepted")
	}
	t.Setenv("KIKO_LOCAL_CODEX_DATA_ROOT", "relative")
	if _, err := prepareCodexSessionDirectories(root, workspace, NewID(), true, true); err == nil {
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

func TestCodexMacStateRootCannotOverlapEngineData(t *testing.T) {
	engine := filepath.Join(t.TempDir(), "engine")
	for _, root := range []string{engine, filepath.Join(engine, "local"), filepath.Dir(engine)} {
		if err := validateSeparateCodexRoots(engine, root); err == nil {
			t.Fatalf("overlapping Codex data root accepted: %q", root)
		}
	}
}
