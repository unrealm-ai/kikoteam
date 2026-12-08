package repository

import (
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestChatSceneUsesConversationMetadata(t *testing.T) {
	db, m, store, workspace, owner, employee, group := webMessageFixture(t)
	ctx := t.Context()
	member := manager.NewID()
	insertWorkspaceAccount(t, db, member, "chat-scene-member@example.test")
	reviewExec(t, db, `UPDATE platform_accounts SET name='私聊人' WHERE id=$1`, owner)
	reviewExec(t, db, `UPDATE platform_accounts SET name='另一位发言人' WHERE id=$1`, member)
	reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role,status) VALUES($1,$2,'member','active')`, workspace, member)
	reviewExec(t, db, `INSERT INTO platform_web_group_members(group_id,workspace_id,user_id,role,status) VALUES($1,$2,$3,'member','active')`, group, workspace, member)
	reviewExec(t, db, `UPDATE platform_web_groups SET title='研发群' WHERE id=$1`, group)
	engine := manager.NewID()
	if err := store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "chat-scene", Endpoint: "http://127.0.0.1:1", Capacity: 3}); err != nil {
		t.Fatal(err)
	}
	readScene := func(session, input string) (manager.ChatScenePrompt, string, string) {
		t.Helper()
		if err := store.Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
		var assignment string
		var generation int64
		if err := db.QueryRowContext(ctx, `SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, session).Scan(&assignment, &generation); err != nil {
			t.Fatal(err)
		}
		turn := reviewStartTurn(t, db, workspace, session, input, assignment, generation)
		cfg, _, err := store.HarnessConfig(ctx, engine, session, assignment, generation, input)
		if err != nil {
			t.Fatal(err)
		}
		manager.ApplyHarnessPrompt(&cfg)
		return cfg.ChatScene, turn, cfg.Configuration.Instruction
	}
	conversation, err := m.ResolveWebConversation(ctx, workspace, owner, employee)
	if err != nil {
		t.Fatal(err)
	}
	dm, _, err := m.CreateSession(ctx, workspace, owner, "chat-scene-dm", manager.CreateSession{
		ConversationID: conversation.ID, Mode: "chat", Input: &struct {
			Text string `json:"text"`
		}{Text: "hello"},
	})
	if err != nil || dm.InitialInputID == nil {
		t.Fatal(dm, err)
	}
	direct, _, sys := readScene(dm.ID, *dm.InitialInputID)
	if direct != (manager.ChatScenePrompt{Kind: "private", Name: "私聊人"}) || !strings.Contains(sys, `正在与 "私聊人" 私聊`) {
		t.Fatal("Web direct did not use its configured counterpart")
	}

	var previous string
	for _, sender := range []string{owner, member} {
		msg, _, e := m.PostWebGroupMessage(ctx, workspace, sender, group, "chat-scene-group", manager.WebGroupPost{Text: "hello", MentionAgentIDs: []string{employee}})
		if e != nil {
			t.Fatal(e)
		}
		if e = store.ProcessWebGroupInbox(ctx); e != nil {
			t.Fatal(e)
		}
		var session, input string
		if e = db.QueryRowContext(ctx, `SELECT i.session_id,i.id FROM manager_web_group_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.message_id=$1`, msg.ID).Scan(&session, &input); e != nil {
			t.Fatal(e)
		}
		scene, turn, prompt := readScene(session, input)
		if scene != (manager.ChatScenePrompt{Kind: "group", Name: "研发群"}) || !strings.Contains(prompt, `所在群聊为 "研发群"`) {
			t.Fatal("Web group did not use its own title")
		}
		if previous != "" && previous != prompt {
			t.Fatal("change of active speaker altered the stable chat system prompt")
		}
		previous = prompt
		reviewFinishTurn(t, db, session, input, turn)
	}
}

func TestChatSceneUsesScopedChannelDisplayNames(t *testing.T) {
	db, m, store, workspace, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	reviewExec(t, db, `INSERT INTO platform_channel_directory_state(binding_id,identity_epoch,connection_generation,external_tenant_id,full_snapshot,expires_at)
 VALUES($1,1,1,'tenant',true,now()+interval '1 hour')`, binding)
	reviewExec(t, db, `INSERT INTO platform_channel_directory_users(binding_id,user_id,display_name,status,department_ids,memberships_known)
 VALUES($1,'ou_a','已知联系人','active','[]',true)`, binding)
	for _, tc := range []struct{ chatType, sender, groupName, wantKind, wantName string }{
		{"direct", "ou_a", "", "private", "已知联系人"},
		{"direct", "ou_unknown", "", "private", ""},
		{"group", "ou_a", "发布群", "group", "发布群"},
		{"group", "ou_a", "", "group", ""},
	} {
		event := manager.NewID()
		in := inboundFixture(binding, event, tc.sender)
		if tc.chatType == "group" {
			in.ChatType, in.ChatName, in.ExternalChatID, in.BotMentioned = "group", tc.groupName, "group-"+event, true
		}
		r, err := store.ReceiveChannel(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if err = store.ProcessChannelInbox(ctx, m); err != nil {
			t.Fatal(err)
		}
		var session, input string
		if err = db.QueryRowContext(ctx, `SELECT i.session_id,i.id FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, r.ID).Scan(&session, &input); err != nil {
			t.Fatal(err)
		}
		ident, turn := startHistoryTestTask(t, store, workspace, session, input)
		cfg, _, err := store.HarnessConfig(ctx, ident.EngineID, ident.SessionID, ident.AssignmentID, ident.Generation, input)
		if err != nil || cfg.ChatScene != (manager.ChatScenePrompt{Kind: tc.wantKind, Name: tc.wantName}) {
			t.Fatalf("%s ChatScene = %+v, err = %v", tc.chatType, cfg.ChatScene, err)
		}
		reviewFinishTurn(t, db, session, input, turn)
	}
}
