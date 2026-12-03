package repository

import (
	"context"
	"database/sql"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (s *Store) DelegatableCapabilities(ctx context.Context, scope service.DelegationScope) (platform.CapabilityDirectory, error) {
	var out platform.CapabilityDirectory
	if s.ReadCapabilityMetadata == nil {
		return out, service.Fail("dependency_unavailable", 503, "能力目录暂时不可用")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback() //nolint:errcheck // Rollback after commit or failure is best effort.
	if scope.Channel != nil {
		ctx = platform.WithChannelExecution(ctx, platform.ChannelExecution{PrincipalID: scope.Channel.ID, Generation: scope.Channel.Generation, ConversationID: scope.ConversationID})
	}
	if scope.WebGroup != nil {
		ctx = platform.WithWebGroupExecution(ctx, platform.WebGroupExecution{ConversationID: scope.ConversationID})
	}
	out, err = s.ReadCapabilityMetadata(ctx, tx, scope.WorkspaceID, scope.ActorID, scope.AgentID)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
