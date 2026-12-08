package runtime

import (
	"reflect"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

func TestCodexLabSelectsCurrentAuthorizedTaskCardTools(t *testing.T) {
	const backend = "http://127.0.0.1:8080"
	c := pi.Config{ChatMCP: map[string]pi.ChatMCPServer{
		"task_cards": {
			URL:           backend + "/mcp/work-items/task-cards?profile=conversation",
			Headers:       map[string]string{"Authorization": "Bearer fixture"},
			RequiredTools: []string{"task_card_create", "task_card_get", "file_materialize", "task_card_submit_result"},
			ToolExposure:  map[string]string{"task_card_list": "direct", "task_card_stop": "hidden"},
		},
		"task_delegation": {
			URL:           backend + "/mcp/task-delegation?profile=conversation",
			Headers:       map[string]string{"X-Kiko-Chat-Catalog": "fixture"},
			RequiredTools: []string{"task_card_start_sub_session"},
		},
	}}
	servers := labServers(c, integration.Endpoint{}, backend, true)
	if _, ok := servers["task_delegation"]; ok {
		t.Fatal("catalogue-only grant enabled a Codex tool route")
	}
	delegation := c.ChatMCP["task_delegation"]
	delegation.Headers["Authorization"] = "Bearer fixture"
	c.ChatMCP["task_delegation"] = delegation
	if _, ok := labServers(c, integration.Endpoint{}, backend, false)["task_delegation"]; ok {
		t.Fatal("delegation bearer alone granted a Codex sub-session tool")
	}
	if got := labServers(c, integration.Endpoint{}, backend, true)["task_delegation"].Tools; !reflect.DeepEqual(got, []string{"task_card_start_sub_session"}) {
		t.Fatalf("Codex sub-session tools = %v", got)
	}
	want := []string{"task_card_create", "task_card_get", "task_card_list"}
	if got := servers["task_cards"].Tools; !reflect.DeepEqual(got, want) {
		t.Fatalf("Codex task-card tools = %v, want %v", got, want)
	}
}
