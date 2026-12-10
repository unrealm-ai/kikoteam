package repository

import (
	"encoding/json"
	"slices"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestTaskCardHandoffUsesAcceptedReceiverScope(t *testing.T) {
	for _, scenario := range []string{"defaults-change", "receiver-disabled", "sender-disabled"} {
		t.Run(scenario, func(t *testing.T) { testTaskCardHandoffAdmission(t, scenario) })
	}
}

func testTaskCardHandoffAdmission(t *testing.T, scenario string) {
	db, m, _, workspace, owner, sender, _ := managerFixture(t)
	store := m.Store.(*managerrepo.Store)
	store.SnapshotCapabilities = SnapshotCapabilities
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var model string
	check(db.QueryRow("SELECT model_profile_id FROM platform_agents WHERE id=$1", sender).Scan(&model))
	agents := &service.AgentService{Store: NewAgentStore(db)}
	receiver, err := agents.Create(ctx, workspace, owner, service.AgentCreate{Name: "Handoff receiver", ModelProfileID: model})
	check(err)
	packages := &service.PackageService{Store: NewPackageStore(db)}
	pin, err := packages.Create(ctx, workspace, owner, receiver.ID, service.PackageCreate{
		Name: "Receiver pin", WorkScope: &service.WorkScope{Mode: "allowlist", EmployeeIDs: []string{sender}},
	})
	check(err)
	unapproved, err := packages.Create(ctx, workspace, owner, receiver.ID, service.PackageCreate{
		Name: "Receiver private only", WorkScope: &service.WorkScope{Mode: "denylist", EmployeeIDs: []string{sender}},
	})
	check(err)
	oldPack, err := packages.Create(ctx, workspace, owner, sender, service.PackageCreate{Name: "Sender private pin"})
	check(err)
	conv, err := m.ResolveWebConversation(ctx, workspace, owner, sender)
	check(err)
	chat, _, err := m.CreateSession(ctx, workspace, owner, "handoff-intake", manager.CreateSession{
		ConversationID: conv.ID, Mode: "chat", Input: &struct {
			Text string `json:"text"`
		}{Text: "核对报表"},
	})
	check(err)
	source, turn := startHistoryTestTask(t, store, workspace, chat.ID, *chat.InitialInputID)
	work := manager.WorkScope{Identity: source.DelegationIdentity, InputID: source.InputID}
	raw, err := store.WorkTool(ctx, work, "create_task", manager.WorkArguments{
		RequestKey: "handoff-admitted-card", Title: "核对报表", Goal: "核对客户测试报表",
	})
	check(err)
	var card struct {
		ID string `json:"task_id"`
	}
	check(json.Unmarshal(raw.(json.RawMessage), &card))
	accepted, err := store.CardHandoffTool(ctx, manager.HumanRuntimeScope{Identity: work.Identity, InputID: work.InputID},
		"card_handoff_prepare", manager.WorkArguments{TaskID: card.ID, TargetEmployeeID: receiver.ID, Summary: "报表已就绪", OperationID: "accepted-work"})
	check(err)
	h := accepted.(map[string]string)["id"]
	reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now(),error='{"code":"awaiting_work_commit"}' WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, work.InputID)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, chat.ID)
	reviewExec(t, db, `UPDATE manager_task_card_handoffs SET state='safe',fenced_at=now() WHERE id=$1`, h)

	if scenario != "defaults-change" {
		employee := receiver.ID
		if scenario == "sender-disabled" {
			employee = sender
		}
		// A disable/re-enable cycle must still invalidate an accepted handoff:
		// a later enabled value is not evidence that its permission survived.
		reviewExec(t, db, "UPDATE platform_agents SET enabled=false WHERE id=$1", employee)
		reviewExec(t, db, "UPDATE platform_agents SET enabled=true WHERE id=$1", employee)
		check(store.ReconcileCardHandoffs(ctx))
		var blocked bool
		check(db.QueryRow("SELECT state='blocked' AND destination_session_id IS NULL FROM manager_task_card_handoffs WHERE id=$1", h).Scan(&blocked))
		if !blocked {
			t.Fatal("handoff survived a hard employee revoke before ownership transfer")
		}
		return
	}

	reviewExec(t, db, `INSERT INTO platform_work_receivers(agent_id,version,scope)
 VALUES($1,1,'{"mode":"allowlist","employee_ids":[]}'::jsonb)
 ON CONFLICT(agent_id) DO UPDATE SET scope=EXCLUDED.scope`, receiver.ID)
	disabled := false
	_, err = packages.Update(ctx, workspace, owner, receiver.ID, pin.ID, service.PackagePatch{Version: pin.Version, Enabled: &disabled})
	check(err)
	usage := &service.AgentUsageService{Store: &AgentUsageStore{DB: db}}
	for _, id := range []string{sender, receiver.ID} {
		v, err := usage.Get(ctx, workspace, owner, id)
		check(err)
		v.UsageConfig.Access = service.DefaultAgentUsage("").Access // No ordinary chat grant.
		_, err = usage.Update(ctx, workspace, owner, id, v)
		check(err)
	}
	check(store.ReconcileCardHandoffs(ctx))
	var session, input string
	var configRaw []byte
	check(db.QueryRow(`SELECT s.id,s.initial_input_id,s.configuration FROM manager_task_card_handoffs h
 JOIN manager_sessions s ON s.id=h.destination_session_id WHERE h.id=$1 AND h.state='committed'`, h).Scan(&session, &input, &configRaw))
	var cfg manager.Configuration
	check(json.Unmarshal(configRaw, &cfg))
	if cfg.Capabilities == nil || !slices.ContainsFunc(cfg.Capabilities.Packages, func(p service.CapabilityPackage) bool { return p.ID == pin.ID && p.Enabled }) ||
		slices.ContainsFunc(cfg.Capabilities.Packages, func(p service.CapabilityPackage) bool { return p.ID == oldPack.ID || p.ID == unapproved.ID }) {
		t.Fatalf("recipient did not get its pre-edit WorkScope and only its own: %+v", cfg.Capabilities)
	}
	var allowed bool
	check(db.QueryRow("SELECT manager_input_admission_allowed($1)", input).Scan(&allowed))
	if !allowed {
		t.Fatal("accepted recipient input no longer admitted")
	}
	// A second ordinary policy change, this time after ownership transfer,
	// must not remove the new employee's rights to its own card or capabilities.
	v, err := usage.Get(ctx, workspace, owner, receiver.ID)
	check(err)
	v.UsageConfig.Access.Mode = "all"
	_, err = usage.Update(ctx, workspace, owner, receiver.ID, v)
	check(err)
	right, receiverTurn := startHistoryTestTask(t, store, workspace, session, input)
	runtimeCfg, _, err := store.HarnessConfig(ctx, right.EngineID, session, right.AssignmentID, right.Generation, input)
	check(err)
	if !runtimeCfg.FrozenTaskAdmission || runtimeCfg.Configuration.Capabilities == nil ||
		!slices.ContainsFunc(runtimeCfg.Configuration.Capabilities.Packages, func(p service.CapabilityPackage) bool { return p.ID == pin.ID }) {
		t.Fatal("turn configuration did not retain the accepted receiver pins")
	}
	_, err = store.WorkTool(ctx, manager.WorkScope{Identity: right.DelegationIdentity, InputID: input},
		"finish_task", manager.WorkArguments{Result: "已完成核对"})
	check(err)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now(),result_summary='已完成核对' WHERE id=$1`, receiverTurn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, input)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, session)
	report, err := store.ReportTaskResult(ctx, manager.TaskResult{TurnID: receiverTurn})
	check(err)
	var target string
	if report.TargetInputID == nil {
		t.Fatal("ordinary usage change blocked the previously bound report", report)
	}
	check(db.QueryRow("SELECT session_id FROM manager_inputs WHERE id=$1", *report.TargetInputID).Scan(&target))
	if target != chat.ID {
		t.Fatal("handoff report did not return to the original chat", target)
	}
	// Releasing the previous employee's permissions after the commit does not
	// revoke a different employee's admitted card.
	reviewExec(t, db, "UPDATE platform_agents SET enabled=false WHERE id=$1", sender)
	check(db.QueryRow("SELECT manager_input_admission_allowed($1)", input).Scan(&allowed))
	if !allowed {
		t.Fatal("committed handoff still inherits sender's authority")
	}
	reviewExec(t, db, "UPDATE platform_agents SET enabled=false WHERE id=$1", receiver.ID)
	reviewExec(t, db, "UPDATE platform_agents SET enabled=true WHERE id=$1", receiver.ID)
	check(db.QueryRow("SELECT manager_input_admission_allowed($1)", input).Scan(&allowed))
	if allowed {
		t.Fatal("committed receiver survived its own hard revoke")
	}
}
