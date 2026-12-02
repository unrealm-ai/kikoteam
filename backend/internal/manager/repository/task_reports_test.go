package repository

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestTaskReportGroupsOmitPrivateFailureAndConfirmationDetails(t *testing.T) {
	for _, tc := range []struct {
		status string
		code   string
	}{
		{"failed", "execution_failed"},
		{"interrupted", "engine_restarted"},
		{"awaiting_confirmation", "awaiting_confirmation"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			src := reportSource{status: tc.status, reasonCode: tc.code, text: "找不到文件 private-value", unknown: true,
				confirmation: &reportConfirmation{Reference: "H-private", Kind: "decision"}}
			raw := taskReportText(src, service.TaskResult{})
			body := raw[strings.LastIndexByte(raw, '\n')+1:]
			var got map[string]any
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatal(err)
			}
			if got["outcome"] != tc.status || got["has_unknown_tool_results"] != true || got["unverified_blocker"] != nil ||
				got["confirmation"] != nil || strings.Contains(raw, "private") {
				t.Fatalf("unexpected group report: %s", raw)
			}
		})
	}
}

func TestTaskReportDoesNotEchoUnrecognizedErrorCodes(t *testing.T) {
	code, message := publicReportDiagnostic("failed", "UNSAFE_RAW_ERROR")
	if code != "" || strings.Contains(message, "UNSAFE_RAW_ERROR") || !strings.Contains(message, "未核实") {
		t.Fatal(code, message)
	}
}
