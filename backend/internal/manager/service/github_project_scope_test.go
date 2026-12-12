package service

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCurrentWorkProjectFileFollowsExecutionScope(t *testing.T) {
	s := Service{ProjectRoot: t.TempDir()}
	workspace, agent, conversation, space, task, session := NewID(), NewID(), NewID(), NewID(), NewID(), NewID()
	for _, c := range []struct {
		cfg       HarnessConfig
		directory string
	}{
		{HarnessConfig{WorkspaceID: workspace, AgentID: agent, ConversationID: conversation}, "conv-" + conversation},
		{HarnessConfig{WorkspaceID: workspace, AgentID: agent, TaskSpaceID: space, TaskID: task, SessionID: session}, "session-" + session},
	} {
		dir := filepath.Join(s.ProjectRoot, "workspaces", workspace, "projects", c.directory)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "code.bundle"), []byte(c.directory), 0600); err != nil {
			t.Fatal(err)
		}
		f, info, err := s.OpenCurrentWorkProjectFile(c.cfg, "code.bundle")
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || string(data) != c.directory || info.Size() != int64(len(data)) {
			t.Fatal("opened the wrong project file", err)
		}
		if _, _, err := s.OpenCurrentWorkProjectFile(c.cfg, "../code.bundle"); err == nil {
			t.Fatal("project escape accepted")
		}
	}
	if _, _, err := s.OpenCurrentWorkProjectFile(HarnessConfig{WorkspaceID: workspace, AgentID: agent, TaskSpaceID: space, TaskID: task, SessionID: NewID()}, "code.bundle"); err == nil {
		t.Fatal("different session unexpectedly opened the bundle")
	}
}
