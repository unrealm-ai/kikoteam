package repository

import (
	"context"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const replayRole = `EXISTS(SELECT 1 FROM platform_members m
 WHERE m.workspace_id=s.workspace_id AND m.user_id=$2 AND m.status='active' AND m.role IN ('owner','admin'))`

// Raw replay is narrower than summary access: a workspace role alone does not
// grant access to another member's private conversation or external channel.
const replayRead = `((s.trigger_id IS NOT NULL AND manager_trigger_admin_allowed(s.trigger_id,$2::uuid::text))
 OR (s.trigger_id IS NULL AND s.task_space_id IS NOT NULL AND p.created_by=$2)
 OR (s.task_space_id IS NULL AND c.channel_binding_id IS NULL AND (
   (c.web_group_id IS NOT NULL AND manager_web_group_actor_allowed(c.id,$2))
   OR (c.web_group_id IS NULL AND COALESCE(c.web_user_id,c.created_by)=$2))))`

const replayColumns = `s.id,s.mode,COALESCE(s.title,''),COALESCE(k.id::text,''),COALESCE(k.source_chat_input_id::text,''),
 s.created_at,COALESCE(s.native_session_id::text,'')`

const replayConversation = ` AND c.id=$3 AND (s.mode='chat' OR k.source_chat_session_id IS NOT NULL)`

// Trigger execution IDs are KIKO's event row IDs, not the external event IDs
// (which are only unique within one trigger). Fail closed if one task session
// contains other trigger/user inputs or if this event did not start the task.
const replayTriggerAmbiguous = `(e.action<>'create_task' OR e.input_id IS NULL OR EXISTS (
 SELECT 1 FROM manager_inputs i WHERE i.session_id=s.id AND i.id<>e.input_id
 AND (i.trigger_event_id IS NOT NULL OR i.source_kind='user')))`

func (s *Store) ReplaySessions(ctx context.Context, workspace, actor, kind, id, selected string) ([]service.ReplaySession, error) {
	joins := sessionFrom + ` LEFT JOIN manager_tasks k ON k.id=s.task_id AND k.workspace_id=s.workspace_id`
	filter, ambiguous := replayConversation, "false"
	switch kind {
	case "task":
		filter = ` AND k.id=$3`
	case "trigger":
		joins += ` JOIN manager_trigger_events e ON e.workspace_id=s.workspace_id AND e.session_id=s.id AND e.task_id=k.id AND e.trigger_id=s.trigger_id`
		filter, ambiguous = ` AND e.id=$3 AND e.status='accepted'`, replayTriggerAmbiguous
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+replayColumns+","+ambiguous+joins+
		` WHERE s.workspace_id=$1 AND
 ((p.debug_package_ids IS NOT NULL AND platform_can_manage_agent(s.workspace_id,s.agent_id,$2))
 OR (p.debug_package_ids IS NULL AND `+replayRole+` AND `+sessionReadWithPlanning(replayRead)+`))`+filter+
		` AND ($4='' OR s.id=NULLIF($4,'')::uuid)
 ORDER BY (s.mode='chat') DESC,s.created_at DESC,s.id DESC LIMIT 101`, workspace, actor, id, selected)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Read-only rows; iteration errors are returned below.
	out := []service.ReplaySession{}
	for rows.Next() {
		var v service.ReplaySession
		if err = rows.Scan(&v.ID, &v.Mode, &v.Title, &v.TaskID, &v.SourceInputID, &v.CreatedAt, &v.NativeID, &v.Ambiguous); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
