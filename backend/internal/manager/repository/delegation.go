package repository

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// The child already receives this card's artifacts through its task context.
// Forward only source attachments. Leave unknown references to normal admission.
func (s *Store) CardSourceAttachments(ctx context.Context, scope service.DelegationScope, task string, ids, paths []string) ([]string, []string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.id,f.path,EXISTS(
 SELECT FROM manager_inputs i WHERE i.session_id=k.source_chat_session_id AND i.submitted_by=$3 AND i.source_kind='user'
 AND i.attachments @> jsonb_build_array(jsonb_build_object('path',f.path)))
 FROM manager_tasks k JOIN manager_task_card_artifacts ca ON ca.task_id=k.id JOIN manager_task_artifacts f ON f.id=ca.artifact_id
 JOIN manager_inputs authority ON authority.id=$7
 WHERE k.id=$1 AND k.source_chat_session_id=$2 AND k.workspace_id=$4 AND (f.id::text=ANY($5::text[]) OR f.path=ANY($6::text[]))
 AND (authority.channel_principal_id IS NULL OR EXISTS(SELECT FROM manager_inputs original WHERE original.id=k.source_chat_input_id AND original.channel_principal_id=authority.channel_principal_id AND original.channel_generation=authority.channel_generation))`,
		task, scope.Identity.SessionID, scope.ActorID, scope.WorkspaceID, ids, paths, scope.InputID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close() //nolint:errcheck // Iteration errors checked below.
	sharedIDs, sharedPaths := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var id, path string
		var userFile bool
		if err := rows.Scan(&id, &path, &userFile); err != nil {
			return nil, nil, err
		}
		sharedIDs[id] = true
		sharedPaths[path] = !userFile
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return sharedIDs[id] }),
		slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return sharedPaths[path] }), rows.Err()
}

const delegationTables = ` FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id JOIN platform_agents a ON a.id=s.agent_id JOIN manager_turns t ON t.id=s.active_turn_id JOIN manager_inputs i ON i.id=t.input_id`
const delegationFrom = delegationTables + delegationFilter
const delegationFilter = ` WHERE manager_input_actor_allowed(i.id) AND NOT EXISTS(SELECT FROM manager_human_chat_inputs h WHERE h.input_id=i.id) AND s.id=$1 AND s.engine_id=$2 AND s.assignment_id=$3 AND s.generation=$4 AND s.mode='chat' AND s.lifecycle='active' AND c.lifecycle='active' AND a.enabled AND i.status='started' AND i.admission_epoch=a.admission_epoch AND (s.stop_revision=s.applied_stop_revision OR i.seq>s.stop_input_seq)`

const effectiveDelegatingInput = `COALESCE((SELECT u.id FROM manager_inputs u WHERE u.turn_id=t.id AND u.source_kind='user' AND u.trigger_agent_loop AND u.context_state='committed' ORDER BY u.seq DESC LIMIT 1),i.id)`

const delegationReportTask = `COALESCE((SELECT k.id::text FROM manager_task_reports r JOIN manager_inputs src ON src.id=r.source_input_id
 JOIN manager_sessions ex ON ex.id=src.session_id JOIN manager_tasks k ON k.id=ex.task_id
 WHERE i.source_kind='task_report' AND r.id=i.report_id AND r.target_input_id=i.id AND r.target_session_id=s.id AND r.workspace_id=s.workspace_id AND r.status='admitted'
 AND ex.mode='task' AND ex.workspace_id=s.workspace_id AND k.workspace_id=s.workspace_id AND k.source_chat_session_id=s.id AND k.trigger_id IS NULL),'')`

const chatIsGroup = `(c.web_group_id IS NOT NULL OR COALESCE(c.channel_chat_type='group',false))`

func (s *Store) DelegationSource(ctx context.Context, v service.DelegationIdentity) (service.DelegationScope, error) {
	out := service.DelegationScope{Identity: v}
	var principal *string
	var generation int64
	var webGroup bool
	err := s.DB.QueryRowContext(ctx, `SELECT s.workspace_id,COALESCE(i.submitted_by,i.channel_principal_id),s.conversation_id,s.agent_id,a.name,a.role,i.channel_principal_id,COALESCE(i.channel_generation,0),`+effectiveDelegatingInput+`,c.web_group_id IS NOT NULL,`+chatIsGroup+`,i.source_kind='task_report' AND NOT EXISTS(SELECT 1 FROM manager_inputs u WHERE u.turn_id=t.id AND u.source_kind='user' AND u.trigger_agent_loop AND u.context_state='committed'),`+delegationReportTask+delegationFrom, v.SessionID, v.EngineID, v.AssignmentID, v.Generation).Scan(&out.WorkspaceID, &out.ActorID, &out.ConversationID, &out.AgentID, &out.Name, &out.Role, &principal, &generation, &out.InputID, &webGroup, &out.Group, &out.ReportOnly, &out.ReportTaskID)
	if webGroup {
		out.WebGroup = &service.WebGroupExecution{ConversationID: out.ConversationID}
	}
	if principal != nil {
		out.Channel = &service.ChannelActor{ID: *principal, Generation: generation}
	}
	if err == nil && v.InputID != "" && out.InputID != v.InputID {
		return out, service.Fail("delegation_input_changed", 409, "本次委派的来源输入已改变")
	}
	return out, visibleError(err)
}
func (s *Store) lockDelegationSource(ctx context.Context, tx *sql.Tx, target service.Target) error {
	v := target.Source
	var workspace, actor, conversation, inputID string
	err := tx.QueryRowContext(ctx, `SELECT s.workspace_id,COALESCE(i.submitted_by,i.channel_principal_id),s.conversation_id,`+effectiveDelegatingInput+delegationFrom+` AND (i.source_kind='user' OR EXISTS(SELECT 1 FROM manager_inputs u WHERE u.turn_id=t.id AND u.source_kind='user' AND u.context_state='committed')) FOR SHARE OF s`, v.SessionID, v.EngineID, v.AssignmentID, v.Generation).Scan(&workspace, &actor, &conversation, &inputID)
	if err != nil {
		return visibleError(err)
	}
	if workspace != target.Workspace || actor != target.Actor || conversation != target.Conversation {
		return service.Fail("resource_not_found", 404, "委派来源不匹配")
	}
	if target.SourceInputID != "" && target.SourceInputID != inputID {
		return service.Fail("delegation_input_changed", 409, "本次委派的来源输入已改变")
	}
	return nil
}
func (s *Store) checkDelegationTx(ctx context.Context, tx *sql.Tx, target service.Target) error {
	var id string
	var principal *string
	var generation int64
	if ch, ok := service.ChannelActorFrom(ctx); ok {
		principal, generation = &ch.ID, ch.Generation
	}
	err := tx.QueryRowContext(ctx, `SELECT s.id FROM manager_sessions s JOIN manager_tasks t ON t.id=s.task_id WHERE s.id=$1 AND s.workspace_id=$2 AND s.mode='task' AND s.card_released_at IS NULL AND t.source_chat_session_id=$3
 AND NOT EXISTS(SELECT FROM manager_inputs i WHERE i.id=NULLIF($4,'')::uuid AND i.focus_task_id IS NOT NULL AND i.focus_task_id<>t.id)
 AND (t.card_title IS NULL OR $5::uuid IS NULL OR EXISTS(
 SELECT FROM manager_inputs original WHERE original.id=t.source_chat_input_id AND original.channel_principal_id=$5 AND original.channel_generation=$6))`,
		target.Session, target.Workspace, target.Source.SessionID, target.SourceInputID, principal, generation).Scan(&id)
	return visibleError(err)
}
func (s *Store) DelegatedSession(ctx context.Context, scope service.DelegationScope, id string) (service.Session, error) {
	return s.delegatedSessionByIdentity(ctx, scope, id, false)
}

func (s *Store) DelegatedTaskSession(ctx context.Context, scope service.DelegationScope, id string) (service.Session, error) {
	return s.delegatedSessionByIdentity(ctx, scope, id, true)
}

func (s *Store) delegatedSessionByIdentity(ctx context.Context, scope service.DelegationScope, id string, taskID bool) (service.Session, error) {
	var found string
	column := "s.id"
	if taskID {
		column = "t.id"
	}
	var channelActor *string
	var channelGeneration int64
	if scope.Channel != nil {
		channelActor, channelGeneration = &scope.Channel.ID, scope.Channel.Generation
	}
	err := s.DB.QueryRowContext(ctx, `SELECT s.id FROM manager_sessions s JOIN manager_tasks t ON t.id=s.task_id WHERE s.workspace_id=$1 AND s.conversation_id=$2 AND s.mode='task' AND s.card_released_at IS NULL AND t.source_chat_session_id=$4 AND `+column+`=$3
 AND (NOT $5 OR (t.card_title IS NOT NULL AND t.planning_state='started' AND ($6::uuid IS NULL OR EXISTS(
 SELECT FROM manager_inputs original WHERE original.id=t.source_chat_input_id AND original.channel_principal_id=$6 AND original.channel_generation=$7))))`,
		scope.WorkspaceID, scope.ConversationID, id, scope.Identity.SessionID, scope.CardOnly, channelActor, channelGeneration).Scan(&found)
	if err != nil {
		return service.Session{}, visibleError(err)
	}
	return s.Session(ctx, scope.WorkspaceID, scope.ActorID, found)
}
func (s *Store) LatestTurn(ctx context.Context, w, actor, session string) (*service.Turn, error) {
	if _, err := s.Session(ctx, w, actor, session); err != nil {
		return nil, err
	}
	v, err := scanTurn(s.DB.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM manager_turns WHERE session_id=$1 ORDER BY turn_no DESC LIMIT 1`, session))
	var e *service.Error
	if errors.As(err, &e) && e.Status == 404 {
		return nil, nil
	}
	return &v, err
}
