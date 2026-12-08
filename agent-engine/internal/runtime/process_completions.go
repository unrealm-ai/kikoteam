package runtime

import (
	"context"
	"log/slog"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

const processCompletionBatchSize = 16

type processCompletionRelay struct {
	backend *integration.Backend
	log     *slog.Logger
	retryAt time.Time
}

// flush reports only the Runner's durable terminal evidence; a Manager receipt
// must commit before the corresponding Runner entry is removed.
func (r *processCompletionRelay) flush(ctx context.Context, work repository.Work, runner *integration.Runner, completions []integration.ProcessCompletion) bool {
	if len(completions) == 0 {
		r.retryAt = time.Time{}
		return true
	}
	if time.Now().Before(r.retryAt) {
		return false
	}
	delivery, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	acked, err := r.backend.ReportProcessCompletions(delivery, work, completions)
	if err == nil && len(acked) != 0 {
		err = runner.AckProcessCompletions(delivery, work.SessionID, acked)
	}
	if err != nil {
		r.log.Warn("Process completion delivery pending", "event", "process.completion_pending", "session_id", work.SessionID)
	}
	if err != nil || len(acked) != len(completions) {
		// For example, the authorized task may still be awaiting a human
		// decision. Ordinary Inputs and stop remain independent of delivery.
		r.retryAt = time.Now().Add(2 * time.Second)
		return false
	}
	r.retryAt = time.Time{}
	// A full batch may have more trailing receipts. Recheck before idle release.
	return len(completions) < processCompletionBatchSize
}
