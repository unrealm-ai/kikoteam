package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

type delegationDiscovery struct {
	CatalogueSeenMS   int `json:"catalogue_seen_ms"`
	RequiredVisibleMS int `json:"required_visible_ms"`
	RequiredActiveMS  int `json:"required_active_ms"`
	VisibleCount      int `json:"visible_count"`
	RequiredCount     int `json:"required_count"`
}
type chatMCPReadiness struct {
	Delegation *delegationDiscovery `json:"delegation,omitempty"`
	Input      string               `json:"input"`
	Missing    []string             `json:"missing"`
	ElapsedMS  int                  `json:"elapsed_ms"`
	Outcome    string               `json:"outcome"`
}

// Diagnostics are best effort and only read bounded files in the private Engine session directory.
func readPiTimingFile(dir, suffix string, value any) bool {
	name := filepath.Join(dir, "human-tools.json"+suffix)
	const limit = 1024
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > limit {
		return false
	}
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // Diagnostic file is read-only.
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return err == nil && len(data) <= limit && json.Unmarshal(data, value) == nil
}

func readChatMCPReadiness(dir, input string) (trace chatMCPReadiness, ok bool) {
	if input == "" || !readPiTimingFile(dir, ".mcp-readiness", &trace) ||
		trace.Input != input || (trace.Outcome != "recovered" && trace.Outcome != "failed" && trace.Outcome != "ready" && trace.Outcome != "reused") ||
		trace.ElapsedMS < 0 || trace.ElapsedMS > 30000 || (len(trace.Missing) == 0 && ((trace.Outcome != "ready" && trace.Outcome != "reused") || trace.Delegation == nil)) || len(trace.Missing) > 3 {
		return trace, false
	}

	for _, name := range trace.Missing {
		switch name {
		case "task_delegation", "human_confirmation", "builtin":
		default:
			return trace, false
		}
	}
	if v := trace.Delegation; v != nil {
		if v.VisibleCount < 0 || v.VisibleCount > 10000 || v.RequiredCount < 1 || v.RequiredCount > 1000 {
			return trace, false
		}
		for _, ms := range []int{v.CatalogueSeenMS, v.RequiredVisibleMS, v.RequiredActiveMS} {
			if ms < -1 || ms > trace.ElapsedMS+1 {
				return trace, false
			}
		}
	}
	return trace, true
}

func (w *Worker) logChatMCPReadiness(ctx context.Context, work repository.Work, turn repository.Turn) {
	if w.Log == nil || work.Mode != "chat" {
		return
	}
	dir, err := sessionNodePath("temp", work.SessionID)
	if err != nil {
		return
	}
	trace, ok := readChatMCPReadiness(dir, turn.Input.ID)
	if !ok {
		return
	}
	level := slog.LevelInfo
	if trace.Outcome == "failed" {
		level = slog.LevelWarn
	}
	fields := []any{"event", "pi.chat_mcp_readiness",
		"session_id", work.SessionID, "input_id", turn.Input.ID, "turn_id", turn.ID,
		"stage", "required_chat_mcp_discovery", "servers", trace.Missing,
		"elapsed_ms", trace.ElapsedMS, "outcome", trace.Outcome}
	if v := trace.Delegation; v != nil {
		fields = append(fields, "delegation_catalogue_seen_ms", v.CatalogueSeenMS, "delegation_required_visible_ms", v.RequiredVisibleMS,
			"delegation_required_active_ms", v.RequiredActiveMS, "delegation_visible_count", v.VisibleCount, "delegation_required_count", v.RequiredCount)
	}
	w.Log.Log(ctx, level, "Pi required chat MCP readiness", fields...)
}

type piPromptTiming struct {
	Input    string `json:"input"`
	Ready    int64  `json:"tools_ready_at_ms"`
	Prepare  int64  `json:"tools_prepare_ms"`
	Request  int64  `json:"provider_request_hook_at_ms"`
	Response int64  `json:"provider_response_hook_at_ms"`
}

