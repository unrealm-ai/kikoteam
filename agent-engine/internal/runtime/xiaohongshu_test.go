package runtime

import (
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestXiaohongshuToolRegistrationMatchesExecutionContext(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	worker := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://backend.test"}}
	for _, tc := range []struct {
		name, mode, token, conv, space string
		report, correction             bool
		tools                          int
	}{
		{name: "conversation", mode: "task", token: "fixture", conv: "c", tools: 5},
		{name: "task space", mode: "task", token: "fixture", space: "space", tools: 3},
		{name: "chat", mode: "chat", token: "fixture", conv: "c"},
		{name: "no grant", mode: "task", conv: "c"},
		{name: "report", mode: "task", token: "fixture", conv: "c", report: true},
		{name: "revision", mode: "task", token: "fixture", conv: "c", correction: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, Mode: tc.mode, WorkspaceID: "w", AgentID: "a", ConversationID: tc.conv, TaskSpaceID: tc.space}
			if tc.mode == "task" {
				work.TaskID = "task"
			}
			cfg := integration.HarnessConfig{SessionID: work.SessionID, WorkspaceID: work.WorkspaceID, AgentID: work.AgentID, TaskID: work.TaskID, Mode: tc.mode, ConversationID: tc.conv, TaskSpaceID: tc.space, XiaohongshuToken: tc.token, ReportOnly: tc.report}
			out, _, err := worker.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "input", CorrectionOnly: tc.correction}}, cfg, integration.Endpoint{})
			if err != nil {
				t.Fatal(err)
			}
			entry, ok := out.RelayServers["xiaohongshu"]
			if ok != (tc.tools > 0) || len(entry.ToolExposure) != tc.tools {
				t.Fatalf("wrong relay: %#v", entry)
			}
			if ok && (entry.URL != "http://backend.test/mcp/platform-plugins/xiaohongshu" || out.RelayHeaders["xiaohongshu"]["Authorization"] != "Bearer fixture" ||
				entry.ToolExposure["xhs_list_accounts"] != "direct" || entry.ToolExposure["xhs_propose_comment"] != "direct" || entry.ToolExposure["xhs_submit_comment"] != "direct" ||
				(tc.tools == 5 && (entry.ToolExposure["xhs_propose_note"] != "direct" || entry.ToolExposure["xhs_submit_note"] != "direct"))) {
				t.Fatalf("invalid scoped relay: %#v", entry)
			}
		})
	}
}
