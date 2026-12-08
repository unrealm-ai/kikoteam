package channel

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// PostgreSQL emits hints only on commit. The DB outbox and lease checks remain
// authoritative; this listener can be absent or reconnect without losing work.
func listenReplyDeliveryWake(ctx context.Context, dsn string, wake chan<- struct{}) {
	for ctx.Err() == nil {
		connect, cancel := context.WithTimeout(ctx, 5*time.Second)
		db, err := pgx.Connect(connect, dsn)
		if err == nil {
			_, err = db.Exec(connect, "LISTEN kiko_channel_delivery_v1")
		}
		cancel()
		if err == nil {
			for {
				// Also scan on initial subscribe/reconnect.
				select {
				case wake <- struct{}{}:
				default:
				}
				if _, err = db.WaitForNotification(ctx); err != nil {
					break
				}
			}
		}
		if db != nil {
			closeCtx, closeCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			_ = db.Close(closeCtx) //nolint:errcheck // Connection is discarded regardless.
			closeCancel()
		}
		retry := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			retry.Stop()
			return
		case <-retry.C:
		}
	}
}
