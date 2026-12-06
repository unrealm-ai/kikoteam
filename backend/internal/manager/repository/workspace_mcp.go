package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

// The conversation, chat session, first input and dedup receipt commit together.
func ensureMCPConversation(ctx context.Context, tx *sql.Tx, target service.Target) error {
	a, ok := platform.WorkspaceMCPFrom(ctx)
	if !ok || a.Workspace != target.Workspace || a.ID != target.Actor {
		return service.Fail("forbidden", 403, "工作区身份无效")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO manager_conversations(id,workspace_id,agent_id,created_by,web_user_id,workspace_mcp,title)
 SELECT $1,$2,id,$3,$3,true,'MCP · '||name FROM platform_agents WHERE workspace_id=$2 AND id=$4 ON CONFLICT(id) DO NOTHING`, target.Conversation, a.Workspace, a.ID, target.WorkspaceMCPAgent)
	if err != nil {
		return err
	}
	var agent string
	err = tx.QueryRowContext(ctx, `SELECT agent_id FROM manager_conversations WHERE id=$1 AND workspace_id=$2 AND web_user_id=$3 AND workspace_mcp`, target.Conversation, a.Workspace, a.ID).Scan(&agent)
	if err != nil {
		return visibleError(err)
	}
	if agent != target.WorkspaceMCPAgent {
		return service.Fail("idempotency_conflict", 409, "去重键已用于其他员工")
	}
	return nil
}

// Read only public output bound to this Input's own Turn, including all its cards.
func (s *Store) WorkspaceQuestionResult(ctx context.Context, w, actor, input string) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('conversation_id',c.id,'session_id',s.id,'input_id',i.id,'input_status',i.status,'turn_id',i.turn_id,'turn_status',t.status,
 'reply',t.result_summary,'messages',COALESCE((SELECT jsonb_agg(b->>'text' ORDER BY e.seq,part.n) FROM manager_session_events e CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(e.event->'content')='array' THEN e.event->'content' ELSE '[]' END) WITH ORDINALITY part(b,n)
 WHERE e.session_id=s.id AND e.event->>'turn_id'=t.id::text AND e.event->>'type'='agent.message' AND e.event->>'status'='completed' AND b->>'type'='text'),'[]'),
 'tasks',COALESCE((SELECT jsonb_agg(jsonb_build_object('task_id',k.id,'edition',b.edition,'version',k.card_version::text) ORDER BY k.id) FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id WHERE b.input_id=i.id),'[]'),
 'files',COALESCE((SELECT jsonb_agg(`+fileFields+` ORDER BY f.id) FROM manager_task_artifacts f JOIN manager_turns ft ON ft.id=f.turn_id WHERE ft.id=t.id),'[]'))
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_conversations c ON c.id=s.conversation_id LEFT JOIN manager_turns t ON t.id=i.turn_id AND t.session_id=s.id
 WHERE i.workspace_id=$1 AND c.workspace_mcp AND c.web_user_id=$2 AND i.id=$3`, w, actor, input).Scan(&result)
	return result, visibleError(err)
}
