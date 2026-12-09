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

type progressRecord struct {
	service.ReportedProgress
	Digest    string `json:"request_digest,omitempty"`
	MetricKey string `json:"metric_key,omitempty"`
}

func readProgress(ctx context.Context, tx *sql.Tx, src workSource, version string) (progressRecord, error) {
	query := `SELECT event FROM manager_session_events WHERE session_id=$1 AND event->>'turn_id'=$2 AND event->>'type'='task.progress_updated'`
	args := []any{src.session, src.turn}
	if version != "" {
		query += " AND event->>'source'='agent' AND event->>'plan_version'=$3"
		args = append(args, version)
	}
	var data []byte
	err := tx.QueryRowContext(ctx, query+" ORDER BY seq DESC LIMIT 1", args...).Scan(&data)
	var rec progressRecord
	if errors.Is(err, sql.ErrNoRows) {
		rec.PlanVersion = "0"
		rec.Steps = []service.ProgressStep{}
		return rec, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &rec)
	}
	return rec, err
}

func appendProgress(ctx context.Context, tx *sql.Tx, src workSource, rec *progressRecord, source string) error {
	fields := map[string]any{"source": source, "plan_version": rec.PlanVersion, "summary": rec.Summary, "steps": rec.Steps, "metric": rec.Metric}
	if rec.MetricKey != "" {
		fields["metric_key"] = rec.MetricKey
	}
	if source == "agent" {
		fields["request_digest"] = rec.Digest
	}
	writer := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Session: src.session}}
	if err := writer.Event(service.ProgressEvent, &src.input, &src.turn, fields); err != nil {
		return err
	}
	rec.Seq = fields["seq"].(string)
	rec.UpdatedAt = fields["occurred_at"].(time.Time)
	rec.TurnID = src.turn
	return nil
}

func (s *Store) UpdateTaskProgress(ctx context.Context, scope service.WorkScope, update service.ProgressUpdate) (*service.ReportedProgress, error) {
	next, err := update.NextVersion()
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit releases the transaction.
	src, err := lockWorkSource(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	if src.role != "chat" && update.TaskID == "" {
		update.TaskID, err = currentCardTaskID(ctx, tx, src.session)
		if err != nil {
			return nil, err
		}
	}
	check := ensureTurnToolCallsOpen
	if service.ValidID(update.TaskID) {
		check = ensureExplicitCardTool
	}
	if err = check(ctx, tx, src.turn); err != nil {
		return nil, err
	}
	card, err := boundCard(ctx, tx, src, update.TaskID)
	if err != nil {
		return nil, err
	}
	if card.ID != "" {
		if err = ensureCardNoPendingHandoff(ctx, tx, card.ID); err != nil {
			return nil, err
		}
		waiting, err := cardWaitingForConfirmation(ctx, tx, card.ID)
		if err != nil {
			return nil, err
		}
		var out *service.ReportedProgress
		if waiting {
			if update.Steps != nil {
				return nil, service.Fail("task_waiting_confirmation", 409, "任务正在等待确认，只能追加已发生的事实，不能改变步骤或状态")
			}
			out, err = appendWaitingCardFact(ctx, tx, card, src, update.Summary)
		} else {
			out, err = updateCardProgress(ctx, tx, src, card, update, next)
		}
		if out != nil {
			out.TaskCardBound = true
		}
		return out, err
	}
	if src.role == "chat" {
		return nil, service.Fail("card_required", 409, "请先建立或选择任务")
	}
	current, err := readProgress(ctx, tx, src, "")
	if err != nil {
		return nil, err
	}

	canonical, err := json.Marshal(update)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(canonical)
	digest := hex.EncodeToString(hash[:])
	if current.PlanVersion != update.BaseVersion {
		original, err := readProgress(ctx, tx, src, next)
		if err != nil {
			return nil, err
		}
		if original.Digest == digest {
			return &original.ReportedProgress, nil
		}
		return &current.ReportedProgress, service.Fail("progress_conflict", 409, "计划版本已变化，请按当前计划更新")
	}
	current.Digest = digest
	current.PlanVersion = next
	current.Summary = update.Summary
	if update.Steps != nil {
		current.Steps = *update.Steps
	}
	if current.Metric != nil && !current.activeStep(current.Metric.StepID) {
		current.Metric = nil
		current.MetricKey = ""
	}
	if err = appendProgress(ctx, tx, src, &current, "agent"); err != nil {
		return nil, err
	}
	return &current.ReportedProgress, tx.Commit()
}

func updateCardProgress(ctx context.Context, tx *sql.Tx, src workSource, card cardBinding, u service.ProgressUpdate, next string) (*service.ReportedProgress, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT progress FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2", card.ID, card.Edition).Scan(&raw); err != nil {
		return nil, err
	}
	p := progressRecord{ReportedProgress: service.ReportedProgress{PlanVersion: "0", Steps: []service.ProgressStep{}}}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	body, err := json.Marshal(u)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(body)
	digest := hex.EncodeToString(hash[:])
	if p.PlanVersion != u.BaseVersion {
		if p.Digest == digest && p.TurnID == src.turn {
			return &p.ReportedProgress, nil
		}
		return &p.ReportedProgress, service.Fail("progress_conflict", 409, "请按任务的最新步骤版本更新")
	}
	p.Digest, p.PlanVersion, p.Summary, p.TurnID = digest, next, u.Summary, src.turn
	if u.Steps != nil {
		p.Steps = *u.Steps
	}
	if err = saveCardProgress(ctx, tx, card, &p); err != nil {
		return nil, err
	}
	if src.role != "chat" {
		// The card version and session sequence are independent cursors.
		writer := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Session: src.session}}
		err = writer.Event(service.ProgressEvent, &src.input, &src.turn, map[string]any{
			"task_id": card.ID, "edition": card.Edition, "source": "agent",
			"plan_version": p.PlanVersion, "summary": p.Summary, "steps": p.Steps, "metric": p.Metric,
		})
		if err != nil {
			return nil, err
		}
	}
	return &p.ReportedProgress, tx.Commit()
}

