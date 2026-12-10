package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// prepareBatch is called while holding the session lock. The trigger owns the
// execution authority; preceding context rows retain their own durable identity.
func prepareBatch(ctx context.Context, tx *sql.Tx, w Work, input *Input, turn string) error {
	_, err := prepareInputBatch(ctx, tx, w, input, turn, false, false)
	return err
}

// Steering verifies only the chosen batch. Confirmation-only input is kept
// out of both ordinary batches and the unrelated history of prior inputs.
func prepareInputBatch(ctx context.Context, tx *sql.Tx, w Work, input *Input, turn string, steer, restricted bool) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,text,source_kind,attachments,card_control_supplement,
 CASE WHEN NOT $7 THEN true WHEN $8 THEN manager_human_chat_input_allowed(id)
 ELSE (chat_admission_snapshot IS NOT NULL OR admission_epoch=(SELECT admission_epoch FROM manager_inputs root WHERE root.id=$6))
 AND manager_runtime_input_admission_allowed(id) END AS eligible
 FROM manager_inputs WHERE session_id=$1 AND status='queued' AND seq<=$2
 AND (NOT $7 OR CASE WHEN $8 THEN id=$6 ELSE NOT EXISTS(SELECT FROM manager_human_chat_inputs h WHERE h.input_id=manager_inputs.id) END)
 AND (NOT EXISTS(SELECT 1 FROM manager_human_dm_context h WHERE h.input_id=manager_inputs.id)
 OR (channel_principal_id=(SELECT channel_principal_id FROM manager_inputs root WHERE root.id=$6)
 AND admission_epoch=(SELECT admission_epoch FROM manager_inputs root WHERE root.id=$6)
 AND manager_runtime_input_actor_allowed(manager_inputs.id))) AND (($5::uuid IS NOT NULL AND work_submission_id=$5) OR ($5 IS NULL AND work_submission_id IS NULL AND (($4::uuid IS NOT NULL AND human_request_id=$4) OR ($4 IS NULL AND human_request_id IS NULL AND
 (($3::uuid IS NULL AND confirmation_request_id IS NULL) OR confirmation_request_id=$3))))) ORDER BY seq`, w.SessionID, input.Seq, input.ConfirmationRequestID, input.HumanRequestID, input.WorkSubmissionID, input.ID, steer, restricted)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit close below preserves iteration errors.
	var ids, texts, supplements []string
	for rows.Next() {
		var id, text, kind string
		var attachments []byte
		var eligible, supplement bool
		if err = rows.Scan(&id, &text, &kind, &attachments, &supplement, &eligible); err != nil {
			return false, err
		}
		if !eligible {
			// Leave the unconsumed batch for normal queue revalidation.
			return false, rows.Close()
		}
		ids = append(ids, id)
		if supplement {
			supplements = append(supplements, id)
		}
		if kind != "user" && !strings.HasPrefix(text, "[系统消息]") {
			text = "[系统消息]" + text
		}
		var image bool
		text, image, err = renderInputAttachments(text, attachments)
		if err != nil {
			return false, err
		}
		if id == input.ID {
			input.HasImageReference = image
		}
		texts = append(texts, text)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return false, err
	}
	if steer && (len(ids) == 0 || ids[len(ids)-1] != input.ID) {
		return false, nil
	}
	input.Text = strings.Join(texts, "\n\n")
	if len(texts) > 1 {
		input.Text = prompts.Fill("input/batch", map[string]string{"history": strings.Join(texts[:len(texts)-1], "\n\n"), "current_message": texts[len(texts)-1]})
	}
	input.NeedsContextReceipt = true
	for _, id := range ids {
		if _, err = tx.ExecContext(ctx, `UPDATE manager_inputs SET status='started',started_at=now(),turn_id=$2,batch_input_id=$3,context_state='pending' WHERE id=$1`, id, turn, input.ID); err != nil {
			return false, err
		}
		if err = inputEvent(ctx, tx, w, id, turn); err != nil {
			return false, err
		}
	}
	if len(supplements) != 0 {
		if err = applyAdmittedWebCardComments(ctx, tx, supplements); err != nil {
			return false, err
		}
	}
	return true, nil
}

// A Web comment is a timeline entry until its input is admitted. A rejected or
// canceled comment cannot leak into a later authorized task-card snapshot.
func applyAdmittedWebCardComments(ctx context.Context, tx *sql.Tx, ids []string) error {
	_, err := tx.ExecContext(ctx, `WITH additions AS (
 SELECT b.task_id,b.edition,string_agg(c.body,chr(10) ORDER BY i.seq) AS body
 FROM manager_inputs i
 JOIN manager_task_card_comments c ON c.queued_input_id=i.id AND NOT c.held_for_confirmation
 JOIN manager_task_card_inputs b ON b.input_id=i.id AND b.task_id=c.task_id
 JOIN manager_tasks k ON k.id=b.task_id AND k.card_edition=b.edition
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(b.task_id,b.edition)
 WHERE i.id=ANY($1::uuid[]) AND i.status='started' AND i.card_control_supplement AND i.focus_task_id=c.task_id
 AND manager_runtime_input_actor_allowed(i.id)
 AND position(chr(10)||c.body||chr(10) IN chr(10)||e.requirements||chr(10))=0
 GROUP BY b.task_id,b.edition
)
 UPDATE manager_task_card_editions e SET requirements=concat_ws(chr(10),NULLIF(e.requirements,''),a.body)
 FROM additions a WHERE (e.task_id,e.edition)=(a.task_id,a.edition)`, ids)
	return err
}

// Positive absence permits retry of context data, but never automatically
// replays the user's failed execution request or an uncertain native submission.
func returnAbsentContext(ctx context.Context, tx *sql.Tx, w Work, turn string) error {
	rows, err := tx.QueryContext(ctx, `UPDATE manager_inputs SET status='queued',turn_id=NULL,batch_input_id=NULL,started_at=NULL,finished_at=NULL,context_state='pending' WHERE turn_id=$1 AND NOT trigger_agent_loop AND context_state='absent' RETURNING id`, turn)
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
}
