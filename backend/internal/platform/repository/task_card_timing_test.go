package repository

import (
	"encoding/json"
	"testing"
	"time"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestTaskCardTimingDistinguishesPoolAndSessionLock(t *testing.T) {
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
	chat, _, err := m.CreateSession(ctx, w, actor, "latency-qa", manager.CreateSession{ConversationID: conv.ID, Mode: "chat", Input: &struct {
		Text string `json:"text"`
	}{Text: "measure a new card"}})
	check(err)
	store := m.Store.(*managerrepo.Store)
	runtime, _ := startHistoryTestTask(t, store, w, chat.ID, *chat.InitialInputID)
	scope := manager.WorkScope{Identity: runtime.DelegationIdentity, InputID: *chat.InitialInputID}
	call := func(key string) (*manager.TaskCardTiming, string, error) {
		timing := new(manager.TaskCardTiming)
		out, e := store.WorkTool(manager.WithTaskCardTiming(ctx, timing), scope, "create_task", manager.WorkArguments{Title: "Latency QA", Goal: "Record timings", RequestKey: key})
		if e != nil {
			return timing, "", e
		}
		var item struct {
			ID string `json:"task_id"`
		}
		e = json.Unmarshal(out.(json.RawMessage), &item)
		return timing, item.ID, e
	}
	logTiming := func(label string, v *manager.TaskCardTiming) {
		t.Logf("%s connection=%dms begin=%dms scope_lock=%dms card_lock=%dms insert=%dms card_operation=%dms commit=%dms", label, v.Connection.Milliseconds(), v.Begin.Milliseconds(), v.Scope.Milliseconds(), v.CardLock.Milliseconds(), v.CardInsert.Milliseconds(), v.CardOperation.Milliseconds(), v.Commit.Milliseconds())
	}
	regular, first, err := call("baseline")
	check(err)
	logTiming("baseline", regular)
	replay, again, err := call("baseline")
	check(err)
	logTiming("same-key replay", replay)
	if first == "" || again != first {
		t.Fatalf("different card on safe replay: %q %q", first, again)
	}

	tx, err := db.BeginTx(ctx, nil)
	check(err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `SELECT id FROM manager_sessions WHERE id=$1 FOR UPDATE`, chat.ID)
	check(err)
	unlocked := make(chan error, 1)
	go func() { time.Sleep(500 * time.Millisecond); unlocked <- tx.Rollback() }()
	locked, _, err := call("held-session")
	check(<-unlocked)
	check(err)
	logTiming("held session row", locked)
	if locked.Scope < 300*time.Millisecond || locked.Scope <= locked.Connection {
		t.Fatalf("session lock not distinguished: %+v", locked)
	}

	prior := db.Stats().MaxOpenConnections
	db.SetMaxOpenConns(1)
	defer db.SetMaxOpenConns(prior)
	conn, err := db.Conn(ctx)
	check(err)
	released := make(chan error, 1)
	go func() { time.Sleep(500 * time.Millisecond); released <- conn.Close() }()
	pooled, _, err := call("held-connection")
	check(<-released)
	check(err)
	logTiming("held sole connection", pooled)
	if pooled.Connection < 300*time.Millisecond {
		t.Fatalf("pool wait not distinguished: %+v", pooled)
	}
}
