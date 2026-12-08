package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"time"
)

const maxScheduleInitializationsPerPoll = 16

func (s *Store) PollTriggerSchedules(ctx context.Context, limit int) (service.TriggerSchedulePoll, error) {
	out := service.TriggerSchedulePoll{Items: []service.TriggerScheduleItem{}}
	if limit < 1 || limit > 100 {
		return out, service.Fail("invalid_argument", 400, "批量无效")
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&out.ServerTime); err != nil {
		return out, err
	}
	// Initialize only unscheduled plans, with an independent budget. A
	// locked or not-yet-due plan must not consume a ready slot.
	if err := s.initializeTriggerSchedules(ctx, min(limit, maxScheduleInitializationsPerPoll)); err != nil {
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

func (s *Store) initializeTriggerSchedules(ctx context.Context, limit int) error {
	// This indexed read is deliberately unlocked. Steady state needs no
	// initialization transaction, and an edit can change a queued candidate.
	rows, err := s.DB.QueryContext(ctx, `
SELECT id FROM manager_triggers
 WHERE enabled AND kind='schedule' AND next_due IS NULL
 ORDER BY id LIMIT $1`, limit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit close checked below.
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return errors.Join(err, rows.Close())
		}
		ids = append(ids, id)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, id := range ids {
		if err = s.initializeTriggerSchedule(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) initializeTriggerSchedule(ctx context.Context, id string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var raw json.RawMessage
	var updated time.Time
	// Initialization only writes the schedule's next due time. It does
	// not admit a task and need not acquire the employee's admission lock.
	err = tx.QueryRowContext(ctx, `
SELECT config,updated_at FROM manager_triggers
 WHERE id=$1 AND enabled AND kind='schedule' AND next_due IS NULL
 FOR UPDATE SKIP LOCKED`, id).Scan(&raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := service.ParseTriggerSchedule(raw)
	if err != nil {
		return err
	}
	at, err := service.NextTriggerSchedule(cfg.Cron, cfg.Timezone, updated)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_triggers SET next_due=$2 WHERE id=$1`, id, at); err != nil {
		return err
	}
	return tx.Commit()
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
