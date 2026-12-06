package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type draftWriterFixture struct{ calls int }

func (*draftWriterFixture) Probe(context.Context, platform.Plugin, string) ([]platform.MCPTool, error) {
	return nil, nil
}
func (w *draftWriterFixture) CreateWechatDraft(_ context.Context, _ platform.RuntimePlugin, _ platform.WechatDraftInput, images []platform.WechatDraftImage) (platform.WechatDraftResult, error) {
	w.calls++
	if len(images) != 1 || images[0].Name != "image.png" {
		return platform.WechatDraftResult{}, platform.Fail("unexpected_image", 400, "unexpected image")
	}
	return platform.WechatDraftResult{Status: "draft_created", MediaID: "fixture-draft"}, nil
}
func TestWechatDraftProjectMediaAndToolBoundary(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "workspaces", "workspace", "projects", "conv-conversation")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "cover.png"), []byte("\x89PNG\r\n\x1a\nfixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(project, "cover.png"), filepath.Join(project, "linked.png")); err != nil {
		t.Fatal(err)
	}
	w := &draftWriterFixture{}
	s := &Server{Service: &manager.Service{ProjectRoot: root}, Runtime: &platform.RuntimeService{Plugins: &platform.PluginService{Probe: w}}}
	for _, mode := range []string{"chat", "task"} {
		cfg := manager.HarnessConfig{ConversationID: "conversation", WorkspaceID: "workspace", Mode: mode, ChatExecution: mode == "chat"}
		for _, c := range []struct {
			name, args string
			valid      bool
		}{
			{"publish", `{"title":"文章","body":"正文","cover_path":"cover.png"}`, false},
			{platform.WechatDraftTool, `{"title":"文章","body":"正文","cover_path":"cover.png","app_id":"forbidden"}`, false},
			{platform.WechatDraftTool, `{"title":"文章","body":"正文","cover_path":"linked.png"}`, false},
			{platform.WechatDraftTool, `{"title":"文章","body":"正文","cover_path":"https://invalid.test/image.png"}`, false},
			{platform.WechatDraftTool, `{"title":"文章","body":"正文","cover_path":"cover.png"}`, true},
		} {
			out, err := s.callWechatDraft(t.Context(), cfg, platform.RuntimePlugin{}, c.name, json.RawMessage(c.args))
			if err != nil || strings.Contains(string(out), "fixture-draft") != c.valid {
				t.Fatalf("mode %s: %s %v", mode, out, err)
			}
		}
	}
	if w.calls != 2 {
		t.Fatalf("got %d draft calls", w.calls)
	}
}
