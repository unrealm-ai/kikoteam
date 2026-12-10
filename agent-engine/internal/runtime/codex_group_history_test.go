package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

func TestCodexGroupHistoryThroughBridge(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	const token = "fixture-group-history-grant"
	contextRef, queryID := NewID(), NewID()
	want := []string{"group_history_get_query", "group_history_list_contexts", "group_history_read_messages"}
	catalogue := toolcontract.MustCatalogJSON(false, want...)
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp/group-history" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("group-history request did not use the existing signed Manager route")
			http.Error(w, "missing grant", http.StatusUnauthorized)
			return
		}
		var request struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments map[string]string
			}
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			http.Error(w, "invalid JSON-RPC", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var result any
		switch request.Method {
		case "tools/list":
			result = map[string]any{"tools": json.RawMessage(catalogue)}
		case "tools/call":
			var reply string
			switch request.Params.Name {
			case "group_history_list_contexts":
				reply = contextRef
			case "group_history_read_messages":
				if request.Params.Arguments["context_ref"] == contextRef {
					reply = queryID
				}
			case "group_history_get_query":
				if request.Params.Arguments["query_id"] == queryID {
					reply = "fixture history page"
				}
			}
			if reply == "" {
				http.Error(w, "unexpected tool or arguments", http.StatusBadRequest)
				return
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": reply}}}
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
			return
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer manager.Close()

	worker := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: manager.URL}}
	bridgeHTTP := httptest.NewUnstartedServer(nil)
	origin := "http://" + bridgeHTTP.Listener.Addr().String()
	bridge, err := codexlab.NewMCPBridge(origin, origin, manager.URL)
	if err != nil {
		t.Fatal(err)
	}
	bridgeHTTP.Config.Handler = bridge
	bridgeHTTP.Start()
	defer bridgeHTTP.Close()

	for _, onHost := range []bool{true, false} {
		for _, mode := range []string{"chat", "task"} {
			t.Run(fmt.Sprintf("%s/host=%t", mode, onHost), func(t *testing.T) {
				work := repository.Work{WorkspaceID: NewID(), AgentID: NewID(), ConversationID: NewID(), Mode: mode, Assignment: repository.Assignment{SessionID: NewID()}}
				if mode == "task" {
					work.TaskID = NewID()
				}
				cfg := integration.HarnessConfig{WorkspaceID: work.WorkspaceID, AgentID: work.AgentID, ConversationID: work.ConversationID, TaskID: work.TaskID, SessionID: work.SessionID, Mode: work.Mode, ChatExecution: true, GroupHistoryToken: token}
				out, _, err := worker.prepareConfiguration(t.Context(), work, repository.Turn{}, cfg, integration.Endpoint{})
				if err != nil {
					t.Fatal(err)
				}
				servers := labServers(out.SessionConfig, out.TaskSpaceHistory, integration.Endpoint{}, manager.URL, false)
				registered, cleanup, err := bridge.Register(servers, onHost)
				if err != nil {
					t.Fatal(err)
				}
				defer cleanup()
				group := registered["group_history"]
				if !reflect.DeepEqual(group.Tools, want) || len(group.Headers) != 0 {
					t.Fatalf("unexpected host/client catalogue: %v", group.Tools)
				}
				post := func(payload string) string {
					t.Helper()
					req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, group.URL, strings.NewReader(payload))
					if err != nil {
						t.Fatal(err)
					}
					req.Header.Set("Content-Type", "application/json")
					resp, err := bridgeHTTP.Client().Do(req)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = resp.Body.Close() }()
					body, err := io.ReadAll(resp.Body)
					if err != nil || resp.StatusCode != http.StatusOK {
						t.Fatalf("unexpected MCP response: status=%d read=%v", resp.StatusCode, err)
					}
					return string(body)
				}
				list := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
				for _, tool := range want {
					if !strings.Contains(list, tool) {
						t.Fatalf("tool missing from Manager catalogue: %s", tool)
					}
				}
				for i, call := range []struct{ tool, arguments, reply string }{
					{"group_history_list_contexts", `{}`, contextRef},
					{"group_history_read_messages", fmt.Sprintf(`{"context_ref":%q}`, contextRef), queryID},
					{"group_history_get_query", fmt.Sprintf(`{"query_id":%q}`, queryID), "fixture history page"},
				} {
					result := post(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, i+2, call.tool, call.arguments))
					if !strings.Contains(result, call.reply) {
						t.Fatalf("tool result did not come from Manager: %s", call.tool)
					}
				}
			})
		}
	}
}

func TestCodexGroupHistoryRequiresManagerGrant(t *testing.T) {
	const backend = "http://backend:8080"
	for _, tc := range []struct {
		name  string
		entry harness.ChatMCPServer
	}{
		{"no authorization", harness.ChatMCPServer{URL: backend + "/mcp/group-history"}},
		{"not Manager group history", harness.ChatMCPServer{URL: "http://127.0.0.1:9999/mcp/group-history", Headers: map[string]string{"Authorization": "Bearer fixture"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := harness.SessionConfig{Chat: true, ChatMCP: map[string]harness.ChatMCPServer{"group_history": tc.entry}}
			if _, ok := labServers(c, harness.AuthorizedRoute{}, integration.Endpoint{}, backend, false)["group_history"]; ok {
				t.Fatal("registered group history without a Manager grant")
			}
		})
	}
}
