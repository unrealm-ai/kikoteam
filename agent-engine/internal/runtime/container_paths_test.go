package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

func TestContainerMountsRemainOwnerScopedOnRestore(t *testing.T) {
	t.Setenv("KIKO_CONTEXT_ROOT", t.TempDir())
	s := Sandboxes{Root: t.TempDir(), Podman: &Podman{imageID: "test-image"}}
	v := environment.Descriptor{ID: NewID(), EngineID: NewID(), WorkspaceID: NewID(), TaskSpaceID: NewID(), TaskID: NewID(), SessionID: NewID(), Generation: 1, Mode: environment.Podman}
	args, err := s.containerArgs(v)
	if err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(s.Root, "workspaces", v.WorkspaceID)
	state := filepath.Join(w, "environments", v.ID, "sessions")
	if !slices.Contains(args, state+":"+filepath.Join(w, "sessions")+":rw,nosuid,nodev") {
		t.Fatal("Runner state mount includes unrelated Sessions")
	}
	v.Generation++
	v.Restore = true
	if _, err = s.containerArgs(v); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if _, err = s.containerArgs(v); err == nil {
		t.Fatal("restored with a missing state directory")
	}
	if err = os.Symlink(t.TempDir(), state); err != nil {
		t.Fatal(err)
	}
	if _, err = s.containerArgs(v); err == nil {
		t.Fatal("accepted a redirected mount")
	}
}

func TestRunnerStateSwitchResumesPartialMove(t *testing.T) {
	s := Sandboxes{Root: t.TempDir()}
	a, b, unrelated := NewID(), NewID(), NewID()
	v := environment.Descriptor{ID: NewID(), WorkspaceID: NewID(), Mode: environment.Podman,
		Sessions: []environment.Session{{SessionID: a}, {SessionID: b}}}
	w := filepath.Join(s.Root, "workspaces", v.WorkspaceID)
	old, next := filepath.Join(w, "sessions"), scopedSessions(w, v.ID)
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
	if err := s.prepareRunnerState(v); err == nil {
		t.Fatal("overwrote a conflicting ledger")
	}
	if err := os.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.prepareRunnerState(v); err != nil {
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
