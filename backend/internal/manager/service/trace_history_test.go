package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const replayHeader = `{"type":"session","id":"native"}` + "\n"

func TestReplayHistoryProjectsRedactedContent(t *testing.T) {
	input := replayHeader + strings.Join([]string{
		`{"type":"message","id":"1","message":{"role":"system","sections":{"base":"configured instructions"}}}`,
		`{"type":"message","id":"2","message":{"role":"user","content":[{"type":"text","text":"please check"},{"type":"image","data":"never-return-image"}]}}`,
		`{"type":"message","id":"3","message":{"role":"assistant","content":[{"type":"thinking","thinking":"never-return-thinking"},{"type":"toolCall","id":"call","name":"lookup","arguments":{"password":"never-return-password","id":"order-7"}},{"type":"toolCall","id":"private-call","name":"mcp__human_confirmation__ask_human","arguments":{"goal":"never-return-approval"}}]}}`,
		`{"type":"message","id":"4","message":{"role":"toolResult","toolName":"lookup","toolCallId":"call","isError":true,"content":[{"type":"text","text":"token available as bearer never-return-bearer"}],"details":{"credential":"never-return-details"}}}`,
		`{"type":"message","id":"5","message":{"role":"toolResult","toolName":"mcp__human_confirmation__ask_human","toolCallId":"private-call","content":[{"type":"text","text":"never-return-approval-result"}]}}`,
		`{"type":"compaction","id":"6","summary":"context summary"}`,
		`{"type":"message","id":"7","message":{"role":"assistant","content":[{"type":"text","text":"half-written"}]}}`,
	}, "\n")
	page, err := readReplayPage(context.Background(), strings.NewReader(input), int64(len(input)), "native", 0)
	if err != nil || len(page.Entries) != 6 || page.NextOffset != 0 {
		t.Fatalf("unexpected page: %+v, %v", page, err)
	}
	calls, toolResult := page.Entries[2].Parts, page.Entries[3].Parts
	if calls[0].CallID != toolResult[0].CallID || !toolResult[0].Error || !strings.Contains(calls[0].Arguments, "order-7") {
		t.Fatal("tool metadata lost", calls, toolResult)
	}
	raw, err := json.Marshal(page)
	if err != nil || strings.Contains(string(raw), "never-return") || strings.Contains(string(raw), "half-written") || !strings.Contains(string(raw), "configured instructions") {
		t.Fatal(string(raw), err)
	}
}

func TestReplayHistoryPaginationAndNativeIdentity(t *testing.T) {
	line := `{"type":"message","id":"entry","message":{"role":"assistant","content":[{"type":"text","text":"safe"}]}}` + "\n"
	content := replayHeader + strings.Repeat(line, 16)
	run := func(native string, offset int64) (ReplayHistory, error) {
		return readReplayPage(context.Background(), strings.NewReader(content), int64(len(content)), native, offset)
	}
	first, err := run("native", 0)
	if err != nil || len(first.Entries) != 12 || first.NextOffset != int64(len(replayHeader)+12*len(line)) {
		t.Fatal(first, err)
	}
	next, err := run("native", first.NextOffset)
	if err != nil || len(next.Entries) != 4 || next.NextOffset != 0 {
		t.Fatal(next, err)
	}
	if _, err = run("native", first.NextOffset-1); err == nil {
		t.Fatal("offset inside a record accepted")
	}
	if _, err = run("different", 0); err == nil {
		t.Fatal("native identity mismatch accepted")
	}
}

func TestReplayHistoryRejectsLinksAndForeignMappings(t *testing.T) {
	root := t.TempDir()
	workspace, session := NewID(), ReplaySession{ID: NewID(), NativeID: "bound"}
	base := filepath.Join(root, "workspaces", workspace, "sessions", session.ID, "pi")
	dir := filepath.Join(base, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "elsewhere")
	filename := filepath.Join(dir, strings.Repeat("a", 32)+".jsonl")
	if err := os.WriteFile(target, []byte(replayHeader), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filename); err != nil {
		t.Fatal(err)
	}
	putMapping := func(path string) {
		t.Helper()
		b, err := json.Marshal(map[string]string{"id": "bound", "nativeId": "native", "sessionFile": path})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(base, "session.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{filename, target} {
		putMapping(path)
		if _, err := readReplay(context.Background(), root, workspace, session, 0); err == nil {
			t.Fatal("unsafe history was accepted")
		}
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	putMapping(filename)
	page, err := readReplay(context.Background(), root, workspace, session, 0)
	if err != nil || page.State != "missing" {
		t.Fatal(page, err)
	}
}
