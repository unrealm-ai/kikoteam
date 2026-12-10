package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type processCompletionOrigin struct {
	group                                           bool
	session, workspace, conversation, input, status string
	card                                            cardBinding
}

// AcceptProcessCompletions takes ownership of terminal evidence, not authority
// to run the next turn. A valid Runner submission is acknowledged only after
// the receipt transaction commits.
func (s *Store) AcceptProcessCompletions(ctx context.Context, session string, batch service.ProcessCompletionBatch) ([]string, error) {
	if err := batch.Validate(session); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit decides success.
	var stopSeq int64
	err = tx.QueryRowContext(ctx, `SELECT stop_input_seq FROM manager_sessions
 WHERE id=$1 AND engine_id=$2 AND assignment_id=$3 AND generation=$4 FOR UPDATE`, session, batch.EngineID, batch.AssignmentID, batch.Generation).Scan(&stopSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.Fail("stale_assignment", 409, "执行分配已变更")
	}
	if err != nil {
		return nil, err
	}
	acked := make([]string, 0, len(batch.Completions))
	for _, c := range batch.Completions {
		// An old origin on the same session may still be delivering after
		// Engine reassignment; only the reporting assignment must be current.
		// A missing/foreign origin is discarded without creating a receipt.
		_, err = tx.ExecContext(ctx, `INSERT INTO manager_process_completions(workspace_id,session_id,process_id,origin_turn_id,outcome,exit_code,next_attempt_at)
 SELECT t.workspace_id,t.session_id,$3,t.id,$5,$6,CASE WHEN i.seq>$4 AND t.status<>'canceled' THEN now() END
 FROM manager_turns t JOIN manager_inputs i ON (i.session_id,i.id)=(t.session_id,t.input_id)
 WHERE t.session_id=$1 AND t.id=$2 ON CONFLICT(session_id,process_id) DO NOTHING`,
			session, c.OriginTurnID, c.ProcessID, stopSeq, c.Outcome, c.ExitCode)
		if err != nil {
			return nil, err
		}
		acked = append(acked, c.ProcessID)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return acked, nil
}

type pendingProcessKey struct {
	session, process string
}

const processReceiptRetry = 2 * time.Second

// ReconcileProcessCompletions runs independently of Runner/Engine lifetime.
// A waiting confirmation or handoff leaves only a durable pending decision.
func (s *Store) ReconcileProcessCompletions(ctx context.Context) error {
	keys, err := s.dueProcessCompletions(ctx)
	if err != nil {
		return err
	}
	var failures error
	for _, key := range keys {
		if ctx.Err() != nil {
			return errors.Join(failures, ctx.Err())
		}
		// One slow authorization must not consume the entire maintenance
		// pass; postpone that exact pending receipt and try the other keys.
		item, cancel := context.WithTimeout(ctx, 2*time.Second)
		e := s.reconcileProcessCompletion(item, key)
		cancel()
		if e != nil {
			if ctx.Err() == nil {
				e = errors.Join(e, s.postponeProcessCompletion(ctx, key))
			}
			failures = errors.Join(failures, e)
		}
	}
	return failures
}

func (s *Store) dueProcessCompletions(ctx context.Context) ([]pendingProcessKey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT session_id,process_id FROM manager_process_completions
 WHERE next_attempt_at<=now() ORDER BY next_attempt_at,session_id,process_id LIMIT 16`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err is checked below.
	var keys []pendingProcessKey
	for rows.Next() {
		var key pendingProcessKey
		if err = rows.Scan(&key.session, &key.process); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (s *Store) postponeProcessCompletion(ctx context.Context, key pendingProcessKey) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE manager_process_completions SET next_attempt_at=now()+$3*interval '1 second'
 WHERE session_id=$1 AND process_id=$2 AND next_attempt_at<=now()`, key.session, key.process, processReceiptRetry.Seconds())
	return err
}