func saveCardProgress(ctx context.Context, tx *sql.Tx, card cardBinding, p *progressRecord) error {
	var err error
	p.UpdatedAt = time.Now().UTC()
	if p.Seq, err = advanceCardVersion(ctx, tx, card.ID); err != nil {
		return err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE manager_task_card_editions SET progress=$3::jsonb ||
 jsonb_strip_nulls(jsonb_build_object('supporting_facts',progress->'supporting_facts','supporting_files',progress->'supporting_files'))
 WHERE task_id=$1 AND edition=$2`, card.ID, card.Edition, body)
	return err
}

func appendWaitingCardFact(ctx context.Context, tx *sql.Tx, card cardBinding, src workSource, summary string) (*service.ReportedProgress, error) {
	var raw []byte
	var duplicate bool
	err := tx.QueryRowContext(ctx, `SELECT progress,COALESCE(progress->'supporting_facts','[]') @>
 jsonb_build_array(jsonb_build_object('turn_id',$3::text,'summary',$4::text))
 FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2`, card.ID, card.Edition, src.turn, summary).Scan(&raw, &duplicate)
	if err != nil {
		return nil, err
	}
	p := service.ReportedProgress{PlanVersion: "0", Steps: []service.ProgressStep{}}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	if !duplicate {
		t := time.Now().UTC()
		if err := cardSupportField(ctx, tx, card, "supporting_facts", map[string]any{"turn_id": src.turn, "summary": summary, "occurred_at": t}); err != nil {
			return nil, err
		}
		p.UpdatedAt = t
	}
	p.Summary, p.TurnID = summary, src.turn
	return &p, tx.Commit()
}

func (r progressRecord) activeStep(id string) bool {
	for _, step := range r.Steps {
		if step.ID == id {
			return step.Status == "in_progress"
		}
	}
	return false
}

// metricObservation is produced by a measuring executor, never from the Agent's
// plan input. paged readers supply from so jumping over a range cannot count it.
type metricObservation struct {
	planVersion, executionID string
	metric                   service.StepMetric
	from                     *int64
}

func (r *progressRecord) applyMetric(o metricObservation) bool {
	m := o.metric
	if o.planVersion != r.PlanVersion || !r.activeStep(m.StepID) || o.executionID == "" || m.Unit == "" || m.Total <= 0 || m.Done < 0 || m.Done > m.Total {
		return false
	}
	var previous int64
	if r.Metric != nil {
		if r.Metric.StepID == m.StepID {
			if r.MetricKey != o.executionID || r.Metric.Total != m.Total || r.Metric.Unit != m.Unit || m.Done <= r.Metric.Done {
				return false
			}
			previous = r.Metric.Done
		} else if r.Metric.Done < r.Metric.Total {
			return false
		}
	}
	if o.from != nil && *o.from != previous {
		return false
	}
	r.Metric = &m
	r.MetricKey = o.executionID
	return true
}

func recordStepMetric(ctx context.Context, tx *sql.Tx, src workSource, o metricObservation) error {
	current, err := readProgress(ctx, tx, src, "")
	if err != nil {
		return err
	}
	if !current.applyMetric(o) {
		return nil
	}
	return appendProgress(ctx, tx, src, &current, "executor")
}
