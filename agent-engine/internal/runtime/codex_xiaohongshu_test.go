package runtime

import (
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
)

func TestCodexXiaohongshuKeepsTheManagerGrantedToolsAndBudget(t *testing.T) {
	const backend = "http://manager.internal:8080"
	for _, tc := range []struct {
		name, conversation string
		chat, signed       bool
		want               []string
	}{
		{"chat", "conversation", true, true, []string{"xhs_list_accounts", "xhs_propose_comment", "xhs_propose_note", "xhs_submit_comment", "xhs_submit_note"}},
		{"conversation task", "conversation", false, true, []string{"xhs_list_accounts", "xhs_propose_comment", "xhs_propose_note", "xhs_submit_comment", "xhs_submit_note"}},
		{"standalone trigger task", "", false, true, []string{"xhs_list_accounts", "xhs_propose_comment", "xhs_submit_comment"}},
		{"no capability", "conversation", true, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := integration.HarnessConfig{ConversationID: tc.conversation}
			if tc.signed {
				cfg.XiaohongshuToken = "fixture"
			}
			prepared := preparedSession{SessionConfig: harness.SessionConfig{Chat: tc.chat, ChatMCP: map[string]harness.ChatMCPServer{},
				RelayServers: map[string]harness.RelayServer{}, RelayHeaders: map[string]map[string]string{}}}
			(&Worker{Backend: &integration.Backend{URL: backend}}).configureBusinessTools(&prepared, cfg)
			got := labServers(prepared.SessionConfig, prepared.TaskSpaceHistory, integration.Endpoint{}, backend, false)["xiaohongshu"]
			if !slices.Equal(got.Tools, tc.want) {
				t.Fatalf("tool set = %v, want %v", got.Tools, tc.want)
			}
			if tc.signed && (got.URL != backend+"/mcp/platform-plugins/xiaohongshu" ||
				got.Headers["Authorization"] != "Bearer fixture" || got.ToolTimeoutSeconds != 465) {
				t.Fatalf("wrong KIKO route, authorization, or timeout: %#v", got)
			}
		})
	}
}

func TestCodexXiaohongshuRejectsUnsignedOrMismatchedRoute(t *testing.T) {
	const backend = "http://manager.internal:8080"
	base := harness.ChatMCPServer{
		URL: backend + "/mcp/platform-plugins/xiaohongshu", Headers: map[string]string{"Authorization": "Bearer fixture"},
		Timeout: 465, RequiredTools: []string{"xhs_list_accounts", "task_card_create"},
	}
	for _, tc := range []struct {
		name string
		edit func(*harness.ChatMCPServer)
	}{
		{"other destination", func(s *harness.ChatMCPServer) { s.URL = "http://127.0.0.1:9001/mcp/platform-plugins/xiaohongshu" }},
		{"other Manager endpoint", func(s *harness.ChatMCPServer) { s.URL = backend + "/mcp/other" }},
		{"no grant", func(s *harness.ChatMCPServer) { s.Headers = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.edit(&cfg)
			servers := labServers(harness.SessionConfig{ChatMCP: map[string]harness.ChatMCPServer{"xiaohongshu": cfg}}, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, false)
			if _, ok := servers["xiaohongshu"]; ok {
				t.Fatal("CX mounted an unauthorized Xiaohongshu endpoint")
			}
		})
	}
	got := labServers(harness.SessionConfig{ChatMCP: map[string]harness.ChatMCPServer{"xiaohongshu": base}}, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, false)
	if !slices.Equal(got["xiaohongshu"].Tools, []string{"xhs_list_accounts"}) {
		t.Fatalf("Xiaohongshu acquired another platform tool: %v", got["xiaohongshu"].Tools)
	}
}
