package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const maxScheduleInitializationsPerPass = 16

func (s *Store) PollTriggerSchedules(ctx context.Context, limit int) (service.TriggerSchedulePoll, error) {
	out := service.TriggerSchedulePoll{Items: []service.TriggerScheduleItem{}}
	if limit < 1 || limit > 100 {
		return out, service.Fail("invalid_argument", 400, "批量无效")
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&out.ServerTime); err != nil {
		return out, err
	}
	rows, err := s.DB.QueryContext(ctx, `
SELECT id,version,next_due FROM manager_triggers
 WHERE enabled AND kind='schedule' AND next_due <= $1
 ORDER BY next_due,id LIMIT $2`, out.ServerTime, limit)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Read-only cursor cleanup.
	for rows.Next() {
		var item service.TriggerScheduleItem
		if err = rows.Scan(&item.ID, &item.Version, &item.NextDue); err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}

// TriggerScheduleInitRetry is diagnostic metadata, never the stored config.
type TriggerScheduleInitRetry struct {
	ScheduleID string
	Version    int64
	Code       string
	RetryAt    time.Time
}

// InitializeTriggerSchedules runs independently of the due-list endpoint.
// Each row has its own write transaction; a different replica may run the
// same maintenance concurrently. Rows in cooldown or locked are skipped.
// Never-initialized definitions run before earlier failures eligible to retry.
func (s *Store) InitializeTriggerSchedules(ctx context.Context, onRetry func(TriggerScheduleInitRetry)) error {
	for range maxScheduleInitializationsPerPass {
		worked, err := s.initializeTriggerSchedule(ctx, onRetry)
		if err != nil || !worked {
			return err
		}
	}
	return nil
}

func (s *Store) initializeTriggerSchedule(ctx context.Context, onRetry func(TriggerScheduleInitRetry)) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var retry TriggerScheduleInitRetry
	var raw json.RawMessage
	var updated time.Time
	// Initialization only writes the schedule's next due time. It does
	// not admit a task and need not acquire the employee's admission lock.
	err = tx.QueryRowContext(ctx, `
SELECT id,version,config,updated_at FROM manager_triggers
 WHERE enabled AND kind='schedule' AND next_due IS NULL
   AND (schedule_init_retry_at IS NULL OR schedule_init_retry_at <= statement_timestamp())
 ORDER BY schedule_init_retry_at NULLS FIRST,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&retry.ScheduleID, &retry.Version, &raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	at, err := nextUninitializedTriggerDue(raw, updated)
	if err != nil {
		return deferTriggerScheduleInitialization(ctx, tx, retry, err, onRetry)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_triggers SET next_due=$2,schedule_init_retry_at=NULL WHERE id=$1`, retry.ScheduleID, at); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func nextUninitializedTriggerDue(raw json.RawMessage, updated time.Time) (time.Time, error) {
	cfg, err := service.ParseTriggerSchedule(raw)
	if err != nil {
		return time.Time{}, err
	}
	return service.NextTriggerSchedule(cfg.Cron, cfg.Timezone, updated)
}

func deferTriggerScheduleInitialization(ctx context.Context, tx *sql.Tx, retry TriggerScheduleInitRetry, cause error, onRetry func(TriggerScheduleInitRetry)) (bool, error) {
	var problem *service.Error
	if !errors.As(cause, &problem) || problem.Status != 400 {
		return false, cause
	}
	// Invalid persisted definitions remain enabled and retain their version.
	// The edit path clears the delay so a repaired definition is picked up
	// immediately; otherwise retry on a fixed, bounded cadence.
	if err := tx.QueryRowContext(ctx, `
UPDATE manager_triggers SET schedule_init_retry_at=clock_timestamp()+interval '1 minute'
 WHERE id=$1 RETURNING schedule_init_retry_at`, retry.ScheduleID).Scan(&retry.RetryAt); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	retry.Code = problem.Code
	if onRetry != nil {
		onRetry(retry)
	}
	return true, nil
}

func scheduleEventID(id string, version int64, at time.Time) string {
	raw, err := json.Marshal([]any{id, version, at.UnixMilli()})
	if err != nil {
		panic(err)
	} // Primitive values are always JSON-serializable.
	sum := sha256.Sum256(raw)
	return "schedule-" + hex.EncodeToString(sum[:])
}
func (s *Store) TickTriggerSchedule(ctx context.Context, id string, q service.TriggerScheduleTick) (service.TriggerScheduleResult, error) {
	out := service.TriggerScheduleResult{Status: "stale"}
	if !service.ValidID(id) || q.Version < 1 || q.ExpectedDue.IsZero() || q.RecoveryStartedAt.IsZero() {
		return out, service.Fail("invalid_argument", 400, "调度身份无效")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	b, err := lockTriggerAcceptance(ctx, tx, id)
	var missing *service.Error
	if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &missing) && missing.Status == 404) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if !b.Enabled || b.Kind != "schedule" || b.Version != q.Version || b.NextDue == nil || !b.NextDue.Equal(q.ExpectedDue) {
		return out, nil
	}
	var now time.Time
	if err = tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return out, err
	}
	if q.RecoveryStartedAt.After(now) {
		return out, service.Fail("invalid_argument", 400, "恢复时刻不能晚于服务器时间")
	}
	if b.NextDue.After(now) {
		out.Status = "not_due"
		return out, nil
	}
	cfg, err := service.ParseTriggerSchedule(b.Config)
	if err != nil {
		return out, err
	}
	next, err := service.NextTriggerSchedule(cfg.Cron, cfg.Timezone, now)
	if err != nil {
		return out, err
	}
	out, err = s.admitTriggerSchedule(ctx, tx, b, cfg, q.RecoveryStartedAt)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_triggers SET next_due=$2 WHERE id=$1`, id, next); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) admitTriggerSchedule(ctx context.Context, tx *sql.Tx, b service.Trigger, cfg service.TriggerScheduleConfig, recovery time.Time) (service.TriggerScheduleResult, error) {
	out := service.TriggerScheduleResult{Status: "skipped"}
	eventID := scheduleEventID(b.ID, b.Version, *b.NextDue)
	var status string
	var prior []byte
	err := tx.QueryRowContext(ctx, `SELECT status,receipt FROM manager_trigger_events WHERE trigger_id=$1 AND event_id=$2`, b.ID, eventID).Scan(&status, &prior)
	if err == nil {
		if status == "accepted" {
			var receipt service.TriggerReceipt
			if err = json.Unmarshal(prior, &receipt); err != nil {
				return out, err
			}
			receipt.Duplicate = true
			return service.TriggerScheduleResult{Status: "accepted", Receipt: &receipt}, nil
		}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if b.NextDue.Before(recovery) {
		return out, recordSkippedTriggerSchedule(ctx, tx, b, eventID, cfg.Action, "missed_while_offline")
	}
	key, err := service.TriggerScheduleKey(cfg.BusinessKey, *b.NextDue, cfg.Timezone)
	if err != nil {
		return out, err
	}
	command := service.TriggerCommand{Version: 1, EventID: eventID, Action: cfg.Action, Description: cfg.Description, BusinessKey: key}
	raw, err := json.Marshal(command)
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(raw)
	q := service.TriggerAcceptance{TriggerID: b.ID, BindingVersion: b.Version, EventID: eventID, BodyHash: hex.EncodeToString(hash[:]), Command: command, OccurredAt: *b.NextDue}
	// An admission may write an event or task before a domain denial. Roll
	// those partial writes back before atomically recording the skipped slot.
	if _, err = tx.ExecContext(ctx, `SAVEPOINT schedule_admission`); err != nil {
		return out, err
	}
	var receipt service.TriggerReceipt
	if cfg.Action == "send_message" {
		receipt, err = s.acceptScheduledReminderTx(ctx, tx, b, q)
	} else {
		receipt, err = s.acceptTriggerTx(ctx, tx, b, q)
	}
	if err == nil {
		return service.TriggerScheduleResult{Status: "accepted", Receipt: &receipt}, nil
	}
	reason := service.ScheduleAdmissionSkip(err)
	if reason == "" {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT schedule_admission`); err != nil {
		return out, err
	}
	return out, recordSkippedTriggerSchedule(ctx, tx, b, eventID, cfg.Action, reason)
}

func recordSkippedTriggerSchedule(ctx context.Context, tx *sql.Tx, b service.Trigger, eventID, action, reason string) error {
	payload, err := json.Marshal(map[string]string{"schedule_skip_reason": reason})
	if err != nil {
		return err
	}
	hash := sha256.Sum256(payload)
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_trigger_events(id,trigger_id,workspace_id,agent_id,binding_version,event_id,body_hash,action,payload,occurred_at,status)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'rejected')`, service.NewID(), b.ID, b.WorkspaceID, b.AgentID, b.Version, eventID, hex.EncodeToString(hash[:]), action, payload, *b.NextDue)
	return err
}
