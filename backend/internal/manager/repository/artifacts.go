package repository

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func (s *Store) publishArtifact(ctx context.Context, tx *sql.Tx, src workSource, p string, card cardBinding) (service.Artifact, error) {
	var a service.Artifact
	pScope, err := loadWorkProjectScope(ctx, tx, src.session)
	if err != nil {
		return a, err
	}
	data, err := service.ReadWorkFile(s.RuntimeRoot, src.workspace, src.agent, pScope.conversation, pScope.space, pScope.task, p, pScope.session)
	if err != nil {
		return a, err
	}
	return s.recordArtifact(ctx, tx, src.workspace, src.turn, p, data, card)
}

func (s *Store) recordArtifact(ctx context.Context, tx *sql.Tx, workspace, turn, p string, data []byte, card cardBinding) (service.Artifact, error) {
	var a service.Artifact
	if s.WorkAssets == nil {
		return a, service.Fail("artifacts_unavailable", 503, "产物存储不可用")
	}
	var err error
	a.Version, err = s.WorkAssets.PutWorkFile(ctx, workspace, data)
	if err != nil {
		return a, err
	}
	a.Name = path.Base(p)
	a.Size = int64(len(data))
	a.MediaType = http.DetectContentType(data)
	if card.ID != "" {
		err = tx.QueryRowContext(ctx, `SELECT f.id FROM manager_task_card_artifacts ca JOIN manager_task_artifacts f ON f.id=ca.artifact_id
 WHERE ca.task_id=$1 AND ca.edition=$2 AND f.name=$3 AND f.version=$4 ORDER BY f.created_at,f.id LIMIT 1`, card.ID, card.Edition, a.Name, a.Version).Scan(&a.ID)
		if err == nil {
			return a, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return a, err
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6)
 ON CONFLICT(turn_id,path,version) DO UPDATE SET path=EXCLUDED.path RETURNING id`, turn, p, a.Name, a.MediaType, a.Version, a.Size).Scan(&a.ID)
	return a, err
}

func turnArtifacts(ctx context.Context, tx *sql.Tx, turn string) ([]service.Artifact, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,version,name,media_type,size_bytes FROM manager_task_artifacts WHERE turn_id=$1 ORDER BY created_at,id`, turn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration errors are returned.
	out := []service.Artifact{}
	for rows.Next() {
		var a service.Artifact
		if err := rows.Scan(&a.ID, &a.Version, &a.Name, &a.MediaType, &a.Size); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Only a query from a live channel user can offer a prior result for resending.
func (s *Store) OfferArtifacts(ctx context.Context, scope service.DelegationScope, turn string) ([]service.Artifact, error) {
	if scope.ReportOnly || scope.Channel == nil {
		return nil, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit or the operational error owns the result.
	var chatTurn string
	err = tx.QueryRowContext(ctx, `SELECT t.id`+delegationFrom+` AND EXISTS (SELECT FROM manager_turns src JOIN manager_sessions ss ON ss.id=src.session_id
 JOIN manager_tasks k ON k.id=ss.task_id JOIN manager_inputs auth ON auth.id=src.input_id
 WHERE src.id=$5 AND src.status IN ('completed','failed','interrupted','canceled') AND k.source_chat_session_id=s.id AND ss.conversation_id=s.conversation_id
 AND manager_input_actor_allowed(auth.id) AND auth.channel_principal_id=$6 AND auth.channel_generation=$7)
 AND EXISTS(SELECT FROM manager_channel_inbox n WHERE n.input_id=$8 AND n.conversation_id=s.conversation_id AND n.principal_id=$6)`,
		scope.Identity.SessionID, scope.Identity.EngineID, scope.Identity.AssignmentID, scope.Identity.Generation, turn, scope.ActorID, scope.Channel.Generation, scope.InputID).Scan(&chatTurn)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a, err := turnArtifacts(ctx, tx, turn)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_artifact_offers SELECT $1,$2,id FROM manager_task_artifacts WHERE turn_id=$3 ON CONFLICT DO NOTHING`, chatTurn, scope.InputID, turn)
	if err != nil {
		return nil, err
	}
	return a, tx.Commit()
}

var artifactSelectionTurn = `SELECT t.id` + delegationFrom + `
 AND i.channel_principal_id=$5 AND i.channel_generation=$6 AND ` + delegationTurnOwnership + `
 AND ` + pinnedDelegatingInput("$7")

// A handoff may write into a different execution conversation. The original
// destination only receives that task's published Card files in the reported
// source Input's edition, falling back to the immutable handoff edition for
// historical inputs with no Card input row.
const reportedHandoffArtifact = `(task.card_handoff_execution AND EXISTS(
 SELECT FROM manager_task_card_handoffs h JOIN manager_task_card_artifacts ca
  ON ca.task_id=h.task_id AND ca.artifact_id=f.id AND ca.edition=COALESCE((
   SELECT bound.edition FROM manager_task_card_inputs bound WHERE bound.input_id=r.source_input_id AND bound.task_id=h.task_id
  ),h.edition)
 WHERE h.task_id=task.task_id AND h.destination_session_id=task.id AND h.state='committed'))`

// Use the same eligible set for selection and its recovery list. The active
// source is verified in the same query snapshot as the candidate rows.
// $8 enables an exact, explicitly requested historical chat artifact, never
// enumeration from recovery. Its owner is attested by the original user turn.
var artifactSelectionScope = `WITH active AS (` + artifactSelectionTurn + `),
 eligible AS (
 SELECT f.id AS artifact_id,n.id AS inbox_id,NULL::uuid AS report_id
 FROM active JOIN manager_task_artifacts f ON f.turn_id=active.id
 JOIN manager_channel_inbox n ON n.input_id=$7 AND n.conversation_id=(SELECT conversation_id FROM manager_sessions WHERE id=$1)
 WHERE n.principal_id=$5 AND n.connection_generation=$6 AND manager_ordinary_chat_source(n.input_id)
 UNION ALL SELECT f.id,n.id,NULL::uuid
 FROM active JOIN manager_task_artifacts f ON f.turn_id=active.id
 JOIN manager_inputs completion ON completion.id=$7 AND completion.session_id=$1 AND completion.turn_id=active.id
 JOIN manager_process_completions p ON (p.session_id,p.process_id)=(completion.session_id,completion.process_completion_id)
 JOIN manager_channel_inbox n ON n.input_id=p.reply_origin_input_id
 JOIN manager_sessions chat ON chat.id=completion.session_id AND chat.conversation_id=n.conversation_id
 WHERE n.principal_id=$5 AND n.connection_generation=$6 AND n.status='accepted'
 AND manager_ordinary_chat_source(n.input_id) AND manager_runtime_input_actor_allowed(n.input_id)
 UNION ALL SELECT f.id,n.id,NULL::uuid
 FROM active JOIN manager_task_artifacts f ON f.id=$8::uuid
 JOIN manager_turns src ON src.id=f.turn_id AND src.session_id=$1
 JOIN manager_inputs owner ON owner.id=src.input_id
 JOIN manager_channel_inbox original ON original.input_id=owner.id
 JOIN manager_channel_inbox n ON n.input_id=$7 AND n.conversation_id=original.conversation_id
 JOIN manager_sessions chat ON chat.id=$1 AND chat.conversation_id=n.conversation_id
 WHERE src.status='completed' AND src.turn_no<(SELECT turn_no FROM manager_turns WHERE id=active.id)
 AND owner.session_id=chat.id AND owner.channel_principal_id=$5 AND owner.channel_generation=$6
 AND original.principal_id=$5 AND original.connection_generation=$6 AND original.status='accepted'
 AND n.principal_id=$5 AND n.connection_generation=$6 AND n.status='accepted'
 AND (n.binding_id,n.external_tenant_id,n.external_chat_id,n.chat_type,n.thread_id)
     IS NOT DISTINCT FROM (original.binding_id,original.external_tenant_id,original.external_chat_id,original.chat_type,original.thread_id)
 AND manager_ordinary_chat_input(owner.id) AND manager_ordinary_chat_source(n.input_id)
 AND NOT EXISTS(SELECT FROM manager_inputs u WHERE u.turn_id=src.id AND u.context_state='committed'
   AND u.source_kind='user' AND (u.channel_principal_id IS DISTINCT FROM owner.channel_principal_id
     OR u.channel_generation IS DISTINCT FROM owner.channel_generation))
 UNION ALL SELECT ra.artifact_id,n.id AS inbox_id,r.id AS report_id
 FROM active JOIN manager_inputs received ON received.turn_id=active.id
 JOIN manager_task_reports r ON r.id=received.report_id AND r.target_input_id=received.id AND r.status='admitted'
 JOIN manager_report_artifacts ra ON ra.report_id=r.id
 JOIN manager_task_artifacts f ON f.id=ra.artifact_id AND f.turn_id=r.source_turn_id
 JOIN manager_sessions chat ON chat.id=received.session_id AND r.target_session_id=chat.id AND r.workspace_id=chat.workspace_id AND received.workspace_id=chat.workspace_id
 JOIN manager_inputs origin ON origin.id=r.source_input_id AND origin.workspace_id=chat.workspace_id AND origin.turn_id=f.turn_id
 JOIN manager_sessions task ON task.id=origin.session_id AND task.workspace_id=chat.workspace_id
 JOIN manager_tasks k ON k.id=task.task_id AND k.workspace_id=chat.workspace_id
 JOIN manager_channel_inbox n ON n.input_id=k.source_chat_input_id AND n.status='accepted'
 WHERE received.source_kind='task_report' AND (received.id=(SELECT input_id FROM manager_turns WHERE id=active.id) OR received.context_state='committed')
 AND chat.id=$1 AND k.source_chat_session_id=chat.id AND k.conversation_id=chat.conversation_id
 AND (task.conversation_id=chat.conversation_id OR ` + reportedHandoffArtifact + `)
 AND n.conversation_id=chat.conversation_id AND n.principal_id=$5 AND n.connection_generation=$6
 AND COALESCE(manager_admitted_task_report_live(received.id),
     manager_input_actor_allowed(origin.id) AND manager_channel_actor_allowed(n.principal_id,n.conversation_id,n.connection_generation))
 UNION ALL SELECT o.artifact_id,n.id,NULL::uuid
 FROM active JOIN manager_artifact_offers o ON o.chat_turn_id=active.id
 JOIN manager_channel_inbox n ON n.input_id=o.input_id JOIN manager_inputs u ON u.id=o.input_id
 JOIN manager_task_artifacts f ON f.id=o.artifact_id JOIN manager_turns src ON src.id=f.turn_id
 JOIN manager_inputs auth ON auth.id=src.input_id JOIN manager_sessions task ON task.id=src.session_id
 JOIN manager_tasks k ON k.id=task.task_id
 WHERE o.input_id=$7 AND n.principal_id=$5 AND n.connection_generation=$6 AND u.source_kind='user'
 AND src.status IN ('completed','failed','interrupted','canceled') AND k.source_chat_session_id=$1
 AND task.conversation_id=n.conversation_id AND auth.channel_principal_id=$5 AND auth.channel_generation=$6
 AND manager_input_actor_allowed(auth.id))
 `

func artifactSelectionScopeArgs(scope service.DelegationScope) []any {
	id := scope.Identity
	return []any{id.SessionID, id.EngineID, id.AssignmentID, id.Generation, scope.ActorID, scope.Channel.Generation, scope.InputID}
}

func artifactSelectionRecovery(ctx context.Context, tx *sql.Tx, args []any, original error) error {
	rows, err := tx.QueryContext(ctx, artifactSelectionScope+`
 SELECT a.id,a.name FROM manager_task_artifacts a JOIN (SELECT DISTINCT artifact_id FROM eligible) x ON x.artifact_id=a.id
 ORDER BY a.created_at,a.id LIMIT 32`, append(args, nil)...)
	if err != nil {
		return original
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Recovery is optional; the original failure is authoritative.
	var candidates []service.ArtifactSelectionCandidate
	for rows.Next() {
		var candidate service.ArtifactSelectionCandidate
		if err := rows.Scan(&candidate.ID, &candidate.Name); err != nil {
			return original
		}
		candidates = append(candidates, candidate)
	}
	if rows.Err() != nil || len(candidates) == 0 {
		return original
	}
	return &service.ArtifactSelectionError{Err: original, Candidates: candidates}
}

func (s *Store) SelectArtifacts(ctx context.Context, scope service.DelegationScope, ids []string) (any, error) {
	files := make([]service.FileRef, 0, len(ids))
	for _, id := range ids {
		files = append(files, service.FileRef{Kind: service.FileArtifact, ID: id})
	}
	return s.selectReplyFiles(ctx, scope, files, true)
}

func (s *Store) AttachReplyFiles(ctx context.Context, scope service.DelegationScope, files []service.FileRef) (any, error) {
	if scope.Channel == nil && !scope.Group && scope.WebGroup == nil {
		return s.attachWebReplyFiles(ctx, scope, files)
	}
	return s.selectReplyFiles(ctx, scope, files, false)
}

func (s *Store) selectReplyFiles(ctx context.Context, scope service.DelegationScope, files []service.FileRef, legacy bool) (any, error) {
	if scope.Channel == nil || len(files) == 0 || len(files) > 32 {
		return nil, service.Fail("invalid_artifact_selection", 400, "需要渠道回复和候选产物")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit or the operational error owns the result.
	args := artifactSelectionScopeArgs(scope)
	var chatTurn string
	err = tx.QueryRowContext(ctx, artifactSelectionTurn+` FOR SHARE OF s,t`, args...).Scan(&chatTurn)
	if err != nil {
		return nil, visibleError(err)
	}
	if err = ensureTurnToolCallsOpen(ctx, tx, chatTurn); err != nil {
		return nil, err
	}
	seen := map[service.FileRef]bool{}
	selected := make([]service.FileRef, 0, len(files))
	ids := make([]string, 0, len(files))
	for _, f := range files {
		if seen[f] {
			return nil, service.Fail("invalid_artifact_selection", 400, "候选文件不能重复")
		}
		if !f.Valid() || f.Kind != service.FileArtifact && f.Kind != service.FileProject {
			err = service.Fail("invalid_artifact_selection", 400, "回复仅可附送本轮可交付产物或当前项目中的文件")
			return nil, artifactSelectionRecovery(ctx, tx, args, err)
		}
		seen[f] = true
		a := f.ID
		if f.Kind == service.FileProject {
			if scope.ReportOnly {
				return nil, service.Fail("user_authorization_required", 403, "回报轮仅可附送已发布的获准产物")
			}
			item, e := s.publishArtifact(ctx, tx, workSource{workspace: scope.WorkspaceID, agent: scope.AgentID, turn: chatTurn, session: scope.Identity.SessionID}, f.Path, cardBinding{})
			if e != nil {
				return nil, e
			}
			a = item.ID
		}
		ids = append(ids, a)
		selected = append(selected, service.FileRef{Kind: service.FileArtifact, ID: a})
		var inbox string
		var report sql.NullString
		var prior any
		if !legacy && !scope.ReportOnly && f.Kind == service.FileArtifact {
			prior = a
		}
		// Each report retains its own original inbox even when multiple reports steer the same chat Turn.
		err = tx.QueryRowContext(ctx, artifactSelectionScope+`
 SELECT inbox_id,report_id FROM eligible WHERE artifact_id=$9 ORDER BY report_id NULLS FIRST LIMIT 1`,
			append(args, prior, a)...).Scan(&inbox, &report)
		if errors.Is(err, sql.ErrNoRows) {
			err = service.Fail("artifact_forbidden", 403, "产物不属于这次回复的候选清单")
			return nil, artifactSelectionRecovery(ctx, tx, args, err)
		}
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO manager_artifact_selections(chat_turn_id,artifact_id,inbox_id,report_id) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, chatTurn, a, inbox, report)
		if err != nil {
			return nil, err
		}
	}
	if legacy {
		return map[string]any{"status": "selected", "artifact_ids": ids}, tx.Commit()
	}
	return map[string]any{"status": "queued_for_reply", "files": selected}, tx.Commit()
}

const channelArtifactReplyCandidate = ` FROM manager_artifact_selections sel JOIN manager_task_artifacts a ON a.id=sel.artifact_id JOIN manager_turns reply ON reply.id=sel.chat_turn_id
 JOIN manager_channel_inbox n ON n.id=sel.inbox_id WHERE (reply.status='completed' OR (reply.status IN ('failed','interrupted') AND EXISTS (
 SELECT FROM platform_video_generations g JOIN manager_sessions s ON s.id=g.session_id WHERE g.input_id=reply.input_id AND g.task_id IS NULL AND g.status='ready' AND g.notified
 AND s.stop_revision=g.stop_revision AND a.turn_id=reply.id AND a.path='outputs/videos/'||g.id||'.mp4' AND a.version=g.asset_version)))
 AND NOT EXISTS(SELECT FROM manager_chat_intermediate_replies p WHERE p.turn_id=reply.id)
 AND NOT EXISTS(SELECT FROM manager_channel_deliveries d WHERE d.inbox_id=n.id AND d.kind='artifact:'||sel.chat_turn_id||':'||a.id)`

func (s *Store) materializeArtifactReplies(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT sel.chat_turn_id,sel.inbox_id,sel.artifact_id`+channelArtifactReplyCandidate+`
 ORDER BY row_number() OVER (PARTITION BY sel.chat_turn_id,sel.inbox_id ORDER BY sel.position),sel.position LIMIT 50`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit close checked below.
	type lane struct{ turn, inbox string }
	type item struct {
		lane
		artifact string
	}
	var pending []item
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.turn, &v.inbox, &v.artifact); err != nil {
			return errors.Join(err, rows.Close())
		}
		pending = append(pending, v)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var result error
	skipped := make(map[lane]bool)
	for _, v := range pending {
		if skipped[v.lane] {
			continue
		}
		if err = runChannelMaterializationItem(ctx, func(step context.Context) error {
			return s.materializeArtifactReply(step, v.turn, v.inbox, v.artifact)
		}); err != nil {
			s.channelLog(ctx, "channel.materialization_retry", "stage", "artifact", "inbox_id", v.inbox, "turn_id", v.turn, "artifact_id", v.artifact, "error_code", channelErrorCode(err))
			skipped[v.lane] = true
			result = errors.Join(result, err)
		}
	}
	return result
}

func (s *Store) materializeArtifactReply(ctx context.Context, turn, inbox, artifact string) error {
	// For ordinary completed turns, don't materialize a successor before the
	// predecessor has an outbox row. On a failed/interrupted Turn only its
	// eligible generated video can be projected.
	_, err := s.DB.ExecContext(ctx, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,content_format,artifact_id)
 SELECT gen_random_uuid(),n.id,n.binding_id,n.connection_generation,'artifact:'||sel.chat_turn_id||':'||a.id,'',
 CASE WHEN a.media_type IN ('image/png','image/jpeg','image/gif','image/webp') THEN 'image' ELSE 'file' END,a.id`+channelArtifactReplyCandidate+`
 AND (sel.chat_turn_id,sel.inbox_id,sel.artifact_id)=($1,$2,$3)
 AND (reply.status<>'completed' OR NOT EXISTS (
 SELECT FROM manager_artifact_selections prior WHERE prior.chat_turn_id=sel.chat_turn_id AND prior.inbox_id=sel.inbox_id AND prior.position<sel.position
 AND NOT EXISTS (SELECT FROM manager_channel_deliveries d WHERE d.inbox_id=prior.inbox_id AND d.kind='artifact:'||prior.chat_turn_id||':'||prior.artifact_id)))
 ON CONFLICT(inbox_id,kind) DO NOTHING`, turn, inbox, artifact)
	return err
}

func (s *Store) ReadDeliveryArtifact(ctx context.Context, id, lease string, content bool) (a service.Artifact, data []byte, err error) {
	if !service.ValidID(id) || !service.ValidID(lease) {
		return a, nil, service.Fail("lease_lost", 409, "投递身份无效")
	}
	var workspace string
	err = s.DB.QueryRowContext(ctx, `SELECT f.id,f.version,f.name,f.media_type,f.size_bytes,b.workspace_id FROM manager_channel_deliveries d
 JOIN manager_channel_inbox n ON n.id=d.inbox_id AND n.binding_id=d.binding_id AND n.connection_generation=d.connection_generation AND n.status='accepted'
 JOIN platform_channel_bindings b ON b.id=d.binding_id JOIN platform_agents a ON a.id=b.agent_id JOIN manager_task_artifacts f ON f.id=d.artifact_id
 JOIN manager_turns src ON src.id=f.turn_id AND src.workspace_id=b.workspace_id
 JOIN manager_artifact_selections sel ON sel.artifact_id=f.id AND sel.inbox_id=n.id AND d.kind='artifact:'||sel.chat_turn_id||':'||f.id
 LEFT JOIN manager_task_reports report ON report.id=sel.report_id AND report.workspace_id=b.workspace_id
  AND report.source_turn_id=src.id AND report.source_input_id=src.input_id AND report.status='admitted'
  AND (report.origin_chat_input_id IS NULL OR report.origin_chat_input_id=n.input_id)
  AND EXISTS(SELECT FROM manager_report_artifacts files WHERE files.report_id=report.id AND files.artifact_id=f.id)
 WHERE d.id=$1 AND d.lease_token=$2 AND d.status='sending' AND d.lease_until>now()
 AND (sel.report_id IS NULL OR report.id IS NOT NULL)
 AND COALESCE(manager_admitted_task_report_live(report.target_input_id),manager_runtime_input_actor_allowed(src.input_id))
 AND `+deliveryAllowedExpression, id, lease).Scan(&a.ID, &a.Version, &a.Name, &a.MediaType, &a.Size, &workspace)
	if err != nil {
		return a, nil, visibleError(err)
	}
	if content {
		if s.WorkAssets == nil {
			return a, nil, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
		}
		data, err = s.WorkAssets.GetWorkFile(ctx, workspace, a.Version, a.Size)
	}
	return
}
