package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	xhs "github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

type xhsDispatchFixture struct {
	next    manager.XiaohongshuDispatch
	claimed bool
}

func (s *xhsDispatchFixture) ProposeXiaohongshu(_ context.Context, _ manager.HumanRuntimeScope, binding, action, review string, payload json.RawMessage) (manager.XiaohongshuProposal, error) {
	s.next = manager.XiaohongshuDispatch{XiaohongshuProposal: manager.XiaohongshuProposal{ID: manager.NewID(), Review: review, Status: "proposed"}, BindingID: binding, Action: action, Payload: payload}
	return s.next.XiaohongshuProposal, nil
}
func (s *xhsDispatchFixture) ClaimXiaohongshu(_ context.Context, _ manager.HumanRuntimeScope, id, action string, allowed []string) (manager.XiaohongshuDispatch, bool, error) {
	if id != s.next.ID || action != s.next.Action || len(allowed) != 1 || allowed[0] != s.next.BindingID {
		return manager.XiaohongshuDispatch{}, false, errors.New("not approved")
	}
	if s.claimed {
		return s.next, false, nil
	}
	s.claimed = true
	s.next.Status = "sending"
	return s.next, true, nil
}
func (s *xhsDispatchFixture) FinishXiaohongshu(_ context.Context, _ string, success bool) error {
	s.next.Status = "unknown"
	if success {
		s.next.Status = "succeeded"
	}
	return nil
}

type xhsWriteFixture struct {
	sends       int
	wantBinding string
	got         xhs.Write
	media       []byte
	err         error
}

type xhsActionWake struct {
	ready    bool
	requests int
}

func (w *xhsActionWake) Ready(context.Context) bool { return w.ready }
func (w *xhsActionWake) Request() error             { w.requests++; return nil }

func TestXiaohongshuColdStartDoesNotConsumeApprovedProposal(t *testing.T) {
	store := &xhsDispatchFixture{}
	id := manager.NewID()
	writer, wake := &xhsWriteFixture{wantBinding: id}, &xhsActionWake{}
	op := xiaohongshuOperation{store: store, server: &Server{XiaohongshuRuntime: writer, XiaohongshuWake: wake},
		accounts: []platform.XiaohongshuBinding{{ID: id, AccountID: "test-account"}}}
	preview, err := op.comment(t.Context(), xiaohongshuCommentInput{Text: "test", NoteURL: "https://www.xiaohongshu.com/explore/123456789012345678901234?xsec_token=fixture"})
	if err != nil || wake.requests != 1 || writer.sends != 0 {
		t.Fatalf("proposal should request startup, not send: %v", err)
	}
	input := xiaohongshuCommentInput{Proposal: preview.ID}
	var failure *manager.Error
	if _, err = op.comment(t.Context(), input); !errors.As(err, &failure) || failure.Code != "xiaohongshu_starting" || store.claimed || writer.sends != 0 {
		t.Fatalf("cold start consumed or sent the approved proposal: %v", err)
	}
	wake.ready = true
	for range 2 {
		if result, err := op.comment(t.Context(), input); err != nil || result.Status != "succeeded" {
			t.Fatalf("ready dispatch or receipt failed: %+v %v", result, err)
		}
	}
	if writer.sends != 1 {
		t.Fatal("proposal was sent more than once")
	}
}

func (s *xhsWriteFixture) Write(_ context.Context, id string, p xhs.Write) error {
	s.sends++
	s.got = p
	if p.Publish != nil {
		for _, item := range p.Publish.Media {
			b, err := io.ReadAll(item.Reader)
			if err != nil {
				return err
			}
			s.media = append(s.media, b...)
		}
	}
	if id != s.wantBinding {
		return errors.New("wrong binding")
	}
	return s.err
}

func TestXiaohongshuProposalAndNoAutomaticRetry(t *testing.T) {
	store := &xhsDispatchFixture{}
	id := manager.NewID()
	writer := &xhsWriteFixture{wantBinding: id, err: errors.New("unknown wire outcome")}
	op := xiaohongshuOperation{store: store, server: &Server{XiaohongshuRuntime: writer}, config: manager.HarnessConfig{},
		accounts: []platform.XiaohongshuBinding{{ID: id, AccountID: "stable-user-id", AccountName: "测试号"}}}
	src := xiaohongshuCommentInput{Text: "示例评论", NoteURL: "https://www.xiaohongshu.com/explore/123456789012345678901234?xsec_token=private-token"}
	out, err := op.comment(t.Context(), src)
	if err != nil || out.Status != "proposed" || writer.sends != 0 || !strings.Contains(out.Review, src.Text) || strings.Contains(out.Review, "private-token") {
		t.Fatalf("unreviewed send or token leak: %#v %v", out, err)
	}
	attempt := xiaohongshuCommentInput{Proposal: out.ID}
	outcome, err := op.comment(t.Context(), attempt)
	if err != nil || outcome.Status != "unknown" || writer.sends != 1 || writer.got.AccountID != "stable-user-id" ||
		writer.got.Comment == nil || writer.got.Comment.Content != src.Text || writer.got.Comment.Token != "private-token" {
		t.Fatalf("unexpected private dispatch: %v %v", outcome, err)
	}
	outcome, err = op.comment(t.Context(), attempt)
	if err != nil || outcome.Status != "unknown" || writer.sends != 1 {
		t.Fatal("a claimed write was retried")
	}
}

