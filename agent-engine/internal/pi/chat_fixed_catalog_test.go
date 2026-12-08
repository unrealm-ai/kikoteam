package pi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNativePiSeesSameCoreToolSchemasAcrossChatRounds(t *testing.T) {
	var mu sync.Mutex
	var catalogues []json.RawMessage
	lists := map[string]int{}
	var executed []string
	requested := map[string]bool{}
	fixture := map[string]string{"/delegation": "task_card_start_sub_session", "/confirmation": "task_card_confirmation_answer", "/task-cards": "task_card_get", "/progress": "task_card_update_progress", "/artifacts": "save_artifact_to_task_card", "/builtin": "read", "/plugin": "search", "/attachments": "file_materialize", "/management": "get_employee"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := fixture[r.URL.Path]; name != "" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var rpc struct {
				ID     json.RawMessage
				Method string
				Params struct {
					ProtocolVersion string
					Arguments       map[string]any
				}
			}
			if e := json.NewDecoder(r.Body).Decode(&rpc); e != nil {
				t.Error(e)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var result any
			switch rpc.Method {
			case "initialize":
				result = map[string]any{"protocolVersion": rpc.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
			case "tools/list":
				mu.Lock()
				lists[r.URL.Path]++
				mu.Unlock()
				result = map[string]any{"tools": []any{map[string]any{"name": name, "description": "fixture", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
			case "tools/call":
				mu.Lock()
				executed = append(executed, r.Header.Get("X-Fixture-Input"))
				mu.Unlock()
				if _, leaked := rpc.Params.Arguments["_kiko_internal_call"]; leaked {
					t.Error("transport ticket leaked to upstream")
				}
				result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "called"}}}
			default:
				w.WriteHeader(http.StatusAccepted)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if e := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result}); e != nil {
				t.Error(e)
			}
			return
		}
		var provider struct {
			Tools    json.RawMessage
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if e := json.NewDecoder(r.Body).Decode(&provider); e != nil {
			t.Error(e)
		}
		user := ""
		for _, message := range provider.Messages {
			if message.Role == "user" {
				user = ""
				if err := json.Unmarshal(message.Content, &user); err != nil || user == "" {
					for _, label := range []string{"report after reconnect", "ordinary", "comment", "report", "confirmation"} {
						if bytes.Contains(message.Content, []byte(label)) {
							user = label
							break
						}
					}
				}
			}
		}
		mu.Lock()
		call := !requested[user]
		if call {
			requested[user] = true
			catalogues = append(catalogues, provider.Tools)
		}
		mu.Unlock()
		if call {
			writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "tool_calls": []any{
				map[string]any{"id": "call_" + user, "type": "function", "function": map[string]string{"name": "mcp__task_delegation__task_card_start_sub_session", "arguments": "{}"}},
			}}, "tool_calls")
			return
		}
		writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "content": "done"}, "stop")
	}))
	defer server.Close()
	cfg := upstreamConfig(t, server.URL+"/v1")
	cfg.HumanToolsExtension = filepath.Join(filepath.Dir(filepath.Dir(cfg.Launcher)), "extensions", "human-tools.mjs")
	setRound := func(input string, writable bool) {
		t.Helper()
		cfg.HumanTools = HumanToolsConfig{Mode: "chat", Input: input, FixedChatCatalog: true, StableMCP: true,
			ReportOnly: strings.HasPrefix(input, "report"), PreserveAssistantCatalogue: input == "comment", CataloguePath: filepath.Join(cfg.Directory, "mcp-schemas.json")}
		if writable {
			cfg.HumanTools.CardConfirmationToken = "fixture-token"
		}
		cfg.ChatMCP = map[string]ChatMCPServer{}
		for family, path := range map[string]string{"task_delegation": "/delegation", "human_confirmation": "/confirmation", "task_cards": "/task-cards", "task_progress": "/progress", "artifacts": "/artifacts", "builtin": "/builtin", "plugin": "/plugin", "input_attachments": "/attachments", "employee_management": "/management"} {
			if (input == "comment" || strings.HasPrefix(input, "report")) && family == "employee_management" {
				continue
			}
			if strings.HasPrefix(input, "report") && (family == "builtin" || family == "plugin" || family == "input_attachments") {
				continue // Real Manager issues no credentials for these on a report.
			}
			cfg.ChatMCP[family] = ChatMCPServer{URL: server.URL + path, Headers: map[string]string{"X-Fixture-Input": input}, RequiredTools: []string{fixture[path]}}
		}
		if e := cfg.PrepareHumanTools(); e != nil {
			t.Fatal(e)
		}
	}
	setRound("ordinary", true)
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	var startup StartupTimings
	client, e := StartObserved(ctx, cfg, "", &startup)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := client.Close(); e != nil {
			t.Error(e)
		}
	}()
	if startup.Config <= 0 || startup.History <= 0 || startup.Spawn <= 0 || startup.RPCState <= 0 || startup.SessionMetadata <= 0 {
		t.Fatalf("real Pi startup did not measure every stage: %+v", startup)
	}
	for n, turn := range []string{"ordinary", "comment", "report", "confirmation"} {
		setRound(turn, n == 0)
		if _, e := client.Prompt(ctx, turn, nil, func(Update) {}); e != nil {
			t.Fatal(e)
		}
		raw, err := os.ReadFile(cfg.humanToolsPath() + ".prompt-timing")
		var timing struct {
			Input    string `json:"input"`
			Ready    int64  `json:"tools_ready_at_ms"`
			Request  int64  `json:"provider_request_hook_at_ms"`
			Response int64  `json:"provider_response_hook_at_ms"`
		}
		if err != nil || json.Unmarshal(raw, &timing) != nil || timing.Input != turn ||
			timing.Ready <= 0 || timing.Request < timing.Ready || timing.Response < timing.Request {
			t.Fatalf("native Pi did not report all timing hooks for %s: %+v (%v)", turn, timing, err)
		}
	}
	session := client.SessionID()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	setRound("report after reconnect", false)
	client, e = StartObserved(ctx, cfg, session, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := client.Prompt(ctx, "report after reconnect", nil, func(Update) {}); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lists) != len(fixture) {
		t.Errorf("expected all catalogues to be listed: %v", lists)
	}
	for path, count := range lists {
		want := 2 // Core discovery is revalidated after Pi's restart.
		if path == "/builtin" || path == "/plugin" || path == "/attachments" || path == "/management" {
			want = 1 // No stale execution endpoint is contacted by the report.
		}
		if count != want {
			t.Errorf("%s listed %d times, want %d", path, count, want)
		}
	}
	if got := fmt.Sprint(executed); got != "[ordinary comment confirmation]" {
		t.Errorf("calls used the wrong per-input credentials: %s", got)
	}
	if len(catalogues) != 5 {
		t.Fatalf("expected 5 provider requests, got %d", len(catalogues))
	}
	for _, required := range []string{"task_card_start_sub_session", "task_card_confirmation_answer", "task_card_confirmation_request", "task_card_handoff", "task_card_get", "task_card_update_progress", "save_artifact_to_task_card", "file_materialize", "__read", "__search", "__get_employee"} {
		if !bytes.Contains(catalogues[0], []byte(required)) {
			t.Fatalf("missing %s in %s", required, catalogues[0])
		}
	}
	for n, catalogue := range catalogues[1:] {
		if !bytes.Equal(catalogues[0], catalogue) {
			t.Fatalf("changed tool names, schemas or order in prompt %d", n+2)
		}
	}
}
