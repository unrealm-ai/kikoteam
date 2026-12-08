package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	delegationmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestImmediateChatReplyBeforeFinalDelivery(t *testing.T) {
	for _, surface := range []string{"feishu_private", "web_private", "web_group"} {
		t.Run(surface, func(t *testing.T) {
			ctx := context.Background()
			var db *sql.DB
			var m *manager.Service
			var store *managerrepo.Store
			var w, actor, agent, session, input, group, binding, inbox string
			switch surface {
			case "feishu_private":
				db, m, store, w, _, agent, binding = channelManagerFixture(t)
				evt := inboundFixture(binding, "immediate-source", "sender")
				got, e := store.ReceiveChannel(ctx, evt)
				if e != nil {
					t.Fatal(e)
				}
				inbox = got.ID
				if e = store.ProcessChannelInbox(ctx, m); e != nil {
					t.Fatal(e)
				}
				if e = db.QueryRow(`SELECT i.session_id,i.id,i.channel_principal_id FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, inbox).Scan(&session, &input, &actor); e != nil {
					t.Fatal(e)
				}
			case "web_private":
				db, m, _, w, actor, agent, _ = managerFixture(t)
				store = m.Store.(*managerrepo.Store)
				c, e := m.ResolveWebConversation(ctx, w, actor, agent)
				if e != nil {
					t.Fatal(e)
				}
				v, _, e := m.CreateSession(ctx, w, actor, "immediate-source", manager.CreateSession{ConversationID: c.ID, Mode: "chat", Input: &struct {
					Text string `json:"text"`
				}{Text: "source"}})
				if e != nil {
					t.Fatal(e)
				}
				session = v.ID
				input = *v.InitialInputID
			case "web_group":
				db, m, store, w, actor, agent, group = webMessageFixture(t)
				msg, _, e := m.PostWebGroupMessage(ctx, w, actor, group, "immediate-source", manager.WebGroupPost{Text: "source", MentionAgentIDs: []string{agent}})
				if e != nil {
					t.Fatal(e)
				}
				if e = store.ProcessWebGroupInbox(ctx); e != nil {
					t.Fatal(e)
				}
				if e = db.QueryRow(`SELECT i.session_id,i.id FROM manager_web_group_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.message_id=$1`, msg.ID).Scan(&session, &input); e != nil {
					t.Fatal(e)
				}
			}
			engine := manager.NewID()
			if e := store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "reply-now-test", Endpoint: "http://127.0.0.1:1", Capacity: 10}); e != nil {
				t.Fatal(e)
			}
			if e := store.Dispatch(ctx); e != nil {
				t.Fatal(e)
			}
			identity := manager.DelegationIdentity{SessionID: session, EngineID: engine, InputID: input}
			if e := db.QueryRow(`SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, session).Scan(&identity.AssignmentID, &identity.Generation); e != nil {
				t.Fatal(e)
			}
			turn := reviewStartTurn(t, db, w, session, input, identity.AssignmentID, identity.Generation)
			key := strings.Repeat("f", 40)
			h, err := delegationmcp.Handler(&manager.Delegation{Store: store, Secret: key}, nil)
			if err != nil {
				t.Fatal(err)
			}
			bearer, err := manager.SignDelegation(key, identity)
			if err != nil {
				t.Fatal(err)
			}
			shape := identity
			shape.InputID = ""
			grant, err := manager.SignChatToolCatalog(key, manager.ChatToolCatalogGrant{Identity: shape, InputID: input, Family: manager.ChatToolCatalogDelegation, Channel: surface == "feishu_private", Group: surface == "web_group", Fixed: true})
			if err != nil {
				t.Fatal(err)
			}
			run := func(body, auth string) (int, string) {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?profile=conversation", strings.NewReader(body))
				r.Header.Set("Accept", "application/json, text/event-stream")
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-Kiko-Chat-Catalog", grant)
				r.Header.Set("X-Kiko-Catalog-Input", input)
				if auth != "" {
					r.Header.Set("Authorization", "Bearer "+auth)
				}
				out := httptest.NewRecorder()
				h.ServeHTTP(out, r)
				return out.Code, out.Body.String()
			}
			call := func(args string) (int, string) {
				return run(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"reply_now","arguments":`+args+`}}`, bearer)
			}
			if code, body := run(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, ""); code != 200 || !strings.Contains(body, `"name":"reply_now"`) {
				t.Fatal(code, body)
			}
			if _, body := call(`{"text":"early","recipient":"forged"}`); !strings.Contains(body, `"error"`) && !strings.Contains(body, `"isError":true`) {
				t.Fatal("accepted target", body)
			}
			early := `{"text":"quick answer only"}`
			parse := func() manager.ImmediateReplyReceipt {
				t.Helper()
				code, raw := call(early)
				var v struct {
					Result struct {
						Structured manager.ImmediateReplyReceipt `json:"structuredContent"`
					}
				}
				if e := json.Unmarshal([]byte(raw), &v); e != nil || code != 200 || !manager.ValidID(v.Result.Structured.MessageID) {
					t.Fatal(code, raw, e)
				}
				return v.Result.Structured
			}
			first := parse()
			if second := parse(); second != first {
				t.Fatal("duplicate response", second, first)
			}
			if _, raw := call(`{"text":"different"}`); !strings.Contains(raw, "reply_now_already_used") {
				t.Fatal(raw)
			}
			var running string
			if e := db.QueryRow(`SELECT status FROM manager_turns WHERE id=$1`, turn).Scan(&running); e != nil || running != "running" {
				t.Fatal(running, e)
			}
			count := func(q string, args ...any) int {
				t.Helper()
				var n int
				if e := db.QueryRow(q, args...).Scan(&n); e != nil {
					t.Fatal(e)
				}
				return n
			}
			switch surface {
			case "feishu_private":
				if first.Status != "queued" {
					t.Fatal(first)
				}
				if e := store.MaterializeChannelReplies(ctx); e != nil {
					t.Fatal(e)
				}
				rows, e := store.ClaimChannelDeliveries(ctx, 5, true)
				if e != nil || len(rows) != 1 || rows[0].ID != first.MessageID || rows[0].ReplyToMessageID != "immediate-source" {
					t.Fatal(rows, e)
				}
				v, e := store.AuthorizeChannelDelivery(ctx, rows[0].ID, rows[0].LeaseToken)
				if e != nil || !v.Allowed || v.Text != "quick answer only" {
					t.Fatal(v, e)
				}
			case "web_private":
				if first.Status != "published" || count(`SELECT count(*) FROM manager_session_events WHERE session_id=$1 AND event->>'message_id'=$2 AND event->'content'->0->>'text'='quick answer only'`, session, first.MessageID) != 1 {
					t.Fatal(first)
				}
			case "web_group":
				if first.Status != "published" || count(`SELECT count(*) FROM manager_web_group_messages WHERE id=$1 AND group_id=$2 AND text='quick answer only' AND origin_input_id IS NULL`, first.MessageID, group) != 1 {
					t.Fatal(first)
				}
			}
			reviewExec(t, db, `WITH next AS (UPDATE manager_sessions SET last_event_seq=last_event_seq+1 WHERE id=$1 RETURNING last_event_seq)
 INSERT INTO manager_session_events(workspace_id,session_id,seq,event)
 SELECT $2,$1,last_event_seq,jsonb_build_object('type','agent.message','turn_id',$3::text,'input_id',$4::text,'content',jsonb_build_array(jsonb_build_object('type','text','text','final result only'))) FROM next`, session, w, turn, input)
			reviewFinishTurn(t, db, session, input, turn)
			switch surface {
			case "feishu_private":
				if e := store.MaterializeChannelReplies(ctx); e != nil {
					t.Fatal(e)
				}
				if count(`SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1 AND ((kind='reply_now' AND text='quick answer only') OR (kind='reply' AND text='final result only'))`, inbox) != 2 {
					t.Fatal("final reply not independent")
				}
			case "web_private":
				if count(`SELECT count(*) FROM manager_session_events WHERE session_id=$1 AND event->>'turn_id'=$2 AND event->>'type'='agent.message'`, session, turn) != 2 {
					t.Fatal("two replies not visible")
				}
			case "web_group":
				if e := store.MaterializeWebGroupReplies(ctx); e != nil {
					t.Fatal(e)
				}
				if count(`SELECT count(*) FROM manager_web_group_messages WHERE group_id=$1 AND (id=$2 OR (origin_input_id=$3 AND text='final result only'))`, group, first.MessageID, input) != 2 {
					t.Fatal("final group reply not independent")
				}
			}
			if code, raw := call(early); code == 200 && !strings.Contains(raw, `"isError":true`) {
				t.Fatal("late execution authorized", raw)
			}
		})
	}
}