func TestXiaohongshuApprovedImageCannotChange(t *testing.T) {
	store := &xhsDispatchFixture{}
	id, w, c := manager.NewID(), manager.NewID(), manager.NewID()
	writer := &xhsWriteFixture{wantBinding: id}
	root := t.TempDir()
	dir := filepath.Join(root, "workspaces", w, "projects", "conv-"+c)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	makeImage := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "cover.png"), append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, s...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeImage("first")
	op := xiaohongshuOperation{store: store, server: &Server{XiaohongshuRuntime: writer, Service: &manager.Service{ProjectRoot: root}},
		config:   manager.HarnessConfig{HumanTools: true, WorkspaceID: w, ConversationID: c},
		accounts: []platform.XiaohongshuBinding{{ID: id, AccountID: "account", AccountName: "测试号"}}}
	out, err := op.publish(t.Context(), xiaohongshuPublishInput{Title: "标题", Content: "正文", Paths: []string{"cover.png"}})
	if err != nil || out.Status != "proposed" || writer.sends != 0 || !strings.Contains(out.Review, "cover.png") {
		t.Fatalf("%#v %v", out, err)
	}
	makeImage("tampered")
	outcome, err := op.publish(t.Context(), xiaohongshuPublishInput{Proposal: out.ID})
	if err != nil || outcome.Status != "unknown" || writer.sends != 0 {
		t.Fatalf("changed media was sent: %#v %v", outcome, err)
	}
}

func TestXiaohongshuOnlyAuthorizedTaskBindings(t *testing.T) {
	a, b := manager.NewID(), manager.NewID()
	packs := []platform.CapabilityPackage{{XiaohongshuBindingIDs: []string{a, "invalid"}}, {XiaohongshuBindingIDs: []string{b, a}}}
	if got := xiaohongshuBindingIDs(packs); len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatal(got)
	}
	cfg := manager.HarnessConfig{Mode: "task"}
	cfg.Configuration.Capabilities = &platform.ExecutionCapabilities{Packages: packs}
	if !xiaohongshuExecution(cfg) {
		t.Fatal("task not admitted")
	}
	cfg.Mode, cfg.ChatExecution = "chat", true
	if !xiaohongshuExecution(cfg) {
		t.Fatal("authorized ordinary chat not admitted")
	}
	for _, cfg := range []manager.HarnessConfig{{Mode: "chat"}, {Mode: "task", ReportOnly: true}, {Mode: "task", ConfirmationOnly: true}} {
		cfg.Configuration.Capabilities = &platform.ExecutionCapabilities{Packages: packs}
		if xiaohongshuExecution(cfg) {
			t.Fatalf("out-of-scope task mode %#v", cfg)
		}
	}
}

func TestXiaohongshuPublishNoteVideoProposal(t *testing.T) {
	id, w, c := manager.NewID(), manager.NewID(), manager.NewID()
	store := &xhsDispatchFixture{}
	writer := &xhsWriteFixture{wantBinding: id}
	root := t.TempDir()
	dir := filepath.Join(root, "workspaces", w, "projects", "conv-"+c)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "clip.mp4")
	mp4 := []byte{0, 0, 0, 20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0, 'm', 'p', '4', '2'}
	if err := os.WriteFile(path, mp4, 0600); err != nil {
		t.Fatal(err)
	}
	op := xiaohongshuOperation{store: store, server: &Server{XiaohongshuRuntime: writer, Service: &manager.Service{ProjectRoot: root}},
		config:   manager.HarnessConfig{WorkspaceID: w, ConversationID: c},
		accounts: []platform.XiaohongshuBinding{{ID: id, AccountID: "account", AccountName: "测试号"}}}
	for _, bad := range []xiaohongshuPublishInput{
		{Title: "标题", Content: "正文", VideoPath: "clip.mp4", Paths: []string{"cover.png"}},
		{Title: "标题", Content: "正文", VideoPath: "https://example.test/clip.mp4"},
		{Title: "标题", Content: "正文"},
	} {
		if _, err := op.publish(t.Context(), bad); err == nil {
			t.Fatal("invalid video input was accepted")
		}
	}
	input := xiaohongshuPublishInput{Title: "标题", Content: "正文", VideoPath: "clip.mp4"}
	proposed, err := op.publish(t.Context(), input)
	if err != nil || proposed.Status != "proposed" || writer.sends != 0 || !strings.Contains(proposed.Review, "公开发布视频") {
		t.Fatalf("unexpected proposal: %#v %v", proposed, err)
	}
	if _, err := op.publish(t.Context(), xiaohongshuPublishInput{Proposal: proposed.ID, VideoPath: "clip.mp4"}); err == nil {
		t.Fatal("submission accepted replacement input")
	}
	for range 2 {
		out, err := op.publish(t.Context(), xiaohongshuPublishInput{Proposal: proposed.ID})
		if err != nil || out.Status != "succeeded" {
			t.Fatalf("unexpected submission: %#v %v", out, err)
		}
	}
	if writer.sends != 1 || writer.got.Publish == nil || len(writer.got.Publish.Media) != 1 || writer.got.Publish.Media[0].Extension != ".mp4" || string(writer.media) != string(mp4) {
		t.Fatal("video was not dispatched exactly once")
	}
	store.claimed = false
	proposed, err = op.publish(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(mp4, 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := op.publish(t.Context(), xiaohongshuPublishInput{Proposal: proposed.ID}); err != nil || writer.sends != 1 {
		t.Fatal("changed video was dispatched")
	}
}
