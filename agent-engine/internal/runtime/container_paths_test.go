package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

func TestContainerMountsRemainOwnerScopedAndLimited(t *testing.T) {
	t.Setenv("KIKO_CONTEXT_ROOT", t.TempDir())
	s := Sandboxes{Root: t.TempDir(), Podman: &Podman{imageID: "test-image"}}
	v := environment.Descriptor{ID: NewID(), EngineID: NewID(), WorkspaceID: NewID(), TaskSpaceID: NewID(), TaskID: NewID(), SessionID: NewID(), Generation: 1, Mode: environment.Podman}
	args, err := s.containerArgs(v)
	if err != nil {
		t.Fatal(err)
	}
	state := environment.RunnerSessionsDir(s.Root, v.WorkspaceID, v.ID)
	if !slices.Contains(args, state+":"+state+":rw,nosuid,nodev") {
		t.Fatal("Runner state mount did not use unified environment path", args)
	}
	for _, flag := range []string{"--memory=2g", "--pids-limit=256", "--tmpfs=/tmp:rw,nosuid,nodev,size=512m"} {
		if !slices.Contains(args, flag) {
			t.Fatalf("missing resource limit %s", flag)
		}
	}
	if err = os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(t.TempDir(), state); err != nil {
		t.Fatal(err)
	}
	if _, err = s.containerArgs(v); err == nil {
		t.Fatal("accepted a redirected symlink mount")
	}
}

func TestLegacyRunnerStateMigratesOneWayWithoutOverwrite(t *testing.T) {
	s := Sandboxes{Root: t.TempDir()}
	a, b, unrelated := NewID(), NewID(), NewID()
	v := environment.Descriptor{ID: NewID(), WorkspaceID: NewID(), Mode: environment.Process,
		Sessions: []environment.Session{{SessionID: a}, {SessionID: b}}}
	old := filepath.Join(s.Root, "workspaces", v.WorkspaceID, "sessions")
	next := environment.RunnerSessionsDir(s.Root, v.WorkspaceID, v.ID)
	for _, id := range []string{a, b, unrelated} {
		dir := filepath.Join(old, id, "runner")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "token"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Preserve competing state, including an empty conflicting directory.
	conflict := filepath.Join(next, b, "runner")
	if err := os.MkdirAll(conflict, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateLegacyRunnerState(v); err == nil {
		t.Fatal("overwrote a conflicting ledger")
	}
	if err := os.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.migrateLegacyRunnerState(v); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{a, b, unrelated} {
		parent := next
		if id == unrelated {
			parent = old
		}
		data, err := os.ReadFile(filepath.Join(parent, id, "runner", "token"))
		if err != nil || string(data) != id {
			t.Fatal("misplaced member state", id, err)
		}
	}
}
