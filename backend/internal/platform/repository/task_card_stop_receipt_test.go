package repository

import (
	"encoding/json"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestTaskCardStopReceiptWaitsForItsExecution(t *testing.T) {
	db, m, _, w, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conv, err := m.ResolveWebConversation(ctx, w, actor, agent)
	check(err)
	chat, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conv.ID, Mode: "chat"})
	check(err)
	input, _, err := m.SubmitInput(ctx, w, actor, chat.ID, "stop-receipt", "检查追踪状态")
	check(err)
	store := m.Store.(*managerrepo.Store)
	identity, inlineTurn := startHistoryTestTask(t, store, w, chat.ID, input.ID)
	scope := manager.WorkScope{Identity: identity.DelegationIdentity, InputID: input.ID}
	create := func(title string) string {
		t.Helper()
		out, err := store.WorkTool(ctx, scope, "create_task", manager.WorkArguments{Title: title, Goal: title, RequestKey: title})
		check(err)
		var card struct {
			ID string `json:"task_id"`
		}
		check(json.Unmarshal(out.(json.RawMessage), &card))
		return card.ID
	}
	stop := func(card, status string) {
		t.Helper()
		out, err := store.WorkTool(ctx, scope, "stop_card", manager.WorkArguments{TaskID: card})
		check(err)
		if receipt, ok := out.(map[string]any); !ok || receipt["task_id"] != card || receipt["status"] != status {
			t.Fatalf("want %s for %s; got %#v", status, card, out)
		}
	}

	inline := create("会话任务")
	background := create("后台任务")
	source, err := store.DelegationSource(ctx, identity.DelegationIdentity)
	check(err)
	d := manager.Delegation{Manager: m, Store: store}
	run, err := d.Call(ctx, source, "start_sub_session", manager.DelegationArgs{TaskID: background, Instruction: "核对当前内容"})
	check(err)
	child := run.(map[string]any)["sub_session_id"].(string)
	var childInput string
	check(db.QueryRowContext(ctx, "SELECT initial_input_id FROM manager_sessions WHERE id=$1", child).Scan(&childInput))
	_, childTurn := startHistoryTestTask(t, store, w, child, childInput)

	stop(inline, "stopping")
	var active string
	var stopRevision int
	check(db.QueryRowContext(ctx, "SELECT active_turn_id,stop_revision FROM manager_sessions WHERE id=$1", chat.ID).Scan(&active, &stopRevision))
	if active != inlineTurn || stopRevision != 0 {
		t.Fatal("stopping an inline card must not stop the chat")
	}

	stop(background, "stopping")
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now(),has_unknown_tool_results=true WHERE id=$1`, childTurn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,applied_stop_revision=stop_revision,background_process_count=0 WHERE id=$1`, child)
	stop(background, "stopping")
	reviewExec(t, db, `UPDATE manager_turns SET has_unknown_tool_results=false WHERE id=$1`, childTurn)
	stop(background, "stopped")
}
