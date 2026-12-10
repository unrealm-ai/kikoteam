package repository

import (
	"context"
	"database/sql"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestOrdinaryChatAdmissionFreezesEachMessageAndSteeringScope(t *testing.T) {
	db, m, s, w, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	pack := "old package"
	reads := 0
	s.SnapshotCapabilities = func(_ context.Context, _ *sql.Tx, _, _, _ string) (service.ExecutionCapabilities, error) {
		reads++
		return service.ExecutionCapabilities{ID: manager.NewID(), Packages: []service.CapabilityPackage{{Name: pack}}}, nil
	}
	receive := func(key string) (string, string, string, string) {
		t.Helper()
		box, err := s.ReceiveChannel(ctx, inboundFixture(binding, key, "same-user"))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.ProcessChannelInbox(ctx, m); err != nil {
			t.Fatal(err)
		}
		var chat, input, mode, grant string
		err = db.QueryRow(`SELECT i.session_id,i.id,i.delivery_mode,i.chat_admission_key
 FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1 AND n.status='accepted'`, box.ID).Scan(&chat, &input, &mode, &grant)
		if err != nil || len(grant) != 64 {
			t.Fatal(chat, input, mode, grant, err)
		}
		return chat, input, mode, grant
	}
	chat, first, _, originalKey := receive("first")
	engine, assignment := manager.NewID(), manager.NewID()
	reviewExec(t, db, "UPDATE manager_sessions SET engine_id=$2,assignment_id=$3,generation=1 WHERE id=$1", chat, engine, assignment)
	reviewStartTurn(t, db, w, chat, first, assignment, 1)

	sameChat, same, steer, sameKey := receive("same")
	if sameChat != chat || steer != "steer" || sameKey != originalKey || reads != 2 {
		t.Fatal(sameChat, steer, sameKey, reads)
	}

	pack = "new package"
	_, different, queued, newKey := receive("different")
	if queued != "queue" || newKey == originalKey || reads != 3 {
		t.Fatal(queued, newKey, reads)
	}
	var sameMatches, changedMatches bool
	if err := db.QueryRow("SELECT manager_chat_admission_matches($1,$2),manager_chat_admission_matches($1,$3)", first, same, different).Scan(&sameMatches, &changedMatches); err != nil || !sameMatches || changedMatches {
		t.Fatal(sameMatches, changedMatches, err)
	}

	cfg, _, err := s.HarnessConfig(ctx, engine, chat, assignment, 1, first)
	if err != nil || cfg.ChatAdmissionKey != originalKey || reads != 3 ||
		cfg.Configuration.Capabilities == nil || len(cfg.Configuration.Capabilities.Packages) != 1 ||
		cfg.Configuration.Capabilities.Packages[0].Name != "old package" {
		t.Fatal(cfg.ChatAdmissionKey, cfg.Configuration.Capabilities, reads, err)
	}

	reviewExec(t, db, `UPDATE platform_channel_bindings SET access=jsonb_set(access,'{mode}','"allowlist"'::jsonb) WHERE id=$1`, binding)
	reviewExec(t, db, `UPDATE platform_agents SET admission_epoch=admission_epoch+1 WHERE id=(SELECT agent_id FROM platform_channel_bindings WHERE id=$1)`, binding)
	var legacy, live bool
	if err = db.QueryRow("SELECT manager_input_actor_allowed($1),manager_runtime_input_actor_allowed($1)", first).Scan(&legacy, &live); err != nil || legacy || !live {
		t.Fatal("ordinary access default must not revoke accepted input", legacy, live, err)
	}
	if _, _, err = s.HarnessConfig(ctx, engine, chat, assignment, 1, first); err != nil {
		t.Fatal("accepted input was reauthorized", err)
	}
	blocked, err := s.ReceiveChannel(ctx, inboundFixture(binding, "newly-denied", "same-user"))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ProcessChannelInbox(ctx, m); err != nil {
		t.Fatal(err)
	}
	var denied bool
	if err = db.QueryRow(`SELECT input_id IS NULL AND error_code='access_denied' FROM manager_channel_inbox WHERE id=$1`, blocked.ID).Scan(&denied); err != nil || !denied || reads != 3 {
		t.Fatal(denied, reads, err)
	}

	// A background task admitted from the same actor/input must carry the
	// accepted resource ceiling, not pick up the revised package configuration.
	scope, err := s.ConversationDelegationSource(ctx, manager.DelegationIdentity{SessionID: chat, InputID: first, AssignmentID: assignment, EngineID: engine, Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	d := &manager.Delegation{Manager: m, Store: s}
	created, err := d.CallAuthorizedModel(ctx, scope, "create_session", manager.DelegationArgs{RequestKey: "admission-frozen-task", Instruction: "Inspect fixture document"})
	if err != nil {
		t.Fatal(err)
	}
	values := created.(map[string]any)
	task := values["session_id"].(string)
	taskInput := *values["input_id"].(*string)
	taskAssignment := manager.NewID()
	reviewExec(t, db, "UPDATE manager_sessions SET engine_id=$2,assignment_id=$3,generation=1 WHERE id=$1", task, engine, taskAssignment)
	reviewStartTurn(t, db, w, task, taskInput, taskAssignment, 1)
	taskCfg, _, err := s.HarnessConfig(ctx, engine, task, taskAssignment, 1, taskInput)
	if err != nil || !taskCfg.FrozenTaskAdmission || taskCfg.Configuration.Capabilities == nil ||
		len(taskCfg.Configuration.Capabilities.Packages) != 1 || taskCfg.Configuration.Capabilities.Packages[0].Name != "old package" || reads != 3 {
		t.Fatal(taskCfg.FrozenTaskAdmission, taskCfg.Configuration.Capabilities, reads, err)
	}
	reviewExec(t, db, `UPDATE platform_agents SET enabled=false WHERE id=(SELECT agent_id FROM platform_channel_bindings WHERE id=$1)`, binding)
	reviewExec(t, db, `UPDATE platform_agents SET enabled=true WHERE id=(SELECT agent_id FROM platform_channel_bindings WHERE id=$1)`, binding)
	if _, _, err = s.HarnessConfig(ctx, engine, chat, assignment, 1, first); err == nil {
		t.Fatal("explicit disable/re-enable must not revive prior accepted work")
	}
}

func TestAdmittedWebGroupInputKeepsHardMemberFence(t *testing.T) {
	db, m, s, w, actor, employee, group := webMessageFixture(t)
	s.SnapshotCapabilities = SnapshotCapabilities
	ctx := t.Context()
	msg, _, err := m.PostWebGroupMessage(ctx, w, actor, group, "admission-fence", manager.WebGroupPost{
		Text: "group test", MentionAgentIDs: []string{employee},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ProcessWebGroupInbox(ctx); err != nil {
		t.Fatal(err)
	}
	var input string
	if err = db.QueryRow("SELECT input_id FROM manager_web_group_inbox WHERE message_id=$1", msg.ID).Scan(&input); err != nil {
		t.Fatal(err)
	}
	assertLive := func(want bool) {
		t.Helper()
		var registered, got bool
		err := db.QueryRow(`SELECT chat_admission_snapshot IS NOT NULL,manager_runtime_input_admission_allowed(id)
 FROM manager_inputs WHERE id=$1`, input).Scan(&registered, &got)
		if err != nil || !registered || got != want {
			t.Fatal(registered, got, want, err)
		}
	}
	assertLive(true)
	reviewExec(t, db, "UPDATE platform_web_group_members SET status='removed',admission_epoch=admission_epoch+1 WHERE group_id=$1 AND user_id=$2", group, actor)
	assertLive(false)
	reviewExec(t, db, "UPDATE platform_web_group_members SET status='active',admission_epoch=admission_epoch+1 WHERE group_id=$1 AND user_id=$2", group, actor)
	assertLive(false)
}
