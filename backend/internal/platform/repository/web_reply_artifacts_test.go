package repository

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	delegationmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
)

func TestWebPrivateSeparatesSavedArtifactFromReplyAttachment(t *testing.T) {
	db, m, _, w, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	m.ProjectRoot = t.TempDir()
	store.RuntimeRoot = m.ProjectRoot
	var err error
	store.WorkAssets, err = skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.ResolveWebConversation(ctx, w, actor, agent)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := m.CreateSession(ctx, w, actor, "web-artifacts", manager.CreateSession{ConversationID: c.ID, Mode: "chat", Input: &struct {
		Text string `json:"text"`
	}{Text: "save draft on card; send video only"}})
	if err != nil {
		t.Fatal(err)
	}
	input, engine := *v.InitialInputID, manager.NewID()
	if err := store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "web-artifact-qa", Endpoint: "http://127.0.0.1:1", Capacity: 5}); err != nil {
		t.Fatal(err)
	}
	if err := store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	id := manager.DelegationIdentity{SessionID: v.ID, EngineID: engine, InputID: input}
	if err := db.QueryRow(`SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, v.ID).Scan(&id.AssignmentID, &id.Generation); err != nil {
		t.Fatal(err)
	}
	turn := reviewStartTurn(t, db, w, v.ID, input, id.AssignmentID, id.Generation)
	dir := filepath.Join(m.ProjectRoot, "workspaces", w, "projects", "conv-"+c.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"internal-draft.txt", "public-video.mp4"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("fixture "+f), 0600); err != nil {
			t.Fatal(err)
		}
	}
	work := manager.WorkScope{Identity: id, InputID: input}
	if _, err := store.WorkTool(ctx, work, "artifact_publish", manager.WorkArguments{Path: "internal-draft.txt"}); err == nil {
		t.Fatal("save_artifact_to_task_card accepted a chat save without an associated card")
	}
	if _, err := store.WorkTool(ctx, work, "create_task", manager.WorkArguments{Title: "draft", Goal: "Keep an internal draft", RequestKey: "qa"}); err != nil {
		t.Fatal(err)
	}
	var task string
	if err := db.QueryRow(`SELECT id FROM manager_tasks WHERE source_chat_session_id=$1 AND card_title='draft'`, v.ID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	saved, err := store.WorkTool(ctx, work, "artifact_publish", manager.WorkArguments{TaskID: task, Path: "internal-draft.txt"})
	if err != nil {
		t.Fatal(err)
	}
	draft := saved.(manager.Artifact)
	secret := strings.Repeat("w", 40)
	handler, err := delegationmcp.Handler(&manager.Delegation{Store: store, Secret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	token, err := manager.SignDelegation(secret, id)
	if err != nil {
		t.Fatal(err)
	}
	catalogID := id
	catalogID.InputID = ""
	grant, err := manager.SignChatToolCatalog(secret, manager.ChatToolCatalogGrant{Identity: catalogID, InputID: input, Family: manager.ChatToolCatalogDelegation, Fixed: true, TaskCards: true})
	if err != nil {
		t.Fatal(err)
	}
	send := func(body string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?profile=conversation", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Kiko-Chat-Catalog", grant)
		r.Header.Set("X-Kiko-Catalog-Input", input)
		r.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, r)
		if res.Code != http.StatusOK {
			t.Fatal(res.Code, res.Body.String())
		}
		return res.Body.String()
	}
	if list := send(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); !strings.Contains(list, `"name":"reply_with_files"`) || strings.Contains(list, `"name":"reply_attach_files"`) {
		t.Fatal("wrong Web tool catalogue", list)
	}
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"reply_with_files","arguments":{"files":[{"kind":"project_file","path":"public-video.mp4"}]}}}`
	for range 2 {
		if out := send(request); !strings.Contains(out, "queued_for_reply") {
			t.Fatal(out)
		}
	}
	if _, _, err := store.SessionArtifact(ctx, w, actor, v.ID, draft.ID); err == nil {
		t.Fatal("card-only draft was exposed through the Web chat download route")
	}
	invalid := strings.Replace(request, `{"kind":"project_file","path":"public-video.mp4"}`, `{"kind":"artifact","id":"`+manager.NewID()+`"}`, 1)
	if out := send(invalid); !strings.Contains(out, "artifact_forbidden") {
		t.Fatal(out)
	}
	var video string
	if err := db.QueryRow(`SELECT artifact_id FROM manager_web_reply_artifacts WHERE chat_turn_id=$1`, turn).Scan(&video); err != nil || video == draft.ID {
		t.Fatal(video, err)
	}
	if _, _, err := store.SessionArtifact(ctx, w, actor, v.ID, video); err == nil {
		t.Fatal("attachment leaked before its reply finished")
	}
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `WITH next AS (UPDATE manager_sessions SET last_event_seq=last_event_seq+1 WHERE id=$1 RETURNING last_event_seq)
 INSERT INTO manager_session_events(workspace_id,session_id,seq,event)
 SELECT $2,$1,last_event_seq,jsonb_build_object('type','turn.updated','turn_id',$3::text,'status','completed') FROM next`, v.ID, w, turn)
	events, _, err := store.Events(ctx, w, actor, v.ID, manager.EventFilter{Limit: 10, High: -1, Type: "turn.updated"})
	if err != nil || len(events) != 1 || !strings.Contains(string(events[0]), video) || strings.Contains(string(events[0]), draft.ID) {
		t.Fatalf("reply event must expose only the attached video: %s %v", events, err)
	}
	if _, data, err := store.SessionArtifact(ctx, w, actor, v.ID, video); err != nil || string(data) != "fixture public-video.mp4" {
		t.Fatal(string(data), err)
	}
	if _, _, err := store.SessionArtifact(ctx, w, manager.NewID(), v.ID, video); err == nil {
		t.Fatal("another user downloaded the private reply attachment")
	}
	if _, data, err := store.TaskArtifactDownload(ctx, w, actor, task, draft.ID); err != nil || string(data) != "fixture internal-draft.txt" {
		t.Fatal(string(data), err)
	}
}
