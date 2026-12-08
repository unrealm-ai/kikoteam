package repository

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	delegationmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestFeishuReplyAfterSameActorSteerKeepsToolCatalogue(t *testing.T) {
	db, m, s, w, _, _, binding := channelManagerFixture(t)
	ctx := context.Background()
	receive := func(event, user string) (string, string, string) {
		t.Helper()
		n, err := s.ReceiveChannel(ctx, inboundFixture(binding, event, user))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.ProcessChannelInbox(ctx, m); err != nil {
			t.Fatal(err)
		}
		var session, input string
		if err = db.QueryRow(`SELECT i.session_id,i.id FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, n.ID).Scan(&session, &input); err != nil {
			t.Fatal(err)
		}
		return session, input, n.ID
	}
	session, root, firstInbox := receive("root", "employee-user")
	sameSession, next, nextInbox := receive("steer", "employee-user")
	_, foreignInput, _ := receive("foreign-user", "different-user")
	if sameSession != session {
		t.Fatal("fixture did not use the same DM")
	}
	engine := manager.NewID()
	if err := s.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "steered-reply", Endpoint: "http://127.0.0.1:1", Capacity: 10}); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	identity := manager.DelegationIdentity{SessionID: session, EngineID: engine, InputID: root}
	if err := db.QueryRow(`SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, session).Scan(&identity.AssignmentID, &identity.Generation); err != nil {
		t.Fatal(err)
	}
	turn := reviewStartTurn(t, db, w, session, root, identity.AssignmentID, identity.Generation)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started', turn_id=$2, context_state='pending', delivery_mode='steer',started_at=now() WHERE id=$1`, next, turn)
	artifact := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
	 VALUES($1,$2,'video.mp4','video.mp4','video/mp4',$3,512)`, artifact, turn, strings.Repeat("a", 64))
	key := strings.Repeat("x", 40)
	token, err := manager.SignDelegation(key, identity)
	if err != nil {
		t.Fatal(err)
	}
	bare := identity
	bare.InputID = ""
	grant, err := manager.SignChatToolCatalog(key, manager.ChatToolCatalogGrant{Identity: bare, InputID: root, Family: manager.ChatToolCatalogDelegation, Fixed: true, Channel: true, TaskCards: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := delegationmcp.Handler(&manager.Delegation{Store: s, Secret: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(body, authorization string) (int, string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?profile=conversation", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+authorization)
		r.Header.Set("X-Kiko-Catalog-Input", root)
		r.Header.Set("X-Kiko-Chat-Catalog", grant)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out.Code, out.Body.String()
	}
	call := func(tool, args string) string {
		t.Helper()
		code, body := request(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`, token)
		if code != 200 {
			t.Fatal(code, body)
		}
		return body
	}
	writePiIntermediate(t, db, w, session, turn, root, "reply before steer is committed")
	reviewExec(t, db, `UPDATE manager_inputs SET context_state='committed',context_committed_at=now() WHERE id=$1`, next)
	if body := call("reply_with_files", `{"files":[{"kind":"artifact","id":"`+artifact+`"}]}`); !strings.Contains(body, `"status":"queued_for_reply"`) {
		t.Fatal(body)
	}
	writePiIntermediate(t, db, w, session, turn, next, "reply to committed steer")
	if err = s.MaterializeChannelReplies(ctx); err != nil {
		t.Fatal(err)
	}
	if body := call("task_card_todo_list", `{}`); !strings.Contains(body, "delegation_input_changed") || strings.Contains(body, "sign-in") {
		t.Fatal(body)
	}
	var immediate, attached int
	if err := db.QueryRow(`SELECT count(*) FROM manager_channel_deliveries WHERE kind LIKE 'chat_intermediate:%' AND
	  ((inbox_id=$1 AND text='reply before steer is committed') OR (inbox_id=$2 AND text='reply to committed steer'))`, firstInbox, nextInbox).Scan(&immediate); err != nil || immediate != 2 {
		t.Fatal(immediate, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM manager_artifact_selections WHERE chat_turn_id=$1 AND inbox_id=$2 AND artifact_id=$3`, turn, nextInbox, artifact).Scan(&attached); err != nil || attached != 1 {
		t.Fatal(attached, err)
	}

	// Defense in depth: the Engine won't admit a different sender as a steer.
	// Even if such an input were committed, do not adopt that identity.
	reviewExec(t, db, `UPDATE manager_inputs SET channel_principal_id=(SELECT channel_principal_id FROM manager_inputs WHERE id=$2) WHERE id=$1`, next, foreignInput)
	writePiIntermediate(t, db, w, session, turn, next, "never send for another speaker")
	if err = s.MaterializeChannelReplies(ctx); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM manager_channel_deliveries WHERE text='never send for another speaker'`).Scan(&immediate); err != nil || immediate != 0 {
		t.Fatal(immediate, err)
	}
	if body := call("reply_with_files", `{"files":[{"kind":"artifact","id":"`+artifact+`"}]}`); !strings.Contains(body, "delegation_input_changed") || strings.Contains(body, "queued_for_reply") {
		t.Fatal(body)
	}

	// A valid signature with a previous-turn anchor cannot follow the next turn.
	reviewFinishTurn(t, db, session, root, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET channel_principal_id=(SELECT channel_principal_id FROM manager_inputs WHERE id=$2) WHERE id=$1`, next, root)
	reviewStartTurn(t, db, w, session, next, identity.AssignmentID, identity.Generation)
	if body := call("reply_with_files", `{"files":[{"kind":"artifact","id":"`+artifact+`"}]}`); !strings.Contains(body, "delegation_input_changed") || strings.Contains(body, "queued_for_reply") {
		t.Fatal(body)
	}
}
