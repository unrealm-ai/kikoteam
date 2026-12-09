package repository

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestManagedBashCompletionAdmissionAndFencing(t *testing.T) {
	db, m, _, w, owner, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	chat, err := m.ResolveWebConversation(ctx, w, owner, agent)
	check(err)
	s, _, err := m.CreateSession(ctx, w, owner, "bash-origin", manager.CreateSession{ConversationID: chat.ID, Mode: "chat", Input: &struct {
		Text string `json:"text"`
	}{Text: "渲染短片"}})
	check(err)
	runtime, turn := startHistoryTestTask(t, store, w, s.ID, *s.InitialInputID)
	const zero = 0
	code := zero
	completion := manager.ProcessCompletion{ProcessID: manager.NewID(), OriginTurnID: turn, Outcome: "succeeded", ExitCode: &code}
	batch := manager.ProcessCompletionBatch{EngineID: runtime.EngineID, AssignmentID: runtime.AssignmentID, Generation: runtime.Generation, Completions: []manager.ProcessCompletion{completion}}
	accept := func(expected ...string) {
		t.Helper()
		acked, err := store.AcceptProcessCompletions(ctx, s.ID, batch)
		check(err)
		if !slices.Equal(acked, expected) {
			t.Fatalf("acked %v, want %v", acked, expected)
		}
	}
	deferDue := func(processID string) {
		t.Helper()
		reviewExec(t, db, `UPDATE manager_process_completions SET next_attempt_at=now() WHERE session_id=$1 AND process_id=$2 AND next_attempt_at IS NOT NULL`, s.ID, processID)
		check(store.ReconcileProcessCompletions(ctx))
	}
	assertPending := func(want bool) {
		t.Helper()
		var pending, woke bool
		check(db.QueryRowContext(ctx, `SELECT p.next_attempt_at IS NOT NULL,EXISTS(
 SELECT FROM manager_inputs i WHERE (i.session_id,i.process_completion_id)=(p.session_id,p.process_id))
 FROM manager_process_completions p WHERE p.session_id=$1 AND p.process_id=$2`, s.ID, completion.ProcessID).Scan(&pending, &woke))
		if pending != want || woke {
			t.Fatalf("receipt pending=%v, woke=%v; want pending=%v and no wake", pending, woke, want)
		}
	}
	accept(completion.ProcessID) // Running turn does not delay receipt.
	check(store.ReconcileProcessCompletions(ctx))
	assertPending(true) // But cannot enqueue into the current running turn.
	stale := batch
	stale.Generation++
	_, err = store.AcceptProcessCompletions(ctx, s.ID, stale)
	var app *manager.Error
	if !errors.As(err, &app) || app.Status != 409 {
		t.Fatalf("stale submission: %v", err)
	}
	invalid := batch
	invalid.Completions = []manager.ProcessCompletion{{ProcessID: completion.ProcessID, OriginTurnID: turn, Outcome: "external text is not a receipt"}}
	_, err = store.AcceptProcessCompletions(ctx, s.ID, invalid)
	if !errors.As(err, &app) || app.Status != 400 {
		t.Fatalf("invalid receipt: %v", err)
	}

	v, err := store.WorkTool(ctx, manager.WorkScope{Identity: runtime.DelegationIdentity, InputID: *s.InitialInputID}, "create_task", manager.WorkArguments{Title: "短片", Goal: "生成已授权的短片", RequestKey: "bash-card"})
	check(err)
	var card struct {
		ID string `json:"task_id"`
	}
	check(json.Unmarshal(v.(json.RawMessage), &card))
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,last_turn_no=1 WHERE id=$1`, s.ID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, *s.InitialInputID)
	human := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_human_requests(id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,question,rules_version,stop_revision,state,fenced_at,card_task_id,card_edition)
 VALUES($1,$2,$3,$4,$5,$6,$6,'{}','{"question":"仍要继续吗","answer_type":"decision"}',1,0,'pending',now(),$7,1)`, human, w, agent, s.ID, turn, *s.InitialInputID, card.ID)
	accept(completion.ProcessID) // Duplicate stays acknowledged even while blocked.
	deferDue(completion.ProcessID)
	assertPending(true) // Awaiting human must not be bypassed.
	reviewExec(t, db, `UPDATE manager_human_requests SET card_gate_released_at=now() WHERE id=$1`, human)
	var profile string
	check(db.QueryRowContext(ctx, `SELECT model_profile_id FROM platform_agents WHERE id=$1`, agent).Scan(&profile))
	target, err := (&platform.AgentService{Store: NewAgentStore(db)}).Create(ctx, w, owner, platform.AgentCreate{Name: "接手测试员工", ModelProfileID: profile})
	check(err)
	handoff := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_task_card_handoffs(id,task_id,edition,source_session_id,source_turn_id,source_input_id,authority_input_id,
 source_agent_id,target_agent_id,target_epoch,source_stop_revision,operation_id,facts)
 VALUES($1,$2,1,$3,$4,$5,$5,$6,$7,1,0,'bash-held-handoff','本轮结果仍归原执行')`, handoff, card.ID, s.ID, turn, *s.InitialInputID, agent, target.ID)
	deferDue(completion.ProcessID)
	assertPending(true) // Pending handoff holds the wake, not the receipt.
	reviewExec(t, db, `UPDATE manager_task_card_handoffs SET state='cancelled' WHERE id=$1`, handoff)
	// Runner already discarded its copy and the original Engine lease is
	// gone. The persisted receipt must still produce exactly one wake.
	reviewExec(t, db, `UPDATE manager_sessions SET engine_id=NULL,assignment_id=NULL WHERE id=$1`, s.ID)
	deferDue(completion.ProcessID)
	reviewExec(t, db, `UPDATE manager_sessions SET engine_id=$2,assignment_id=$3 WHERE id=$1`, s.ID, runtime.EngineID, runtime.AssignmentID)
	accept(completion.ProcessID) // A replay cannot create a new wake.
	check(store.ReconcileProcessCompletions(ctx))
	var out, replyAnchor, text, actor, mode, focus string
	var allowed bool
	var count, edition int
	check(db.QueryRow(`SELECT i.id,p.reply_origin_input_id,i.text,i.submitted_by,i.delivery_mode,i.focus_task_id,b.edition,
 manager_input_actor_allowed(i.id) AND manager_input_admission_allowed(i.id) FROM manager_inputs i
 JOIN manager_process_completions p ON (p.session_id,p.process_id)=(i.session_id,i.process_completion_id)
 JOIN manager_task_card_inputs b ON b.input_id=i.id WHERE i.process_completion_id=$1 AND i.source_kind='system' AND i.status='queued'`, completion.ProcessID).Scan(&out, &replyAnchor, &text, &actor, &mode, &focus, &edition, &allowed))
	if !allowed || replyAnchor != *s.InitialInputID || actor != owner || mode != "queue" || focus != card.ID || edition != 1 ||
		!strings.HasPrefix(text, "[系统消息] 命令执行结果\n") || !strings.Contains(text, completion.ProcessID+"：成功（退出码 0）") {
		t.Fatalf("wrong system input: actor=%q mode=%q allowed=%v focus=%q edition=%d anchor=%q text=%q", actor, mode, allowed, focus, edition, replyAnchor, text)
	}
	check(db.QueryRow(`SELECT count(*) FROM manager_inputs WHERE process_completion_id=$1`, completion.ProcessID).Scan(&count))
	if count != 1 {
		t.Fatalf("duplicate process notification: %d", count)
	}

	next := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)
 VALUES($1,$2,$3,$4,2,$5,1,'running')`, next, w, s.ID, out, runtime.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, out, next)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,last_turn_no=2 WHERE id=$1`, s.ID, next)
	cfg, who, err := store.HarnessConfig(ctx, runtime.EngineID, s.ID, runtime.AssignmentID, runtime.Generation, out)
	check(err)
	if who != owner || !cfg.EmployeeResourcesAllowed() || cfg.ReportOnly || cfg.EmployeeManagementEligible {
		t.Fatalf("not a scoped continuation actor=%q %+v", who, cfg)
	}
	scope := manager.WorkScope{Identity: runtime.DelegationIdentity, InputID: out}
	_, err = store.WorkTool(ctx, scope, "get_card", manager.WorkArguments{TaskID: card.ID})
	check(err)
	_, err = store.WorkTool(ctx, scope, "get_card", manager.WorkArguments{TaskID: manager.NewID()})
	if !errors.As(err, &app) || app.Code != "card_changed" {
		t.Fatalf("continuation got access to an unrelated card: %v", err)
	}

	// A chained Bash retains the original Web/IM authority anchor.
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, next)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, s.ID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, out)
	failed := manager.ProcessCompletion{ProcessID: manager.NewID(), OriginTurnID: next, Outcome: "failed"}
	batch.Completions = []manager.ProcessCompletion{failed}
	accept(failed.ProcessID)
	check(store.ReconcileProcessCompletions(ctx))
	check(db.QueryRow(`SELECT i.text,p.reply_origin_input_id FROM manager_inputs i JOIN manager_process_completions p ON (p.session_id,p.process_id)=(i.session_id,i.process_completion_id) WHERE p.process_id=$1`, failed.ProcessID).Scan(&text, &replyAnchor))
	if !strings.Contains(text, "失败") || replyAnchor != *s.InitialInputID {
		t.Fatalf("wrong chained reply %q, %q", text, replyAnchor)
	}

	// Stopping revokes even a previously queued event. Another exit after
	// stop is acknowledged without adding a new input for the session.
	reviewExec(t, db, `UPDATE manager_sessions SET stop_input_seq=last_input_seq,stop_revision=1,applied_stop_revision=1 WHERE id=$1`, s.ID)
	check(db.QueryRow(`SELECT manager_input_admission_allowed(id) FROM manager_inputs WHERE process_completion_id=$1`, failed.ProcessID).Scan(&allowed))
	if allowed {
		t.Fatal("stopped session can still consume prior completion")
	}
	dropped := manager.ProcessCompletion{ProcessID: manager.NewID(), OriginTurnID: next, Outcome: "unknown"}
	batch.Completions = []manager.ProcessCompletion{dropped}
	accept(dropped.ProcessID)
	var settled bool
	check(db.QueryRowContext(ctx, `SELECT next_attempt_at IS NULL AND outcome='unknown' AND reply_origin_input_id IS NULL
 FROM manager_process_completions WHERE session_id=$1 AND process_id=$2`, s.ID, dropped.ProcessID).Scan(&settled))
	if !settled {
		t.Fatal("stopped origin required continuation checks to settle its receipt")
	}
	check(store.ReconcileProcessCompletions(ctx))
	check(db.QueryRow(`SELECT count(*) FROM manager_inputs WHERE process_completion_id=$1`, dropped.ProcessID).Scan(&count))
	if count != 0 {
		t.Fatal("stop was bypassed")
	}
}

func TestManagedBashCompletionNeverWakesReleasedSession(t *testing.T) {
	db, m, _, w, owner, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	chat, err := m.ResolveWebConversation(ctx, w, owner, agent)
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := m.CreateSession(ctx, w, owner, "bash-old-task", manager.CreateSession{ConversationID: chat.ID, Mode: "task", Input: &struct {
		Text string `json:"text"`
	}{Text: "处理原任务"}})
	if err != nil {
		t.Fatal(err)
	}
	runtime, turn := startHistoryTestTask(t, store, w, s.ID, *s.InitialInputID)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, *s.InitialInputID)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,last_turn_no=1 WHERE id=$1`, s.ID)
	report := manager.ProcessCompletion{ProcessID: manager.NewID(), OriginTurnID: turn, Outcome: "unknown"}
	b := manager.ProcessCompletionBatch{EngineID: runtime.EngineID, AssignmentID: runtime.AssignmentID, Generation: runtime.Generation, Completions: []manager.ProcessCompletion{report}}
	acked, err := store.AcceptProcessCompletions(ctx, s.ID, b)
	if err != nil || !slices.Equal(acked, []string{report.ProcessID}) {
		t.Fatalf("active execution completion: %v %v", acked, err)
	}
	if err = store.ReconcileProcessCompletions(ctx); err != nil {
		t.Fatal(err)
	}
	var allow bool
	var payload string
	var reply *string
	if err = db.QueryRow(`SELECT manager_input_admission_allowed(i.id),i.text,(SELECT p.reply_origin_input_id FROM manager_process_completions p WHERE (p.session_id,p.process_id)=(i.session_id,i.process_completion_id)) FROM manager_inputs i WHERE process_completion_id=$1`, report.ProcessID).Scan(&allow, &payload, &reply); err != nil || !allow || reply != nil || !strings.Contains(payload, "无法确认") {
		t.Fatalf("wrong task continuation admission: %v %q %v %v", allow, payload, reply, err)
	}
	// Another terminal record can land while the runtime grant is current;
	// revocation before the separate worker admits it must still win.
	b.Completions[0].ProcessID = manager.NewID()
	revokedID := b.Completions[0].ProcessID
	acked, err = store.AcceptProcessCompletions(ctx, s.ID, b)
	if err != nil || !slices.Equal(acked, []string{revokedID}) {
		t.Fatalf("receipt awaiting authorization: %v %v", acked, err)
	}
	reviewExec(t, db, `UPDATE platform_agents SET admission_epoch=admission_epoch+1 WHERE id=$1`, agent)
	if err = store.ReconcileProcessCompletions(ctx); err != nil {
		t.Fatal(err)
	}
	var settledWithoutWake bool
	if err = db.QueryRowContext(ctx, `SELECT p.next_attempt_at IS NULL AND NOT EXISTS(
 SELECT FROM manager_inputs i WHERE (i.session_id,i.process_completion_id)=(p.session_id,p.process_id))
 FROM manager_process_completions p WHERE p.session_id=$1 AND p.process_id=$2`, s.ID, revokedID).Scan(&settledWithoutWake); err != nil || !settledWithoutWake {
		t.Fatalf("receipt resumed after authority changed: %v %v", settledWithoutWake, err)
	}
	// Restore the fixture epoch so the following denial exercises release
	// independently of the admission-epoch check above.
	reviewExec(t, db, `UPDATE platform_agents SET admission_epoch=admission_epoch-1 WHERE id=$1`, agent)
	reviewExec(t, db, `UPDATE manager_sessions SET card_released_at=now() WHERE id=$1`, s.ID)
	if err := db.QueryRow(`SELECT manager_input_admission_allowed(id) FROM manager_inputs WHERE process_completion_id=$1`, report.ProcessID).Scan(&allow); err != nil || allow {
		t.Fatalf("released session still admits queued completion: %v %v", allow, err)
	}
	b.Completions[0].ProcessID = manager.NewID()
	acked, err = store.AcceptProcessCompletions(ctx, s.ID, b)
	var count int
	if err != nil || !slices.Equal(acked, []string{b.Completions[0].ProcessID}) {
		t.Fatalf("released receipt: %v %v", acked, err)
	}
	if err = store.ReconcileProcessCompletions(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM manager_inputs WHERE process_completion_id=$1`, b.Completions[0].ProcessID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("released session woke on late completion: %d %v", count, err)
	}
}
