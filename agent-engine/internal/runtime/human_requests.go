package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func (w *Worker) fenceHumanRequest(ctx context.Context, work repository.Work, turn repository.Turn, client *pi.Client, steer *steering) (string, error) {
	id, err := w.Store.HumanRequestToFence(ctx, work, turn.ID)
	if err != nil || id == "" {
		return "", err
	}
	if err = w.finishSteering(ctx, work, turn, client, steer, false); err != nil {
		return "", err
	}
	return id, w.Store.FenceHumanRequest(ctx, work, turn.ID, id)
}

func (w *Worker) finishHumanRequest(ctx context.Context, writer *eventWriter, client *pi.Client, runner *integration.Runner, id string, problem error) (string, string, string) {
	writer.flush("interrupted")
	writer.finish()
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	card, lookupErr := w.Store.IsCardConfirmation(finish, id)
	if lookupErr == nil && card {
		runnerErr := w.closeQuietBoundaryRunner(finish, writer, runner)
		quiet, err := w.Store.CanRetireConfirmation(finish, writer.work, writer.turn.ID)
		if runnerErr == nil && err == nil && quiet && problem == nil && writer.err == nil && id == writer.humanRequest {
			return "interrupted", "awaiting_confirmation", ""
		}
		if w.Log != nil {
			w.Log.WarnContext(ctx, "Card confirmation waits for safe settlement", "event", "task_card.confirmation_settle_pending", "turn_id", writer.turn.ID,
				"runner_unsettled", runnerErr != nil, "quiet", quiet, "activity_check_failed", err != nil,
				"prompt_failed", problem != nil, "event_failed", writer.err != nil, "receipt_observed", id == writer.humanRequest)
		}
		return "interrupted", "human_confirmation_unresolved", ""
	}
	if err := w.stopBoundaryRuntime(finish, writer, client, runner); err != nil || problem != nil || writer.err != nil || id != writer.humanRequest {
		return "interrupted", "human_confirmation_unresolved", ""
	}
	return "interrupted", "awaiting_confirmation", ""
}

// Close the old Turn's Runner admission even for task Sessions. Checking only
// persisted background counts cannot prove a private Runner is quiet now.
func (w *Worker) closeQuietBoundaryRunner(ctx context.Context, writer *eventWriter, runner *integration.Runner) error {
	if runner == nil {
		return nil
	}
	if err := runner.CloseWindow(ctx, writer.work.SessionID, writer.turn.ID); err != nil {
		return err
	}
	state, err := runner.State(ctx, writer.work.SessionID)
	if storeErr := w.recordActivity(ctx, writer.work, state, err); storeErr != nil {
		return storeErr
	}
	if err != nil {
		return err
	}
	if !state.Quiet() {
		return errors.New("boundary Runner activity is not settled")
	}
	return nil
}

func (w *Worker) stopBoundaryRuntime(ctx context.Context, writer *eventWriter, client *pi.Client, runner *integration.Runner) error {
	if err := client.Close(); err != nil {
		return err
	}
	if runner != nil {
		if err := w.stopRunner(ctx, writer.work, runner); err != nil {
			return err
		}
	}
	quiet, err := w.Store.CanRetireConfirmation(ctx, writer.work, writer.turn.ID)
	if !quiet && err == nil {
		err = errors.New("session tools have unresolved results")
	}
	return err
}
