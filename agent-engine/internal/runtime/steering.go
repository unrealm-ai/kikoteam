package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

// The prompt reader and the steering loop share one outstanding input per Turn.
// Install it before sending RPC because Pi may emit the user event before its reply.
type steering struct {
	pending             atomic.Pointer[repository.Input]
	settled             atomic.Bool
	terminal            atomic.Bool
	lateTerminalSteer   bool
	removedDuringCancel atomic.Pointer[repository.Input]
}

func (s *steering) matchingUser(update pi.Update) *repository.Input {
	if update["type"] != "message_end" {
		return nil
	}
	message, _ := update["message"].(map[string]any)
	if message["role"] != "user" {
		return nil
	}
	text, ok := message["content"].(string)
	if !ok {
		blocks, _ := message["content"].([]any)
		if len(blocks) != 1 {
			return nil
		}
		block, _ := blocks[0].(map[string]any)
		if block["type"] != "text" {
			return nil
		}
		text, ok = block["text"].(string)
	}
	input := s.pending.Load()
	if !ok || input == nil || text != input.Text {
		return nil
	}
	return input
}

const (
	steeringBudget      = 10 * time.Second
	chatExecutionBudget = 10 * time.Minute
	taskExecutionBudget = 60 * time.Minute
)

func executionBudget(mode string, restricted bool) time.Duration {
	if mode == "task" && !restricted {
		return taskExecutionBudget
	}
	return chatExecutionBudget
}

func earlierDeadline(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

type steeringClient interface {
	GetState(context.Context) (pi.State, error)
	Alive() bool
	Steer(context.Context, string) (string, error)
}
type steeringQueue interface {
	TakeQueue(context.Context) ([]string, error)
}

type steeringStore interface {
	ClaimSteering(context.Context, repository.Work, repository.Turn) (*repository.Input, error)
	ContextReceipt(context.Context, repository.Work, string, string) error
	ReturnSteering(context.Context, repository.Work, repository.Turn, string) error
}

func (w *Worker) steerOrExpire(ctx context.Context, work repository.Work, turn repository.Turn, client steeringClient, state *steering, deadline time.Time) error {
	now := time.Now()
	if !now.Before(deadline) {
		return promptFailure("execution_deadline", context.DeadlineExceeded)
	}
	// Refresh supplies a cheap queue hint, not authorization to deliver an input.
	// ClaimSteering still verifies current scope and order in its own transaction.
	if !work.SteeringQueued || turn.Input.CorrectionOnly || state.pending.Load() != nil || state.settled.Load() || state.terminal.Load() {
		return nil
	}
	steerCtx, cancel := context.WithDeadline(ctx, earlierDeadline(deadline, now.Add(steeringBudget)))
	defer cancel()
	return w.steer(steerCtx, work, turn, client, state, w.Store)
}

func (w *Worker) steer(ctx context.Context, work repository.Work, turn repository.Turn, client steeringClient, state *steering, store steeringStore) error {
	native, err := client.GetState(ctx)
	if err != nil {
		// A missing reply to the read-only probe is not a delivery attempt.
		// Preserve actual process failures, including closing an unusable pipe.
		return w.steeringProbeError(ctx, work, turn, "steer_state", err, client.Alive())
	}
	if !native.IsStreaming || state.settled.Load() || state.terminal.Load() {
		return nil
	}
	input, err := store.ClaimSteering(ctx, work, turn)
	if err != nil {
		// ClaimSteering sets input before attempting COMMIT. If it is
		// non-nil the transaction outcome may be unknown: never retry it here.
		return w.steeringProbeError(ctx, work, turn, "steer_claim", err, input == nil)
	}
	if input == nil {
		return nil
	}
	w.logInputClaim(work, turn, *input, "steer")
	if state.settled.Load() || state.terminal.Load() || ctx.Err() != nil {
		// Native delivery has not been attempted; the durable input can
		// return to the platform queue. Do not reuse the expired budget.
		return w.returnUnsubmittedSteering(ctx, work, turn, store, input.ID)
	}
	state.pending.Store(input)
	disposition, err := client.Steer(ctx, input.Text)
	if errors.Is(err, codexlab.ErrSteerNotAdmitted) {
		// An explicit App Server rejection or an already-cleared native
		// turn is evidence this input was not admitted, unlike a disconnect.
		// Do not try to steer again into this closing turn.
		state.settled.Store(true)
		if state.pending.CompareAndSwap(input, nil) {
			return w.returnUnsubmittedSteering(ctx, work, turn, store, input.ID)
		}
		return nil // The prompt reader already saw a committed native item.
	}
	if errors.Is(err, pi.ErrCommandRejected) {
		err = errors.Join(err, store.ContextReceipt(ctx, work, input.ID, "absent"))
	}
	if disposition == "handled" {
		// Pi handled this command without queueing a user message. Later tools
		// keep their previous source. Complete settles the unobserved context.
		state.pending.CompareAndSwap(input, nil)
	}
	return promptFailure("steer_submit", err)
}

func (w *Worker) steeringProbeError(ctx context.Context, work repository.Work, turn repository.Turn, stage string, err error, safe bool) error {
	if !safe || !errors.Is(err, context.DeadlineExceeded) {
		return promptFailure(stage, err)
	}
	if w.Log != nil {
		w.Log.WarnContext(ctx, "Steering check deferred", "event", "input.steer_deferred",
			"session_id", work.SessionID, "turn_id", turn.ID, "input_id", turn.Input.ID,
			"stage", stage, "kind", "deadline_exceeded")
	}
	return nil
}

func (w *Worker) returnUnsubmittedSteering(ctx context.Context, work repository.Work, turn repository.Turn, store steeringStore, id string) error {
	requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return promptFailure("steer_return", store.ReturnSteering(requeueCtx, work, turn, id))
}

// Keep only the platform Input ID after matching Pi's positive removal proof.
func (s *steering) recordCancelRemoval(turn repository.Turn, removed []string) {
	input := s.pending.Load()
	if input != nil && input.ID != turn.Input.ID && len(removed) == 1 && removed[0] == input.Text {
		s.removedDuringCancel.Store(input)
	}
}

func finishSteering(ctx context.Context, work repository.Work, turn repository.Turn, client steeringQueue, state *steering, stopped bool, store steeringStore, logRequeued func(string)) error {
	input := state.pending.Load()
	if input == nil || input.ID == turn.Input.ID || state.removedDuringCancel.Load() != input {
		removed, err := client.TakeQueue(ctx)
		if err != nil {
			return err
		}
		if input == nil || input.ID == turn.Input.ID || len(removed) != 1 || removed[0] != input.Text {
			return nil
		}
	}
	if stopped {
		return store.ContextReceipt(ctx, work, input.ID, "absent")
	}
	if err := store.ReturnSteering(ctx, work, turn, input.ID); err != nil {
		return err
	}
	state.pending.CompareAndSwap(input, nil)
	logRequeued(input.ID)
	return nil
}

func (w *Worker) finishSteering(ctx context.Context, work repository.Work, turn repository.Turn, client steeringQueue, state *steering, stopped bool) error {
	return finishSteering(ctx, work, turn, client, state, stopped, w.Store, func(id string) {
		if w.Log != nil {
			w.Log.Info("Steering input returned to queue", "event", "input.requeued", "input_id", id, "session_id", work.SessionID, "turn_id", turn.ID)
		}
	})
}
