package repository

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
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
	accept() // Cannot enqueue into the current running turn.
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
	accept() // Awaiting human must not be bypassed.
	reviewExec(t, db, `UPDATE manager_human_requests SET card_gate_released_at=now() WHERE id=$1`, human)
	accept(completion.ProcessID)
	accept(completion.ProcessID) // idempotent retry despite new assignment barriers.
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
	var allow bool
	var payload string
	var reply *string
	if err = db.QueryRow(`SELECT manager_input_admission_allowed(i.id),i.text,(SELECT p.reply_origin_input_id FROM manager_process_completions p WHERE (p.session_id,p.process_id)=(i.session_id,i.process_completion_id)) FROM manager_inputs i WHERE process_completion_id=$1`, report.ProcessID).Scan(&allow, &payload, &reply); err != nil || !allow || reply != nil || !strings.Contains(payload, "无法确认") {
		t.Fatalf("wrong task continuation admission: %v %q %v %v", allow, payload, reply, err)
	}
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
	if err := db.QueryRow(`SELECT count(*) FROM manager_inputs WHERE process_completion_id=$1`, b.Completions[0].ProcessID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("released session woke on late completion: %d %v", count, err)
	}
}
