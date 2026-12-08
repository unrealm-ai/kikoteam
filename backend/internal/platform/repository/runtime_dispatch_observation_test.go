package repository

import (
	"testing"

	repository "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestRuntimeDispatchObservationRequiresCommittedAssignment(t *testing.T) {
	db, svc, _, workspace, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	conv, err := svc.CreateConversation(ctx, workspace, actor, manager.CreateConversation{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	req := manager.CreateSession{ConversationID: conv.ID, Mode: "chat"}
	req.Input = &struct {
		Text string `json:"text"`
	}{Text: "runtime observation fixture"}
	chat, _, err := svc.CreateSession(ctx, workspace, actor, "runtime-assignment-observation", req)
	if err != nil {
		t.Fatal(err)
	}
	store := &repository.Store{DB: db}
	observed := []repository.DispatchObservation{}
	onAssigned := func(value repository.DispatchObservation) {
		var persisted string
		if err := db.QueryRowContext(ctx, `SELECT assignment_id FROM manager_sessions WHERE id=$1`, value.SessionID).Scan(&persisted); err != nil || persisted != value.AssignmentID {
			t.Errorf("observation preceded commit: assignment=%s err=%v", persisted, err)
		}
		observed = append(observed, value)
	}
	if err = store.DispatchObserved(ctx, onAssigned); err != nil || len(observed) != 0 {
		t.Fatalf("without an Engine: observations=%d err=%v", len(observed), err)
	}
	engine := manager.NewID()
	if err = store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "runtime-fixture", Endpoint: "http://127.0.0.1:9000", Capacity: 1}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = store.DispatchObserved(ctx, onAssigned); err != nil {
			t.Fatal(err)
		}
	}
	if len(observed) != 1 {
		t.Fatalf("duplicate or missing assignment observations: %d", len(observed))
	}
	got := observed[0]
	if got.SessionID != chat.ID || got.EngineID != engine || got.QueuedAt == nil || got.QueuedInputID == nil || *got.QueuedInputID != *chat.InitialInputID {
		t.Fatalf("observation lost durable input correlation: %+v", got)
	}
}
