package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestWebCardCommentAuthorsAndFencing(t *testing.T) {
	db, m, _, w, owner, agent, _ := managerFixture(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code := func(err error, expected string) {
		t.Helper()
		var e *manager.Error
		if !errors.As(err, &e) || e.Code != expected {
			t.Fatalf("want %s, got %v", expected, err)
		}
	}
	account := func(name, role string, admin bool) string {
		id := manager.NewID()
		reviewExec(t, db, `INSERT INTO platform_accounts(id,email,name,is_platform_admin) VALUES($1,$2,$3,$4)`, id, name+"@comment.test", name, admin)
		if role != "" {
			reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,$3)`, w, id, role)
		}
		return id
	}
	moderator := account("maintainer", "member", false)
	reviewExec(t, db, `INSERT INTO platform_agent_maintainers(workspace_id,agent_id,user_id,granted_by) VALUES($1,$2,$3,$4)`, w, agent, moderator, owner)
	initiator := account("initiator", "member", false)
	bystander := account("bystander", "member", false)
	admin := account("platform-admin", "", true)
	c, err := m.ResolveWebConversation(ctx, w, initiator, agent)
	check(err)
	original, _, err := m.CreateSession(ctx, w, initiator, "comment-source-chat", manager.CreateSession{ConversationID: c.ID, Mode: "chat", Input: &struct {
		Text string `json:"text"`
	}{Text: "请核对营业数据"}})
	check(err)
	store := m.Store.(*managerrepo.Store)
	runtime, previousTurn := startHistoryTestTask(t, store, w, original.ID, *original.InitialInputID)
	raw, err := store.WorkTool(ctx, manager.WorkScope{Identity: runtime.DelegationIdentity, InputID: *original.InitialInputID}, "create_task", manager.WorkArguments{Title: "核对账单", Goal: "核对周一账单", RequestKey: "comment-card"})
	check(err)
	var card struct {
		ID string `json:"task_id"`
	}
	check(json.Unmarshal(raw.(json.RawMessage), &card))
	for _, actor := range []string{owner, initiator, moderator, admin} {
		list, err := m.ListTasks(ctx, w, actor, "", manager.TaskFilter{CardsOnly: true, IncludeCounts: true})
		check(err)
		if len(list.Items) != 1 || list.Items[0].TaskID != card.ID {
			t.Fatalf("missing expected card: %+v", list.Items)
		}
		v, err := m.GetTask(ctx, w, actor, card.ID)
		check(err)
		if actor != initiator && (!v.CardFactsOnly || v.SessionID != "" || v.InitialInput != nil || v.Source.ChatSessionID != nil) {
			t.Fatalf("card view includes private execution: %+v", v)
		}
		cs, err := m.WebCardComments(ctx, w, actor, card.ID)
		check(err)
		if cs.CanComment == (actor == admin) || cs.CanStop == (actor == admin) || cs.RestartEdition != 0 {
			t.Fatalf("wrong comment permission: %s %+v", actor, cs)
		}
	}
	_, err = m.WebCardComments(ctx, w, bystander, card.ID)
	code(err, "resource_not_found")
	_, err = m.AddWebCardComment(ctx, w, admin, card.ID, "admin-1", "no")
	code(err, "card_comment_forbidden")
	_, err = m.AddWebCardComment(ctx, w, bystander, card.ID, "outsider-1", "no")
	code(err, "resource_not_found")
	first, err := m.AddWebCardComment(ctx, w, moderator, card.ID, "comment-1", "补充的是原始账单")
	check(err)
	again, err := m.AddWebCardComment(ctx, w, moderator, card.ID, "comment-1", "补充的是原始账单")
	check(err)
	if first.ID == "" || first.ID != again.ID || first.WaitingConfirmation {
		t.Fatalf("bad idempotency: %+v %+v", first, again)
	}
	_, err = m.AddWebCardComment(ctx, w, moderator, card.ID, "comment-1", "不同评论")
	code(err, "idempotency_conflict")
	var input, session, text string
	var allowed bool
	check(db.QueryRow(`SELECT i.id,i.session_id,i.text,manager_input_admission_allowed(i.id) FROM manager_task_card_comments cm JOIN manager_inputs i ON i.id=cm.queued_input_id WHERE cm.id=$1`, first.ID).Scan(&input, &session, &text, &allowed))
	if session != original.ID || !allowed || !strings.Contains(text, "原始账单") {
		t.Fatalf("bad inline route: %s %v %s", session, allowed, text)
	}
	reviewExec(t, db, `DELETE FROM platform_agent_maintainers WHERE workspace_id=$1 AND agent_id=$2 AND user_id=$3`, w, agent, moderator)
	check(db.QueryRow(`SELECT manager_input_actor_allowed($1)`, input).Scan(&allowed))
	if allowed {
		t.Fatal("a revoked commenter could still wake the agent")
	}
	var requirements string
	check(db.QueryRow(`SELECT requirements FROM manager_task_card_editions WHERE task_id=$1 AND edition=1`, card.ID).Scan(&requirements))
	if requirements != "核对周一账单" {
		t.Fatalf("unadmitted comment changed the effective requirements: %s", requirements)
	}
	cs, err := m.WebCardComments(ctx, w, owner, card.ID)
	check(err)
	if len(cs.Items) != 1 || cs.Items[0].Author != "maintainer" {
		t.Fatalf("comment timeline incorrect: %+v", cs)
	}
	// An admitted inline comment can continue its own card using the same
	// registered runtime identity, without getting tools for other cards.
	reviewExec(t, db, `INSERT INTO platform_agent_maintainers(workspace_id,agent_id,user_id,granted_by) VALUES($1,$2,$3,$4)`, w, agent, moderator, owner)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, previousTurn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, *original.InitialInputID)
	next := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)
 VALUES($1,$2,$3,$4,2,$5,1,'running')`, next, w, session, input, runtime.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, input, next)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, session, next)
	config, _, err := store.HarnessConfig(ctx, runtime.EngineID, session, runtime.AssignmentID, runtime.Generation, input)
	check(err)
	if !config.PreserveAssistantCatalogue || config.EmployeeManagementEligible {
		t.Fatal("inline comment must retain assistant tool definitions without gaining management authority")
	}
	commentScope := manager.WorkScope{Identity: runtime.DelegationIdentity, InputID: input}
	_, err = store.WorkTool(ctx, commentScope, "get_card", manager.WorkArguments{TaskID: manager.NewID()})
	code(err, "card_changed")
	_, err = store.WorkTool(ctx, commentScope, "get_card", manager.WorkArguments{TaskID: card.ID})
	check(err)
	_, err = store.WorkTool(ctx, commentScope, "finish_task", manager.WorkArguments{TaskID: card.ID, Result: "已核对补充提供的账单"})
	check(err)
	reviewExec(t, db, `UPDATE manager_task_card_editions SET state='working' WHERE task_id=$1`, card.ID)
	code(store.DecideCard(ctx, w, admin, card.ID, 1, "stopped"), "card_comment_forbidden")
	code(store.DecideCard(ctx, w, bystander, card.ID, 1, "stopped"), "resource_not_found")
	check(store.DecideCard(ctx, w, moderator, card.ID, 1, "stopped"))
	check(store.DecideCard(ctx, w, moderator, card.ID, 1, "stopped"))
	pending, err := m.WebCardComments(ctx, w, moderator, card.ID)
	check(err)
	if !pending.StopPending || pending.RestartEdition != 0 || pending.CanComment || pending.CanStop {
		t.Fatalf("wrong stopping controls: %+v", pending)
	}
	_, err = m.AddWebCardComment(ctx, w, moderator, card.ID, "too-early", "新一轮", 1)
	code(err, "task_continue_unavailable")
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, next)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, input)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, session)
	_, err = m.AddWebCardComment(ctx, w, initiator, card.ID, "ended-comment", "do not reopen")
	code(err, "card_changed")
	_, err = m.AddWebCardComment(ctx, w, admin, card.ID, "admin-restart", "不要执行", 1)
	code(err, "card_comment_forbidden")
	ready, err := m.WebCardComments(ctx, w, moderator, card.ID)
	check(err)
	if ready.RestartEdition != 1 || ready.StopPending {
		t.Fatalf("wrong stopped controls: %+v", ready)
	}
	restarted, err := m.AddWebCardComment(ctx, w, moderator, card.ID, "restart-1", "核对补录的数据", 1)
	check(err)
	replay, err := m.AddWebCardComment(ctx, w, moderator, card.ID, "restart-1", "核对补录的数据", 1)
	check(err)
	if restarted.ID == "" || restarted.ID != replay.ID {
		t.Fatalf("wrong restart replay: %+v %+v", restarted, replay)
	}
	_, err = m.AddWebCardComment(ctx, w, moderator, card.ID, "stale-edition", "不要启动旧版本", 1)
	code(err, "card_changed")
	code(store.DecideCard(ctx, w, moderator, card.ID, 1, "stopped"), "card_changed")
	var edition int
	check(db.QueryRow(`SELECT k.card_edition,e.requirements,i.session_id,manager_input_admission_allowed(i.id)
    FROM manager_task_card_comments cm JOIN manager_tasks k ON k.id=cm.task_id
    JOIN manager_task_card_editions e ON e.task_id=k.id AND e.edition=k.card_edition
    JOIN manager_inputs i ON i.id=cm.queued_input_id WHERE cm.id=$1 AND cm.task_id=$2`, restarted.ID, card.ID).Scan(&edition, &requirements, &session, &allowed))
	if edition != 2 || requirements != "核对周一账单" || session != original.ID || !allowed {
		t.Fatalf("restart did not advance original card: %d %s %s %t", edition, requirements, session, allowed)
	}
	// Preserve the existing revision behavior for review cards, without losing
	// the prior requirements or applying the unadmitted Web comment as a goal.
	reviewExec(t, db, `UPDATE manager_task_card_editions SET state='review' WHERE task_id=$1 AND edition=2`, card.ID)
	_, err = m.AddWebCardComment(ctx, w, initiator, card.ID, "review-comment", "还需核对营业时间")
	check(err)
	check(db.QueryRow(`SELECT requirements FROM manager_task_card_editions WHERE task_id=$1 AND edition=3`, card.ID).Scan(&requirements))
	if requirements != "核对周一账单" {
		t.Fatalf("review comment discarded old requirements or took effect prematurely: %s", requirements)
	}
}
