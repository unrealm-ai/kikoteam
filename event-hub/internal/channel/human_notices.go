package channel

import (
	"context"
	"log/slog"
	"time"

	"github.com/unrealm-ai/kikoteam/event-hub/internal/election"
)

type HumanNotices struct {
	Backend *Backend
	Lookup  func(string) (Binding, bool)
	Logger  *slog.Logger
}

func (*HumanNotices) Recover(context.Context, *election.Session) error { return nil }
func (w *HumanNotices) Run(ctx context.Context, _ *election.Session) error {
	b := *w.Backend
	b.humanNoticeDelivery = true
	// A stale card update is independent from delivery of a fresh confirmation.
	// Keep both workers tied to the same election context on shutdown.
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.runCardRefreshes(ctx, &b)
	}()
	defer func() { <-done }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := RunDeliveries(ctx, &b, w.Lookup); err != nil && ctx.Err() == nil && w.Logger != nil {
			w.Logger.Warn("Human confirmation notice delivery pending", "event", "human.notice_delivery_retry")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func (w *HumanNotices) runCardRefreshes(ctx context.Context, b *Backend) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := refreshTerminalHumanCards(ctx, b, w.Lookup, refreshHumanCardProvider); err != nil && w.Logger != nil && ctx.Err() == nil {
			w.Logger.Warn("Human confirmation card refresh pending", "event", "human.card_refresh_retry")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
