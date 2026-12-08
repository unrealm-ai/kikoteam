package repository

import (
	"context"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"strconv"
)

func sessionRead(ctx context.Context, actor string) string {
	return sessionReadWithPlanning(sessionReadBase(ctx, actor))
}

func sessionReadWithPlanning(base string) string {
	return " (" + base + ") AND (NOT EXISTS(SELECT 1 FROM manager_tasks pk WHERE pk.id=s.task_id AND pk.planning_state<>'started') OR COALESCE(s.created_by,s.channel_created_by)=$2::uuid) "
}
func sessionReadBase(ctx context.Context, actor string) string {
	if a, ok := platform.WorkspaceMCPFrom(ctx); ok && actor == a.ID {
		return " ((c.workspace_mcp AND c.web_user_id=$2) OR (p.debug_package_ids IS NOT NULL AND p.created_by=$2)) "
	}
	if g, ok := service.WebGroupExecutionFrom(ctx); ok {
		return " c.web_group_id IS NOT NULL AND c.id='" + g.ConversationID + "'::uuid AND manager_web_group_actor_allowed(c.id,$2) "
	}
	a, ok := service.ChannelActorFrom(ctx)
	if !ok {
		// Recipient executions inherit the card's original read boundary,
		// not the ownership of the space holding the handoff chain.
		return `((NOT s.card_handoff_execution AND ` + memberRead + `) OR (s.card_handoff_execution AND EXISTS(
 SELECT FROM manager_tasks original LEFT JOIN manager_conversations origin ON origin.id=original.conversation_id
 WHERE original.id=s.task_id AND (manager_web_chat_allowed(origin,$2)
   OR (original.trigger_id IS NOT NULL AND manager_trigger_admin_allowed(original.trigger_id,$2::uuid::text))))
 AND EXISTS(SELECT FROM platform_members m WHERE m.workspace_id=s.workspace_id AND m.user_id=$2 AND m.status='active')))`
	}
	if a.ID != actor || a.Generation < 1 {
		return " false "
	}
	// Generation is a server-owned integer, not interpolated request text.
	return " manager_channel_actor_allowed($2,c.id," + strconv.FormatInt(a.Generation, 10) + ") "
}
