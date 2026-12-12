package runtime

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/builtin"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
)

func TestCodexLabSelectsCurrentAuthorizedTaskCardTools(t *testing.T) {
	const backend = "http://127.0.0.1:8080"
	c := harness.SessionConfig{ChatMCP: map[string]harness.ChatMCPServer{
		"task_cards": {
			URL:           backend + "/mcp/work-items/task-cards?profile=conversation",
			Headers:       map[string]string{"Authorization": "Bearer fixture"},
			RequiredTools: []string{"task_card_create", "task_card_get", "file_materialize", "task_card_submit_result"},
			ToolExposure:  map[string]string{"task_card_list": "direct", "task_card_stop": "hidden"},
		},
		"unrelated_plugin": {
			URL:           backend + "/mcp/plugin-relay",
			Headers:       map[string]string{"Authorization": "Bearer plugin-fixture"},
			RequiredTools: []string{"task_card_create"},
		},
		"task_delegation": {
			URL:           backend + "/mcp/task-delegation?profile=conversation",
			Headers:       map[string]string{"X-Kiko-Chat-Catalog": "fixture"},
			RequiredTools: []string{"task_card_start_sub_session"},
		},
	}}
	servers := labServers(c, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, true)
	if _, ok := servers["unrelated_plugin"]; ok {
		t.Fatal("matching tool name must not change a plugin grant into a platform grant")
	}
	if _, ok := servers["task_delegation"]; ok {
		t.Fatal("catalogue-only grant enabled a Codex tool route")
	}
	delegation := c.ChatMCP["task_delegation"]
	delegation.Headers["Authorization"] = "Bearer fixture"
	c.ChatMCP["task_delegation"] = delegation
	if _, ok := labServers(c, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, false)["task_delegation"]; ok {
		t.Fatal("delegation bearer alone granted a Codex sub-session tool")
	}
	if got := labServers(c, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, true)["task_delegation"].Tools; !reflect.DeepEqual(got, []string{"task_card_start_sub_session"}) {
		t.Fatalf("Codex sub-session tools = %v", got)
	}
	want := []string{"file_materialize", "task_card_create", "task_card_get", "task_card_list", "task_card_submit_result"}
	if got := servers["task_cards"].Tools; !reflect.DeepEqual(got, want) {
		t.Fatalf("Codex task-card tools = %v, want %v", got, want)
	}
}

func TestCodexBindsFullRunnerAndTaskFacingCardsSeparately(t *testing.T) {
	const backend = "http://127.0.0.1:8080"
	c := harness.SessionConfig{
		RelayServers: map[string]harness.RelayServer{
			"task_cards": {URL: backend + "/mcp/work-items/task-cards?profile=task", ToolExposure: map[string]string{
				"task_card_submit_result": "direct", "task_card_get": "direct", "save_artifact_to_task_card": "direct",
				"task_card_create": "hidden", "task_card_supplement": "deferred",
			}},
		},
		RelayHeaders: map[string]map[string]string{"task_cards": {"Authorization": "Bearer fixture"}},
	}
	servers := labServers(c, harness.AuthorizedRoute{}, integration.Endpoint{URL: "http://127.0.0.1:8082/mcp", Token: "runner"}, backend, false)
	card := servers["task_cards"]
	want := []string{"save_artifact_to_task_card", "task_card_get", "task_card_submit_result"}
	if !reflect.DeepEqual(card.Tools, want) || card.RequiredTool != "task_card_submit_result" {
		t.Fatalf("task grant projected incorrectly: %v", card.Tools)
	}
	if _, ok := servers["kiko_runner"]; ok {
		t.Fatal("legacy CX Runner server name was unexpectedly registered")
	}
	if runner := servers["builtin"]; !reflect.DeepEqual(runner.Tools, codexBuiltinNames) || runner.RequiredTool != "read" || runner.Headers[runnerProfileHeader] != "codex" {
		t.Fatalf("Runner grant projected incorrectly: %v", runner.Tools)
	}
}

func TestCodexHandoffRequiresReadAndDeliveryOnSignedCardsRoute(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cards, want bool
		tools       []string
	}{
		{name: "unavailable"},
		{name: "missing read", cards: true, tools: []string{"task_card_submit_result"}},
		{name: "missing delivery", cards: true, tools: []string{"task_card_get"}},
		{name: "ready", cards: true, tools: []string{"task_card_get", "task_card_submit_result"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers := map[string]codexlab.MCPServer{
				"external_plugin": {Tools: []string{"task_card_get", "task_card_submit_result"}},
			}
			if tc.cards {
				servers["task_cards"] = codexlab.MCPServer{Tools: tc.tools}
			}
			err := requireCodexHandoffCardTools(servers)
			if tc.want {
				if err != nil || !slices.Equal(servers["task_cards"].RequiredTools, tc.tools) {
					t.Fatalf("handoff must have both ready tools: %v, %v", err, servers["task_cards"].RequiredTools)
				}
			} else if !errors.Is(err, codexlab.ErrTaskCardMCPUnavailable) {
				t.Fatalf("unavailable card handoff entered model setup: %v", err)
			}
		})
	}
}

func TestSharedRunnerToolNamesMatchGeneratedCatalogue(t *testing.T) {
	var decoded struct {
		Tools []struct{ Name string }
	}
	if err := json.Unmarshal(builtin.Catalog, &decoded); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(decoded.Tools))
	for _, tool := range decoded.Tools {
		names = append(names, tool.Name)
	}
	want := slices.Clone(chatBuiltinNames)
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("generated Runner catalogue drift: got %v, want %v", names, want)
	}
}

func TestCodexRunnerCatalogueOnlyReplacesEdit(t *testing.T) {
	var pi, codex struct{ Tools []json.RawMessage }
	if err := json.Unmarshal(builtin.Catalog, &pi); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(builtin.CodexCatalog(), &codex); err != nil {
		t.Fatal(err)
	}
	if len(pi.Tools) != len(codex.Tools) || len(codex.Tools) != len(codexBuiltinNames) {
		t.Fatal("the Codex catalogue should replace, not add, an edit tool")
	}
	names := make([]string, 0, len(codex.Tools))
	for i, entry := range codex.Tools {
		var spec struct{ Name string }
		if err := json.Unmarshal(entry, &spec); err != nil {
			t.Fatal(err)
		}
		names = append(names, spec.Name)
		var prior struct{ Name string }
		if err := json.Unmarshal(pi.Tools[i], &prior); err != nil {
			t.Fatal(err)
		}
		if prior.Name == "edit" {
			if spec.Name != "apply_patch" || !json.Valid(entry) {
				t.Fatalf("expected CX patch contract, got %s", spec.Name)
			}
		} else {
			var a, b map[string]any
			if json.Unmarshal(entry, &a) != nil || json.Unmarshal(pi.Tools[i], &b) != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("shared schema changed for %s", spec.Name)
			}
		}
	}
	slices.Sort(names)
	want := slices.Clone(codexBuiltinNames)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("CX discovery and call allowlist disagree: %v", names)
	}
}