func (s *Store) reconcileProcessCompletion(ctx context.Context, key pendingProcessKey) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit decides success.
	// Same lock order as receipt admission. An unassigned session can still
	// be resumed; the newly queued input, not this receipt, earns a lease.
	var session string
	err = tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE id=$1 FOR UPDATE SKIP LOCKED`, key.session).Scan(&session)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	c := service.ProcessCompletion{ProcessID: key.process}
	err = tx.QueryRowContext(ctx, `SELECT origin_turn_id,outcome,exit_code FROM manager_process_completions
 WHERE session_id=$1 AND process_id=$2 AND next_attempt_at<=now() FOR UPDATE`, key.session, key.process).Scan(&c.OriginTurnID, &c.Outcome, &c.ExitCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	wait, err := resumeProcessCompletion(ctx, tx, session, c)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE manager_process_completions SET next_attempt_at=
 CASE WHEN $3 THEN now()+$4*interval '1 second' END WHERE session_id=$1 AND process_id=$2`,
		key.session, key.process, wait, processReceiptRetry.Seconds())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func resumeProcessCompletion(ctx context.Context, tx *sql.Tx, session string, c service.ProcessCompletion) (bool, error) {
	src := processCompletionOrigin{session: session}
	var chat bool
	err := tx.QueryRowContext(ctx, `SELECT s.workspace_id,COALESCE(s.conversation_id::text,''),i.id,t.status,s.mode='chat',COALESCE(co.web_group_id IS NOT NULL OR co.channel_chat_type='group',false)
 FROM manager_turns t JOIN manager_sessions s ON s.id=t.session_id JOIN manager_inputs i ON i.id=t.input_id
 JOIN platform_agents a ON a.id=s.agent_id
 LEFT JOIN manager_conversations co ON co.id=s.conversation_id LEFT JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE t.id=$1 AND s.id=$2 AND s.lifecycle='active' AND s.card_released_at IS NULL AND COALESCE(co.lifecycle,p.lifecycle)='active'
 AND i.seq>s.stop_input_seq AND s.stop_revision=s.applied_stop_revision AND t.status<>'canceled'
 AND manager_execution_epoch_matches(i.id,a.admission_epoch)
 AND i.work_assignment_id IS NULL AND i.notification_id IS NULL AND NOT i.retired_legacy_work
 AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=i.human_request_id AND h.state='revised')`,
		c.OriginTurnID, session).Scan(&src.workspace, &src.conversation, &src.input, &src.status, &chat, &src.group)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil // No continuation authority; the receipt is still retained.
	}
	if err != nil {
		return false, err
	}
	if src.status == "running" || src.status == "stopping" {
		return true, nil
	}
	keep, wait, err := bindProcessCompletionCard(ctx, tx, &src)
	if err != nil || wait || !keep {
		return wait, err
	}
	eligible := "manager_runtime_input_actor_allowed(i.id)"
	if chat {
		eligible += " AND " + cardChatExecutionSource
	}
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT `+eligible+` FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=$1`, src.input).Scan(&allowed)
	if err != nil || !allowed {
		return false, err
	}
	return false, queueProcessCompletion(ctx, tx, src, c)
}

// Existing turn-to-card bindings are the only anchor. Ambiguous multi-card
// inputs are not reassigned to the latest card. Hold the original card lock
// until enqueue so handoff and confirmation decisions have one order.
func bindProcessCompletionCard(ctx context.Context, tx *sql.Tx, src *processCompletionOrigin) (keep, wait bool, err error) {
	var ambiguous bool
	err = tx.QueryRowContext(ctx, `WITH matched AS (
 SELECT b.task_id,b.edition FROM manager_task_card_inputs b JOIN manager_inputs i ON b.input_id=i.id
 JOIN manager_sessions s ON s.id=i.session_id
 WHERE i.id=$1 AND (COALESCE(s.task_id,i.focus_task_id) IS NULL OR b.task_id=COALESCE(s.task_id,i.focus_task_id))
 ), candidate AS (SELECT * FROM matched ORDER BY task_id LIMIT 1)
 SELECT COALESCE((SELECT task_id::text FROM candidate),''),COALESCE((SELECT edition FROM candidate),0),
 (SELECT count(*)>1 FROM matched) OR (NOT EXISTS(SELECT FROM candidate) AND
  EXISTS(SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=COALESCE(s.task_id,i.focus_task_id)
  WHERE i.id=$1 AND k.card_title IS NOT NULL))`, src.input).Scan(&src.card.ID, &src.card.Edition, &ambiguous)
	if err != nil || ambiguous {
		return false, false, err
	}
	if src.card.ID == "" {
		return true, false, nil
	}
	var current, valid bool
	err = tx.QueryRowContext(ctx, `SELECT k.card_edition=$2 AND ed.state IN ('working','awaiting_files','review'),
 COALESCE(ex.id,k.source_chat_session_id) IS NOT DISTINCT FROM $3::uuid
 FROM manager_tasks k JOIN manager_task_card_editions ed ON (ed.task_id,ed.edition)=(k.id,$2)
 LEFT JOIN manager_sessions ex ON ex.task_id=k.id AND ex.card_released_at IS NULL
 WHERE k.id=$1 FOR UPDATE OF k`, src.card.ID, src.card.Edition, src.session).Scan(&current, &valid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil || !current || !valid {
		return false, false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_task_card_handoffs WHERE task_id=$1 AND state IN ('preparing','safe'))
 OR EXISTS(SELECT FROM manager_human_requests h WHERE h.card_task_id=$1 AND h.card_gate_released_at IS NULL
 AND (h.state IN ('preparing','pending','blocked','revised') OR (h.state='approved' AND EXISTS(
 SELECT FROM manager_inputs q WHERE q.id=h.resume_input_id AND q.status IN ('queued','started')))))`, src.card.ID).Scan(&wait)
	return true, wait, err
}

