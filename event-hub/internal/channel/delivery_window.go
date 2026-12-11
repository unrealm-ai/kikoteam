package channel

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Bound the number of leased sends, not just goroutines. The old backend did
// not guarantee distinct destinations in a batch, so a mixed-version response
// without the new flag falls back to serial delivery.
const replyDeliveryWindow = 4

type replyBatch struct {
	Items        []Delivery `json:"items"`
	OrderedLanes bool       `json:"ordered_lanes"`
}

type replyCompletion struct {
	count int
	err   error
}

func runReplyDeliveries(ctx context.Context, b *Backend, lookup func(string) (Binding, bool), send deliverySender, wake <-chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	queryDone := make(chan struct{})
	go func() {
		defer close(queryDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			if b.dingReplies != nil {
				b.dingReplies.prune(time.Now())
			}
			if err := reconcileDeliveryQueries(ctx, b, lookup, queryDingTalkDelivery); err != nil && ctx.Err() == nil && b.Logger != nil {
				b.Logger.Warn("Delivery receipt reconciliation pending", "event", "channel.delivery.query_retry")
			}
			select {
			case <-ctx.Done():
			case <-ticker.C:
			}
		}
	}()
	err := pumpReplyDeliveries(ctx,
		func(ctx context.Context, limit int) (replyBatch, error) {
			var batch replyBatch
			err := b.request(ctx, "POST", b.deliveryPath()+"/claim", map[string]int{"limit": limit}, &batch)
			return batch, err
		},
		func(ctx context.Context, d Delivery) error {
			if err := deliver(ctx, b, lookup, send, d); err != nil && ctx.Err() == nil && b.Logger != nil {
				// Leave the lease and any provider evidence for the durable
				// recovery path. Do not disrupt sends to other destinations.
				b.Logger.Warn("Channel delivery settlement pending", "event", "channel.delivery.settlement_retry", "delivery_id", traceID(d.ID))
			}
			return ctx.Err()
		},
		wake, b.Logger,
	)
	cancel()
	<-queryDone
	return err
}

func pumpReplyDeliveries(ctx context.Context, claim func(context.Context, int) (replyBatch, error), deliverOne func(context.Context, Delivery) error, wake <-chan struct{}, logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() {
		cancel()
		workers.Wait()
	}()
	completed := make(chan replyCompletion, replyDeliveryWindow)
	ticker := time.NewTicker(time.Second) // Recover lost wakes, retryable leases and mixed versions.
	defer ticker.Stop()
	retryTimer := time.NewTimer(channelPollInterval)
	retryTimer.Stop()
	defer retryTimer.Stop()
	var retryWait <-chan time.Time
	var retry workerRetry
	ongoing, serial, ordered := 0, false, false
	for ctx.Err() == nil {
		if !serial && ongoing < replyDeliveryWindow && retryWait == nil {
			limit := replyDeliveryWindow - ongoing
			if !ordered {
				limit = 1
			}
			batch, err := claim(ctx, limit)
			if err != nil {
				delay, failure := retry.next(ctx, logger, workerFailure("reply", "claim", err))
				if failure != nil {
					return failure
				}
				// Keep already-leased sends and receipt reconciliation running.
				// Wakes do not bypass backoff, nor re-use a failed claim result.
				retryTimer.Reset(delay)
				retryWait = retryTimer.C
				continue
			}
			retry = workerRetry{}
			if len(batch.Items) > limit {
				return errors.New("channel delivery claim exceeded requested capacity")
			}
			ordered = batch.OrderedLanes
			if len(batch.Items) > 0 {
				if !batch.OrderedLanes {
					// In a mixed backend pool, an old backend might be selected
					// while new-version lanes are active. Drain those first.
					for ongoing > 0 {
						select {
						case result := <-completed:
							if result.err != nil {
								return result.err
							}
							ongoing -= result.count
						case <-ctx.Done():
							return ctx.Err()
						}
					}
					serial = true
					workers.Go(func() {
						var err error
						for _, d := range batch.Items {
							if err = ctx.Err(); err != nil {
								break
							}
							if err = deliverOne(ctx, d); err != nil {
								break
							}
						}
						completed <- replyCompletion{count: len(batch.Items), err: err}
					})
				} else {
					for _, d := range batch.Items {
						workers.Go(func() { completed <- replyCompletion{count: 1, err: deliverOne(ctx, d)} })
					}
				}
				ongoing += len(batch.Items)
				if !serial && ongoing < replyDeliveryWindow && len(batch.Items) == limit {
					continue // Fill free lanes; no need to wait after a full claim.
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result := <-completed:
			ongoing -= result.count
			serial = false
			if result.err != nil {
				return result.err
			}
		case _, ok := <-wake:
			if !ok {
				wake = nil
			}
		case <-ticker.C:
		case <-retryWait:
			retryWait = nil
		}
	}
	return ctx.Err()
}
