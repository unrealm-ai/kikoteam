package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func (w *Worker) fenceWorkBoundary(ctx context.Context, work repository.Work, turn repository.Turn, client harnessClient, steer *steering) (string, error) {
	id, err := w.Store.WorkBoundaryToFence(ctx, work, turn.ID)
	if err != nil || id == "" {
		return "", err
	}
	if err = w.finishSteering(ctx, work, turn, client, steer, false); err != nil {
		return "", err
	}
	return id, w.Store.FenceWorkBoundary(ctx, work, turn.ID, id)
}

func (w *Worker) finishWorkBoundary(ctx context.Context, writer *eventWriter, client harnessClient, runner *integration.Runner, id string, problem error) (string, string, string) {
	writer.flush("interrupted")
	writer.finish()
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	// A settled card handoff in the main chat retires just the turn. Keep a
	// quiet shared chat runtime alive; legacy or noisy runtimes follow the
	// established close/drain path and preserve its fail-closed checks.
	if id != "" && writer.work.Mode == "chat" && problem == nil && writer.err == nil && id == writer.workBoundary {
		card, err := w.Store.IsCardHandoff(finish, id)
		if err == nil && card && w.closeQuietBoundaryRunner(finish, writer, runner) == nil {
			quiet, quietErr := w.Store.CanRetireConfirmation(finish, writer.work, writer.turn.ID)
			if quietErr == nil && quiet {
				return "interrupted", "awaiting_work_commit", ""
			}
		}
	}
	if err := w.stopBoundaryRuntime(finish, writer, client, runner); err != nil || problem != nil || writer.err != nil || id == "" || id != writer.workBoundary {
		return "interrupted", "work_boundary_unresolved", ""
	}
	return "interrupted", "awaiting_work_commit", ""
}

const (
	humanBoundaryKind = "human"
	workBoundaryKind  = "work"
)

type executionBoundary struct{ id, name string }

func (b executionBoundary) kind(writer *eventWriter, stopped bool) string {
	if stopped {
		return ""
	}
	if b.name == workBoundaryKind || writer.workBoundary != "" || writer.workUnresolved {
		return workBoundaryKind
	}
	if b.name == humanBoundaryKind || writer.humanRequest != "" || writer.humanUnresolved {
		return humanBoundaryKind
	}
	return ""
}

func nativeTerminalTool(mode string, update pi.Update) bool {
	name, _ := update["toolName"].(string)
	return harness.ClosesTurn(mode, name)
}

func boundaryError(promptErr, confirmationErr error) error {
	if errors.Is(promptErr, pi.ErrToolBatchSettled) {
		promptErr = nil
	}
	return errors.Join(promptErr, confirmationErr)
}

func (w *Worker) fenceBoundary(ctx context.Context, work repository.Work, turn repository.Turn, client harnessClient, steer *steering, humanEnabled, workEnabled bool) (executionBoundary, error) {
	if humanEnabled {
		id, err := w.fenceHumanRequest(ctx, work, turn, client, steer)
		if id != "" || err != nil {
			return executionBoundary{id: id, name: humanBoundaryKind}, err
		}
	}
	if workEnabled {
		id, err := w.fenceWorkBoundary(ctx, work, turn, client, steer)
		if id != "" || err != nil {
			return executionBoundary{id: id, name: workBoundaryKind}, err
		}
	}
	return executionBoundary{}, nil
}
