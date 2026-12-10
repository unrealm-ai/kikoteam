package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// Web private replies are bound to the current owner's ordinary input or a
// database-authored report. Channel selection and its original Inbox stay separate.
var lockWebReplyArtifactTurn = `SELECT t.id` + delegationFrom + `
 AND t.status='running' AND c.web_user_id=$6 AND c.channel_binding_id IS NULL AND c.web_group_id IS NULL
 AND s.workspace_id=$7 AND c.id=$8 AND ` + delegationTurnOwnership + `
 AND ` + pinnedDelegatingInput("$5") + `
 AND EXISTS(SELECT FROM manager_inputs u WHERE u.id=$5 AND u.session_id=s.id AND u.submitted_by=$6
 AND (manager_ordinary_chat_source(u.id) OR u.source_kind='task_report' OR u.process_completion_id IS NOT NULL))
 FOR SHARE OF s,t`

const webReplyFileEligible = `SELECT EXISTS(
 SELECT FROM manager_task_artifacts f JOIN manager_turns origin ON f.turn_id=origin.id
 JOIN manager_inputs auth ON auth.id=origin.input_id
 WHERE f.id=$1 AND (
  (NOT $5 AND origin.session_id=$3 AND (origin.id=$2 OR origin.status='completed') AND auth.submitted_by=$4
   AND (CASE WHEN origin.id=$2 THEN manager_runtime_input_actor_allowed(auth.id)
        ELSE manager_input_actor_allowed(auth.id) END))
  OR EXISTS(
   SELECT FROM manager_task_reports r JOIN manager_report_artifacts item ON item.report_id=r.id AND item.artifact_id=f.id
   JOIN manager_inputs receipt ON receipt.id=r.target_input_id AND receipt.report_id=r.id AND receipt.turn_id=$2
     AND receipt.source_kind='task_report' AND r.status='admitted'
   JOIN manager_sessions chat ON chat.id=receipt.session_id AND chat.id=r.target_session_id
     AND chat.workspace_id=r.workspace_id AND receipt.workspace_id=chat.workspace_id
   JOIN manager_sessions task ON task.id=origin.session_id AND task.workspace_id=chat.workspace_id
   JOIN manager_tasks k ON k.id=task.task_id AND k.workspace_id=chat.workspace_id
   WHERE r.target_session_id=$3 AND r.source_turn_id=origin.id AND receipt.submitted_by=$4
   AND r.source_input_id=auth.id AND k.source_chat_session_id=chat.id AND k.conversation_id=chat.conversation_id
   AND (receipt.id=(SELECT input_id FROM manager_turns WHERE id=$2) OR receipt.context_state='committed')
   AND (task.conversation_id=chat.conversation_id OR ` + reportedHandoffArtifact + `)
   AND COALESCE(manager_admitted_task_report_live(receipt.id),manager_input_actor_allowed(auth.id)))
  OR (NOT $5 AND EXISTS(
   SELECT FROM manager_task_card_artifacts ca JOIN manager_tasks k ON k.id=ca.task_id
   JOIN manager_inputs request ON request.id=k.source_chat_input_id
   WHERE ca.artifact_id=f.id AND k.source_chat_session_id=$3 AND request.submitted_by=$4
   AND manager_ordinary_chat_input(request.id) AND manager_input_actor_allowed(auth.id)))))`

// Used by the private Web download and revise routes. The second branch keeps
// the existing built-in asynchronous video delivery behavior.
const webReplyArtifactVisible = `(EXISTS(
 SELECT FROM manager_web_reply_artifacts picked JOIN manager_turns delivery ON delivery.id=picked.chat_turn_id
 WHERE delivery.session_id=s.id AND picked.artifact_id=f.id AND delivery.finished_at IS NOT NULL)
 OR EXISTS(SELECT FROM manager_turns origin JOIN platform_video_generations g ON g.session_id=origin.session_id
 WHERE origin.id=f.turn_id AND origin.session_id=s.id AND g.notified AND g.status='ready'
 AND f.path='outputs/videos/'||g.id::text||'.mp4' AND f.version=g.asset_version
 AND NOT EXISTS(SELECT FROM manager_task_card_artifacts ca WHERE ca.artifact_id=f.id)))`

func (s *Store) attachWebReplyFiles(ctx context.Context, scope service.DelegationScope, files []service.FileRef) (any, error) {
	if len(files) == 0 || len(files) > 32 {
		return nil, service.Fail("invalid_artifact_selection", 400, "请选择 1 至 32 个要随回复发送的文件")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // The committed result or original error is authoritative.
	id := scope.Identity
	var turn string
	err = tx.QueryRowContext(ctx, lockWebReplyArtifactTurn, id.SessionID, id.EngineID, id.AssignmentID, id.Generation, scope.InputID, scope.ActorID, scope.WorkspaceID, scope.ConversationID).Scan(&turn)
	if err != nil {
		return nil, visibleError(err)
	}
	if err := ensureTurnToolCallsOpen(ctx, tx, turn); err != nil {
		return nil, err
	}
	seen := map[service.FileRef]bool{}
	selected := make([]service.FileRef, 0, len(files))
	for _, f := range files {
		if !f.Valid() || seen[f] || f.Kind != service.FileArtifact && f.Kind != service.FileProject {
			return nil, service.Fail("invalid_artifact_selection", 400, "只能附送获准的产物或当前项目文件，且不能重复")
		}
		seen[f] = true
		artifact := f.ID
		if f.Kind == service.FileProject {
			if scope.ReportOnly {
				return nil, service.Fail("user_authorization_required", 403, "回报轮仅可附送获准的产物")
			}
			item, err := s.publishArtifact(ctx, tx, workSource{workspace: scope.WorkspaceID, agent: scope.AgentID, turn: turn, session: id.SessionID}, f.Path, cardBinding{})
			if err != nil {
				return nil, err
			}
			artifact = item.ID
		} else if err := verifyWebReplyArtifact(ctx, tx, scope, turn, artifact); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO manager_web_reply_artifacts(chat_turn_id,artifact_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, turn, artifact); err != nil {
			return nil, err
		}
		selected = append(selected, service.FileRef{Kind: service.FileArtifact, ID: artifact})
	}
	return map[string]any{"status": "queued_for_reply", "files": selected}, tx.Commit()
}

func verifyWebReplyArtifact(ctx context.Context, tx *sql.Tx, scope service.DelegationScope, turn, artifact string) error {
	var eligible bool
	err := tx.QueryRowContext(ctx, webReplyFileEligible, artifact, turn, scope.Identity.SessionID, scope.ActorID, scope.ReportOnly).Scan(&eligible)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !eligible {
		return service.Fail("artifact_forbidden", 403, "产物不属于这次回复的可用范围")
	}
	return nil
}
