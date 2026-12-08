package service

import (
	"context"
	"time"
)

type taskCardTimingKey struct{}

// TaskCardTiming contains only server-side durations. It is owned by the
// business call goroutine and logged after that call returns.
type TaskCardTiming struct {
	Connection, Begin, Scope, CardLock, CardInsert, CardOperation, Commit time.Duration
	TransactionObserved, CommitStarted                                    bool
}

func WithTaskCardTiming(ctx context.Context, timing *TaskCardTiming) context.Context {
	return context.WithValue(ctx, taskCardTimingKey{}, timing)
}
func TaskCardTimingFrom(ctx context.Context) *TaskCardTiming {
	v, _ := ctx.Value(taskCardTimingKey{}).(*TaskCardTiming)
	return v
}
