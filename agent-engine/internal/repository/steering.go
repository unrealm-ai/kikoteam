package repository

import (
	"context"
	"database/sql"
	"errors"
)

// ClaimSteering joins one input to the active Turn. Task reports always get
// their own Turn, including reports accepted with the legacy steer mode.
func (s *Store) ClaimSteering(ctx context.Context, w Work, t Turn) (*Input, error) {
	var out *Input
	err := s.scopedTransaction(ctx, w, true, false, func(tx *sql.Tx) error {
		// Serialize the batch admission with channel binding reconfiguration,
		// matching the ordinary Claim path's lock order.
		if _, err := tx.ExecContext(ctx, `SELECT b.id FROM platform_channel_bindings b JOIN manager_conversations c ON c.channel_binding_id=b.id WHERE c.id=NULLIF($1,'')::uuid FOR SHARE OF b`, w.ConversationID); err != nil {
			return err
		}
		var restricted, valid bool
		err := tx.QueryRowContext(ctx, `SELECT r.input_id IS NOT NULL,
 s.required_actions='[]' AND manager_turn_accepts_tool_calls($2)
 AND s.active_turn_id=$2 AND s.stop_revision=s.applied_stop_revision AND s.lifecycle='active'
 AND COALESCE(c.lifecycle,sp.lifecycle)='active' AND a.enabled AND root.work_submission_id IS NULL
 AND NOT EXISTS(SELECT FROM manager_human_requests h JOIN manager_inputs origin ON origin.id=h.authority_input_id
 WHERE h.id=root.human_request_id AND origin.work_submission_id IS NOT NULL)
 AND root.source_kind<>'task_report' AND manager_execution_epoch_matches(root.id,a.admission_epoch)
 AND CASE WHEN r.input_id IS NULL THEN manager_runtime_input_actor_allowed(root.id) ELSE manager_human_chat_input_allowed(root.id) END
 FROM manager_sessions s LEFT JOIN manager_conversations c ON c.id=s.conversation_id
 LEFT JOIN manager_task_spaces sp ON sp.id=s.task_space_id JOIN platform_agents a ON a.id=s.agent_id
 JOIN manager_inputs root ON root.id=$3 AND root.session_id=s.id
 LEFT JOIN manager_human_chat_inputs r ON r.input_id=root.id WHERE s.id=$1`, w.SessionID, t.ID, t.Input.ID).Scan(&restricted, &valid)
		if err != nil || !valid {
			return err
		}
		v := Input{}
		err = tx.QueryRowContext(ctx, `WITH head AS (
 SELECT i.* FROM manager_inputs i WHERE i.session_id=$1 AND i.status='queued' AND i.trigger_agent_loop ORDER BY i.seq LIMIT 1
 )
 SELECT i.id,i.seq,i.text,COALESCE(i.submitted_by::text,''),i.channel_principal_id,
 CASE WHEN i.trigger_event_id IS NOT NULL THEN 'trigger' WHEN platform_is_workspace_mcp(i.submitted_by) THEN 'workspace_mcp' WHEN i.channel_principal_id IS NULL THEN 'web' ELSE 'channel' END,i.context_state IS NOT NULL,i.created_at
 FROM head i JOIN manager_inputs root ON root.id=$2 JOIN platform_agents a ON a.id=$3
 LEFT JOIN manager_human_chat_inputs restricted ON restricted.input_id=i.id
 WHERE i.delivery_mode='steer' AND i.source_kind<>'task_report'
 AND i.confirmation_request_id IS NULL AND i.human_request_id IS NULL AND i.work_submission_id IS NULL
 AND i.trigger_event_id IS NOT DISTINCT FROM root.trigger_event_id AND i.submitted_by IS NOT DISTINCT FROM root.submitted_by
 AND i.channel_principal_id IS NOT DISTINCT FROM root.channel_principal_id AND i.channel_generation IS NOT DISTINCT FROM root.channel_generation
 AND manager_execution_epoch_matches(i.id,a.admission_epoch) AND manager_chat_admission_matches(root.id,i.id) AND (restricted.input_id IS NOT NULL)=$4
 AND ($4 OR manager_runtime_input_actor_allowed(i.id))`, w.SessionID, t.Input.ID, w.AgentID, restricted).Scan(&v.ID, &v.Seq, &v.Text, &v.SubmittedBy, &v.ChannelPrincipalID, &v.PrincipalType, &v.NeedsContextReceipt, &v.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		admitted, err := prepareInputBatch(ctx, tx, w, &v, t.ID, true, restricted)
		if err != nil || !admitted {
			return err
		}
		out = &v
		return nil
	})
	return out, err
}

// ReturnSteering requires positive evidence: either native submission was
// never attempted, explicitly rejected, or removed before consumption.
func (s *Store) ReturnSteering(ctx context.Context, w Work, t Turn, input string) error {
	return s.transaction(ctx, w, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE manager_inputs SET status='queued',turn_id=NULL,started_at=NULL,context_state='pending',batch_input_id=NULL WHERE (id=$1 OR batch_input_id=$1) AND turn_id=$2 AND status='started' AND context_state IS DISTINCT FROM 'committed' AND seq>(SELECT stop_input_seq FROM manager_sessions WHERE id=$3) RETURNING id`, input, t.ID, w.SessionID)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit close below.
		var ids []string
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range ids {
			if err = inputEvent(ctx, tx, w, id, ""); err != nil {
				return err
			}
		}
		return nil
	})
}
