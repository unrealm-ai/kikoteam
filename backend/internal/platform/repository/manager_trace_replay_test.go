package repository

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestManagerTraceReplayConversationHTTP(t *testing.T) {
	db, m, mux, w, actor, agent, cookie := managerFixture(t)
	ctx := context.Background()
	m.ProjectRoot = t.TempDir()
	conv, err := m.CreateConversation(ctx, w, actor, manager.CreateConversation{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	chat, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conv.ID, Mode: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	seedReplay(t, m.Store.(*managerrepo.Store), m.ProjectRoot, w, chat.ID, "chat fixture")
	for range 2 {
		task, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conv.ID, Mode: "task"})
		if err != nil {
			t.Fatal(err)
		}
		reviewExec(t, db, `UPDATE manager_tasks SET source_chat_session_id=$1 WHERE id=$2`, chat.ID, *task.TaskID)
	}
	req := httptest.NewRequest("GET", "/api/v1/workspaces/"+w+"/trace-replay?kind=conversation&id="+conv.ID, nil)
	req.Header.Set("Cookie", cookie)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	var out manager.Replay
	if err = json.Unmarshal(res.Body.Bytes(), &out); err != nil || res.Code != 200 || len(out.Sessions) != 3 || out.Session == nil || out.Session.ID != chat.ID || len(out.History.Entries) != 1 || out.History.Entries[0].Parts[0].Text != "chat fixture" {
		t.Fatal(res.Code, res.Body.String(), err)
	}
	task := out.Sessions[1]
	direct, err := m.ReplayTrace(ctx, w, actor, manager.ReplayQuery{Kind: "task", ID: task.TaskID})
	if err != nil || direct.Session == nil || direct.Session.ID != task.ID || direct.History.State != "missing" {
		t.Fatal(direct, err)
	}
	if _, err = m.ReplayTrace(ctx, w, actor, manager.ReplayQuery{Kind: "task", ID: task.TaskID, Session: chat.ID}); err == nil {
		t.Fatal("session outside query replayed")
	}
	if _, err = m.ReplayTrace(ctx, manager.NewID(), actor, manager.ReplayQuery{Kind: "conversation", ID: conv.ID}); err == nil {
		t.Fatal("cross-workspace conversation replayed")
	}
	other := manager.NewID()
	reviewExec(t, db, `INSERT INTO platform_accounts(id,email,name,password_hash) VALUES($1,'other-trace@example.test','Other','fixture')`, other)
	reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role,status) VALUES($1,$2,'admin','active')`, w, other)
	if _, err = m.ReplayTrace(ctx, w, other, manager.ReplayQuery{Kind: "conversation", ID: conv.ID}); err == nil {
		t.Fatal("other admin obtained private replay")
	}
}

func TestManagerTraceReplayTriggerIsolated(t *testing.T) {
	st, m, w, actor, agent, b, c := triggerFixture(t)
	ctx := context.Background()
	m.ProjectRoot = t.TempDir()
	start := func(id string, message string) string {
		t.Helper()
		receipt, err := signedTrigger(t, st, b, c, manager.TriggerCommand{Version: 1, EventID: id, Action: "create_task", Description: message})
		if err != nil {
			t.Fatal(err)
		}
		seedReplay(t, st, m.ProjectRoot, w, receipt.SessionID, message)
		return receipt.TaskID
	}
	firstTask := start("one", "first trace")
	start("two", "second trace")
	events, err := st.TriggerEvents(ctx, w, actor, agent, b.ID, time.Time{}, "", 20)
	if err != nil || len(events) != 2 {
		t.Fatal(events, err)
	}
	for _, e := range events {
		out, err := m.ReplayTrace(ctx, w, actor, manager.ReplayQuery{Kind: "trigger", ID: e.ID})
		expected := map[string]string{"one": "first trace", "two": "second trace"}[e.EventID]
		if err != nil || len(out.Sessions) != 1 || len(out.History.Entries) != 1 || out.History.Entries[0].Parts[0].Text != expected {
			t.Fatal(out, err)
		}
	}
	if _, err = signedTrigger(t, st, b, c, manager.TriggerCommand{Version: 1, EventID: "append", TaskID: firstTask, Action: "supplement_task", Description: "follow up"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.EventID != "one" {
			continue
		}
		out, err := m.ReplayTrace(ctx, w, actor, manager.ReplayQuery{Kind: "trigger", ID: e.ID})
		if err != nil || out.History.State != "ambiguous" || len(out.History.Entries) != 0 {
			t.Fatal(out, err)
		}
	}
}

func seedReplay(t *testing.T, st *managerrepo.Store, root, workspace, session, message string) {
	t.Helper()
	native := manager.NewID()
	dir := filepath.Join(root, "workspaces", workspace, "sessions", session, "pi")
	file := filepath.Join(dir, "sessions", strings.Repeat("c", 32)+".jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	mapping, err := json.Marshal(map[string]string{"id": native, "nativeId": native, "sessionFile": file})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "session.json"), mapping, 0600); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"session","id":"` + native + `"}` + "\n" + `{"type":"message","id":"1","message":{"role":"user","content":"` + message + `"}}` + "\n"
	if err = os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	reviewExec(t, st.DB, `UPDATE manager_sessions SET native_session_id=$1 WHERE id=$2`, native, session)
}