func readPiPromptTiming(dir, input string, submitted, finished time.Time) (tm piPromptTiming, ok bool) {
	if input == "" || !readPiTimingFile(dir, ".prompt-timing", &tm) || tm.Input != input ||
		tm.Ready < submitted.UnixMilli() || tm.Ready > finished.UnixMilli() || tm.Prepare < 0 ||
		tm.Prepare > tm.Ready-submitted.UnixMilli()+1 ||
		(tm.Request != 0 && (tm.Request < tm.Ready || tm.Request > finished.UnixMilli())) ||
		(tm.Response != 0 && (tm.Request == 0 || tm.Response < tm.Request || tm.Response > finished.UnixMilli())) {
		return tm, false
	}
	return tm, true
}

func firstPiOutput(u pi.Update) bool {
	if u["type"] != "message_update" {
		return false
	}
	delta, _ := u["assistantMessageEvent"].(map[string]any)
	switch delta["type"] {
	case "text_delta", "thinking_delta", "toolcall_delta":
		return true
	default:
		return false
	}
}

func (w *Worker) logPiPromptTiming(ctx context.Context, work repository.Work, turn repository.Turn, entered, submitted, accepted, firstOutput time.Time, refresh time.Duration) {
	if w.Log == nil {
		return
	}
	finished := time.Now()
	f := []any{"event", "pi.prompt_timing", "session_id", work.SessionID, "input_id", turn.Input.ID, "turn_id", turn.ID,
		"elapsed_ms", finished.Sub(submitted).Milliseconds(), "prompt_entry_to_submit_ms", submitted.Sub(entered).Milliseconds(),
		"assignment_refresh_ms", refresh.Milliseconds()}
	if !accepted.IsZero() {
		f = append(f, "prompt_ack_ms", accepted.Sub(submitted).Milliseconds())
	}
	if !firstOutput.IsZero() {
		f = append(f, "first_assistant_delta_ms", firstOutput.Sub(submitted).Milliseconds())
	}
	if dir, err := sessionNodePath("temp", work.SessionID); err == nil {
		if tm, ok := readPiPromptTiming(dir, turn.Input.ID, submitted, finished); ok {
			base := submitted.UnixMilli()
			f = append(f, "tools_ready_ms", tm.Ready-base, "tools_prepare_ms", tm.Prepare)
			if tm.Request != 0 {
				f = append(f, "provider_request_hook_ms", tm.Request-base)
			}
			if tm.Response != 0 {
				f = append(f, "provider_response_hook_ms", tm.Response-base)
			}
		}
	}
	w.Log.InfoContext(ctx, "Pi prompt timing", f...)
}

type promptFailureReason struct {
	stage string
	err   error
}

func (e promptFailureReason) Error() string { return e.stage }
func (e promptFailureReason) Unwrap() error { return e.err }

func promptFailure(stage string, err error) error {
	if err == nil {
		return nil
	}
	return promptFailureReason{stage: stage, err: err}
}

func promptErrorKind(err error) string {
	var setupFailure promptSetupError
	switch {
	case errors.As(err, &setupFailure):
		return string(setupFailure)
	case errors.Is(err, pi.ErrPromptAborted):
		return "pi_aborted"
	case errors.Is(err, pi.ErrPromptModel):
		return "model_error"
	case errors.Is(err, pi.ErrPromptTruncated):
		return "model_output_truncated"
	case errors.Is(err, pi.ErrToolBatchSettled):
		return "unexpected_tool_batch_end"
	case errors.Is(err, repository.ErrStale):
		return "stale_assignment"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "pi_stream_closed"
	default:
		return "unclassified"
	}
}

func (w *Worker) logPromptFailure(ctx context.Context, work repository.Work, turn repository.Turn, cause, err error) {
	if w.Log == nil || (cause == nil && err == nil) {
		return
	}
	stage := "pi_prompt"
	var reason promptFailureReason
	if errors.As(cause, &reason) {
		stage = reason.stage
	} else if cause != nil {
		stage = "worker_context"
	}
	if cause == nil {
		cause = err
	}
	// Do not log raw Pi/provider text, input, tool arguments, or credentials.
	w.Log.WarnContext(ctx, "Execution prompt failed", "event", "turn.prompt_failed",
		"session_id", work.SessionID, "turn_id", turn.ID, "input_id", turn.Input.ID,
		"stage", stage, "kind", promptErrorKind(cause))
}