func queueProcessCompletion(ctx context.Context, tx *sql.Tx, src processCompletionOrigin, c service.ProcessCompletion) error {
	_, err := tx.ExecContext(ctx, `UPDATE manager_process_completions p
 SET reply_origin_input_id=CASE WHEN s.mode='chat' AND `+ordinaryChatSource+` THEN i.id ELSE prev.reply_origin_input_id END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 LEFT JOIN manager_process_completions prev ON (prev.session_id,prev.process_id)=(i.session_id,i.process_completion_id)
 WHERE i.id=$3 AND (p.session_id,p.process_id)=($1,$2)`, src.session, c.ProcessID, src.input)
	if err != nil {
		return err
	}
	var seq int64
	err = tx.QueryRowContext(ctx, "UPDATE manager_sessions SET last_input_seq=last_input_seq+1 WHERE id=$1 RETURNING last_input_seq", src.session).Scan(&seq)
	if err != nil {
		return err
	}
	text := processCompletionPrompt(c)
	if src.group && src.card.ID == "" {
		// The isolated group wake does not get the previous native transcript.
		// Carry only the verified origin request, never old tool output.
		var original string
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE((
 SELECT text FROM manager_inputs WHERE id=manager_admitted_chat_source($1) OR (id=$1 AND source_kind='user') ORDER BY seq LIMIT 1
 ),'')`, src.input).Scan(&original); err != nil {
			return err
		}
		if original != "" {
			text = prompts.Fill("input/batch", map[string]string{"history": original, "current_message": text})
		}
	}
	id := service.NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,
 trigger_event_id,admission_epoch,web_group_member_epoch,delegated_from_input_id,card_handoff_id,seq,text,source_kind,delivery_mode,trigger_agent_loop,
 context_state,focus_task_id,process_completion_id)
 SELECT $2,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,trigger_event_id,admission_epoch,
 web_group_member_epoch,delegated_from_input_id,card_handoff_id,$3,$4,'system','queue',true,'pending',$5,$6 FROM manager_inputs WHERE id=$1`,
		src.input, id, seq, text, nullID(src.card.ID), c.ProcessID)
	if err != nil {
		return err
	}
	if src.card.ID != "" {
		if _, err = tx.ExecContext(ctx, "INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3)", id, src.card.ID, src.card.Edition); err != nil {
			return err
		}
	}
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Session: src.session, Conversation: src.conversation}}
	in, err := st.Input(id)
	if err != nil {
		return err
	}
	return st.Event("input.updated", &id, nil, service.InputFields(in))
}

func processCompletionPrompt(c service.ProcessCompletion) string {
	v := map[string]string{"process_id": c.ProcessID}
	outcome := map[string]string{"succeeded": "成功", "failed": "失败", "timed_out": "超时", "cancelled": "已取消"}[c.Outcome]
	if outcome == "" {
		return prompts.Fill("input/bash-completion-unknown", v)
	}
	v["outcome"], v["exit_code"] = outcome, ""
	if c.ExitCode != nil {
		v["exit_code"] = fmt.Sprintf("（退出码 %d）", *c.ExitCode)
	}
	return prompts.Fill("input/bash-completion", v)
}
