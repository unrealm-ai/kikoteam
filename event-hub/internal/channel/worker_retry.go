package channel

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

const (
	channelPollInterval = time.Second
	channelMaxBackoff   = 30 * time.Second
)

type workerRetry struct {
	delay    time.Duration
	attempts int
}

// Only retry classified transient failures of the Manager poll. Authorization,
// protocol/invariant errors and failures of the elected session still stop the
// worker. Re-poll the durable queue; never replay a leased provider operation.
func retryableChannelPoll(err error) bool {
	var response *BackendError
	if errors.As(err, &response) {
		switch response.Status {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
	}
	return errors.Is(err, backendTimeout) || errors.Is(err, backendUnavailable)
}

func (r *workerRetry) next(ctx context.Context, logger *slog.Logger, err error) (time.Duration, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err == nil {
		*r = workerRetry{}
		return channelPollInterval, nil
	}
	if !retryableChannelPoll(err) {
		return 0, err
	}
	r.delay = min(max(channelPollInterval, r.delay*2), channelMaxBackoff)
	r.attempts++
	logChannelWorkerFailure(ctx, logger, "Channel worker will retry", "channel.worker_retry", err,
		"attempt", r.attempts, "retry_ms", r.delay.Milliseconds())
	return r.delay, nil
}

func logChannelWorkerFailure(ctx context.Context, logger *slog.Logger, message, event string, err error, attrs ...any) {
	if logger == nil {
		return
	}
	attrs = append(attrs, "event", event)
	var failure *WorkerFailure
	if errors.As(err, &failure) {
		attrs = append(attrs, "worker", failure.Worker, "operation", failure.Operation)
	}
	code, status := BackendFailureAttrs(err)
	attrs = append(attrs, "error_code", code)
	if status != 0 {
		attrs = append(attrs, "http_status", status)
	}
	logger.WarnContext(ctx, message, attrs...)
}

func runChannelPoll[T any](ctx context.Context, b *Backend, worker string, claim func(context.Context) ([]T, error), process func(context.Context, T) error) error {
	var retry workerRetry
	for ctx.Err() == nil {
		items, err := claim(ctx)
		if err != nil {
			err = workerFailure(worker, "claim", err)
		} else {
			for _, item := range items {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if e := process(ctx, item); e != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					failure := workerFailure(worker, "process", e)
					if !retryableChannelPoll(failure) {
						return failure
					}
					// This lease is recovered by Manager. The claim succeeded,
					// so a failed item must not back off the whole claim loop.
					logChannelWorkerFailure(ctx, b.Logger, "Channel worker left item for lease recovery",
						"channel.worker_item_pending", failure)
				}
			}
		}
		delay, err := retry.next(ctx, b.Logger, err)
		if err != nil {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}
