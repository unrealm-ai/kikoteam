package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Only an explicit PostgreSQL deadlock proves that this attempt rolled back.
// Never retry a connection error or other ambiguous COMMIT result.
func retryTurnCompletion(ctx context.Context, complete func() error) error {
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := complete()
		var pg *pgconn.PgError
		if err == nil || n == 2 || !errors.As(err, &pg) || pg.Code != "40P01" {
			return err
		}
		timer := time.NewTimer(time.Duration(n+1) * 10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
