package runtime

import (
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

func TestCodexXiaohongshuKeepsTheManagerGrantedToolsAndBudget(t *testing.T) {
	const backend = "http://manager.internal:8080"
	for _, tc := range []struct {
		name, conversation string
		chat, signed       bool
		want               []string
	}{
		{"chat", "conversation", true, true, []string{"list_accounts", "post_comment", "publish_note"}},
		{"conversation task", "conversation", false, true, []string{"list_accounts", "post_comment", "publish_note"}},
		{"standalone trigger task", "", false, true, []string{"list_accounts", "post_comment"}},
		{"no capability", "conversation", true, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := integration.HarnessConfig{ConversationID: tc.conversation}
			if tc.signed {
				cfg.XiaohongshuToken = "fixture"
			}
			prepared := pi.Config{Chat: tc.chat, ChatMCP: map[string]pi.ChatMCPServer{},
				RelayServers: map[string]pi.RelayServer{}, RelayHeaders: map[string]map[string]string{}}
			(&Worker{Backend: &integration.Backend{URL: backend}}).configureBusinessTools(&prepared, cfg)
			got := labServers(prepared, integration.Endpoint{}, backend, false)["xiaohongshu"]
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
	base := pi.ChatMCPServer{
		URL: backend + "/mcp/platform-plugins/xiaohongshu", Headers: map[string]string{"Authorization": "Bearer fixture"},
		Timeout: 465, RequiredTools: []string{"list_accounts", "task_card_create"},
	}
	for _, tc := range []struct {
		name string
		edit func(*pi.ChatMCPServer)
	}{
		{"other destination", func(s *pi.ChatMCPServer) { s.URL = "http://127.0.0.1:9001/mcp/platform-plugins/xiaohongshu" }},
		{"other Manager endpoint", func(s *pi.ChatMCPServer) { s.URL = backend + "/mcp/other" }},
		{"no grant", func(s *pi.ChatMCPServer) { s.Headers = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.edit(&cfg)
			servers := labServers(pi.Config{ChatMCP: map[string]pi.ChatMCPServer{"xiaohongshu": cfg}}, integration.Endpoint{}, backend, false)
			if _, ok := servers["xiaohongshu"]; ok {
				t.Fatal("CX mounted an unauthorized Xiaohongshu endpoint")
			}
		})
	}
	got := labServers(pi.Config{ChatMCP: map[string]pi.ChatMCPServer{"xiaohongshu": base}}, integration.Endpoint{}, backend, false)
	if !slices.Equal(got["xiaohongshu"].Tools, []string{"list_accounts"}) {
		t.Fatalf("Xiaohongshu acquired another platform tool: %v", got["xiaohongshu"].Tools)
	}
}
