package repository

import (
	"context"
	"database/sql"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// Called after locking the session. A new statement sees an intent committed
// while the caller was waiting for that lock under READ COMMITTED.
func ensureTurnToolCallsOpen(ctx context.Context, tx *sql.Tx, turn string) error {
	var open bool
	if err := tx.QueryRowContext(ctx, `SELECT manager_turn_accepts_tool_calls($1)`, turn).Scan(&open); err != nil {
		return err
	}
	if !open {
		return service.Fail("turn_tool_window_closed", 409, "本轮已提交确认或交接，不能继续调用工具")
	}
	return nil
}
