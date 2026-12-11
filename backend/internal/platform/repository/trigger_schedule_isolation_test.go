package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/controller"
	repo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestTriggerScheduleInitializationFailureDoesNotHideReadySchedules(t *testing.T) {
	db, m, d, scope := plannedFixture(t)
	store := m.Store.(*repo.Store)
	ctx := t.Context()
	write := manager.TriggerWrite{
		Kind: "schedule", Enabled: true, Config: json.RawMessage(`{"cron":"0 9 * * *","description":"fixture"}`),
		AllowedActions: []string{"create_task"},
	}
	create := func() manager.Trigger {
		t.Helper()
		v, err := store.SaveTrigger(ctx, scope.WorkspaceID, scope.ActorID, scope.AgentID, "", write)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	uninitialized := []manager.Trigger{create(), create(), create()}
	slices.SortFunc(uninitialized, func(a, b manager.Trigger) int { return strings.Compare(a.ID, b.ID) })
	locked, invalid, valid := uninitialized[0], uninitialized[1], uninitialized[2]
	ready := create()
	// Reproduce legacy/corrupt persisted state that the write API rejects.
	reviewExec(t, db, `UPDATE manager_triggers SET config='{}' WHERE id=$1`, invalid.ID)
	reviewExec(t, db, `UPDATE manager_triggers SET updated_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, valid.ID)
	reviewExec(t, db, `UPDATE manager_triggers SET next_due=clock_timestamp()-interval '1 minute' WHERE id=$1`, ready.ID)
	future := time.Now().UTC().Truncate(time.Minute).Add(time.Hour)
	raw, err := d.Call(ctx, scope, "create_scheduled_task", manager.DelegationArgs{
		Instruction: "提醒测试", Schedule: &manager.ChatScheduleRule{Frequency: "once", At: &future},
	})
	if err != nil {
		t.Fatal(err)
	}
	chat := raw.(manager.ChatSchedule)
	reviewExec(t, db, `UPDATE manager_chat_schedules SET next_due=clock_timestamp()-interval '2 minutes' WHERE id=$1`, chat.ID)

	token := strings.Repeat("t", 40)
	mux := http.NewServeMux()
	(&controller.ChannelServer{Manager: m, Store: store, Token: token}).Routes(mux)
	poll := func() {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/internal/v1/trigger-schedules/poll?include_chat=true", strings.NewReader(`{"limit":100}`))
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, req)
		var result manager.TriggerSchedulePoll
		if e := json.Unmarshal(resp.Body.Bytes(), &result); resp.Code != http.StatusOK || e != nil ||
			len(result.Items) != 2 || result.Items[0].ID != chat.ID || result.Items[1].ID != ready.ID {
			t.Fatalf("ready chat and trigger were not both discoverable: status=%d body=%s err=%v", resp.Code, resp.Body, e)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Hold this fixture's row lock to prove skipping.
	if _, err = tx.ExecContext(ctx, `SELECT id FROM manager_triggers WHERE id=$1 FOR UPDATE`, locked.ID); err != nil {
		t.Fatal(err)
	}
	poll() // Due query succeeds without attempting configuration repairs.
	retryEvents := make([]repo.TriggerScheduleInitRetry, 0)
	capture := func(v repo.TriggerScheduleInitRetry) { retryEvents = append(retryEvents, v) }
	workerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = store.InitializeTriggerSchedules(workerCtx, capture); err != nil {
		t.Fatal(err)
	}
	var lockedDue, invalidDue, validDue, retryAt *time.Time
	var enabled bool
	var version int64
	if err = db.QueryRowContext(ctx, `SELECT
 (SELECT next_due FROM manager_triggers WHERE id=$1),
 (SELECT next_due FROM manager_triggers WHERE id=$2),
 next_due,schedule_init_retry_at,enabled,version
 FROM manager_triggers WHERE id=$3`, locked.ID, valid.ID, invalid.ID).Scan(&lockedDue, &validDue, &invalidDue, &retryAt, &enabled, &version); err != nil ||
		lockedDue != nil || validDue == nil || !validDue.After(valid.UpdatedAt) || invalidDue != nil ||
		retryAt == nil || !enabled || version != invalid.Version {
		t.Fatalf("unexpected initialization state: locked=%v valid=%v invalid=%v retry=%v enabled=%v version=%d err=%v",
			lockedDue, validDue, invalidDue, retryAt, enabled, version, err)
	}
	if len(retryEvents) != 1 || retryEvents[0].ScheduleID != invalid.ID || retryEvents[0].Code != "invalid_trigger_configuration" ||
		retryEvents[0].Version != invalid.Version || !retryEvents[0].RetryAt.Equal(*retryAt) {
		t.Fatal(retryEvents)
	}
	restarted := &repo.Store{DB: db}
	if err = restarted.InitializeTriggerSchedules(workerCtx, capture); err != nil || len(retryEvents) != 1 {
		t.Fatal("a new worker ignored the persisted retry delay", retryEvents, err)
	}
	reviewExec(t, db, `UPDATE manager_triggers SET schedule_init_retry_at=clock_timestamp()-interval '1 second' WHERE id=$1`, invalid.ID)
	if err = restarted.InitializeTriggerSchedules(workerCtx, capture); err != nil || len(retryEvents) != 2 {
		t.Fatal("uncorrected configuration was not retried", retryEvents, err)
	}
	poll()
	write.Version = invalid.Version
	fixed, err := restarted.SaveTrigger(ctx, scope.WorkspaceID, scope.ActorID, scope.AgentID, invalid.ID, write)
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.InitializeTriggerSchedules(workerCtx, capture); err != nil || len(retryEvents) != 2 {
		t.Fatal("fixed configuration was not immediately eligible", retryEvents, err)
	}
	got, err := restarted.GetTrigger(ctx, scope.WorkspaceID, scope.ActorID, scope.AgentID, invalid.ID)
	if err != nil || got.NextDue == nil || !got.NextDue.After(fixed.UpdatedAt) {
		t.Fatal(got, err)
	}
}
