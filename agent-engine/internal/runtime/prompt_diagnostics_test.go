package runtime

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestChatMCPReadinessRedactsUnexpectedAndStaleInput(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "human-tools.json.mcp-readiness")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"input":"current","missing":["task_delegation"],"elapsed_ms":3250,"outcome":"recovered"}`)
	if got, ok := readChatMCPReadiness(dir, "current"); !ok || got.ElapsedMS != 3250 || got.Outcome != "recovered" {
		t.Fatalf("invalid current readiness trace: %+v (%v)", got, ok)
	}
	if _, ok := readChatMCPReadiness(dir, "older"); ok {
		t.Fatal("read stale diagnostic")
	}
	write(`{"input":"current","missing":[],"elapsed_ms":1620,"outcome":"ready","delegation":{"catalogue_seen_ms":1600,"required_visible_ms":1601,"required_active_ms":1618,"visible_count":12,"required_count":1}}`)
	if got, ok := readChatMCPReadiness(dir, "current"); !ok || got.Delegation == nil || got.Delegation.RequiredActiveMS != 1618 {
		t.Fatalf("invalid successful catalog timings: %+v (%t)", got, ok)
	}

	for _, data := range []string{
		`{"input":"current","missing":["Bearer SECRET"],"elapsed_ms":3250,"outcome":"failed"}`,
		`{"input":"current","missing":["builtin"],"elapsed_ms":3250,"outcome":"PRIVATE-DETAIL"}`,
		`{"input":"current","missing":[],"elapsed_ms":3250,"outcome":"ready","delegation":{"catalogue_seen_ms":999999,"required_visible_ms":1,"required_active_ms":1,"visible_count":12,"required_count":1}}`,

		`{"input":"current","missing":["builtin"],"elapsed_ms":3250,"outcome":"failed"}` + strings.Repeat(" ", 2048),
	} {
		write(data)
		if _, ok := readChatMCPReadiness(dir, "current"); ok {
			t.Fatal("read invalid diagnostic")
		}
	}
}

func TestPromptFailureDiagnosticsPreferFirstCauseAndRedactRawError(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(promptFailure("steering", errors.Join(context.DeadlineExceeded, errors.New("PRIVATE-DETAIL"))))
	cancel(promptFailure("boundary_poll", errors.New("later failure")))
	var buf bytes.Buffer
	w := Worker{Log: slog.New(slog.NewJSONHandler(&buf, nil))}
	w.logPromptFailure(ctx, repository.Work{}, repository.Turn{}, context.Cause(ctx), pi.ErrPromptAborted)
	if got := buf.String(); !strings.Contains(got, `"stage":"steering"`) ||
		!strings.Contains(got, `"kind":"deadline_exceeded"`) || strings.Contains(got, "PRIVATE-DETAIL") ||
		strings.Contains(got, "later failure") {
		t.Fatalf("unexpected diagnostic: %s", got)
	}
	buf.Reset()
	w.logPromptFailure(t.Context(), repository.Work{}, repository.Turn{}, nil, pi.ErrPromptAborted)
	if got := buf.String(); !strings.Contains(got, `"stage":"pi_prompt"`) || !strings.Contains(got, `"kind":"pi_aborted"`) {
		t.Fatalf("unexpected Pi diagnostic: %s", got)
	}
}

func TestPiPromptTimingRejectsStaleAndInvalidMeasurements(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "human-tools.json.prompt-timing")
	submitted, finished := time.UnixMilli(1000), time.UnixMilli(1300)
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"input":"current","tools_ready_at_ms":1100,"tools_prepare_ms":80,"provider_request_hook_at_ms":1150,"provider_response_hook_at_ms":1200}`)
	if tm, ok := readPiPromptTiming(dir, "current", submitted, finished); !ok || tm.Prepare != 80 || tm.Response != 1200 {
		t.Fatalf("invalid prompt timings: %+v (%t)", tm, ok)
	}
	if _, ok := readPiPromptTiming(dir, "later", submitted, finished); ok {
		t.Fatal("diagnostics leaked between inputs")
	}
	for _, bad := range []string{
		`{"input":"current","tools_ready_at_ms":999,"tools_prepare_ms":1}`,
		`{"input":"current","tools_ready_at_ms":1100,"tools_prepare_ms":103}`,
		`{"input":"current","tools_ready_at_ms":1100,"provider_request_hook_at_ms":1099}`,
		`{"input":"current","tools_ready_at_ms":1100,"provider_response_hook_at_ms":1240}`,
		`{"input":"current","tools_ready_at_ms":1100,"provider_request_hook_at_ms":1170,"provider_response_hook_at_ms":1301}`,
	} {
		write(bad)
		if _, ok := readPiPromptTiming(dir, "current", submitted, finished); ok {
			t.Fatalf("accepted impossible timing: %s", bad)
		}
	}
}

func TestFirstPiOutputRequiresStreamDelta(t *testing.T) {
	for kind, want := range map[string]bool{"start": false, "text_delta": true, "thinking_delta": true, "toolcall_delta": true} {
		event, _ := pi.ProjectUpdate(pi.Update{"type": "message_update", "assistantMessageEvent": map[string]any{"type": kind}})
		got := firstPiOutput(event)
		if got != want {
			t.Errorf("%s: got %t, want %t", kind, got, want)
		}
	}
}
