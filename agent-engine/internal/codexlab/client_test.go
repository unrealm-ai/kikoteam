package codexlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

func TestRejectsMissingModelOrNonLocalEndpoint(t *testing.T) {
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "synthetic-capability")
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://127.0.0.1:1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if c, err := Start(ctx, "", t.TempDir(), "", "", nil, Provider{Protocol: "codex_local"}); c != nil || err == nil {
		t.Fatal("must reject a missing model")
	}
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://192.0.2.1:1")
	if c, err := Start(ctx, "gpt-6.2-sol", t.TempDir(), "", "", nil, Provider{Protocol: "codex_local"}); c != nil || err == nil {
		t.Fatal("lab must refuse a non-loopback address")
	}
}
func TestProjectMCPItem(t *testing.T) {
	item := map[string]any{"type": "mcpToolCall", "id": "synthetic", "tool": "read", "server": "kiko_runner", "status": "completed", "result": "synthetic result"}
	got := projectItem("item/completed", item)
	if got["type"] != "tool_execution_end" || got["isError"] != false || got["toolCallId"] != "synthetic" {
		t.Fatalf("bad normalized MCP result: %#v", got)
	}
	item["status"] = "failed"
	if got := projectItem("item/completed", item); got["isError"] != true {
		t.Fatalf("failed native result not visible: %#v", got)
	}
}

func TestConfiguredEffortSentOnEveryTurn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		socket, e := upgrader.Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer socket.Close()
		for {
			var req struct {
				ID     int
				Method string
				Params map[string]any
			}
			if socket.ReadJSON(&req) != nil {
				return
			}
			result := map[string]any{}
			switch req.Method {
			case "initialized":
				continue
			case "initialize":
				capabilities, _ := req.Params["capabilities"].(map[string]any)
				if capabilities["experimentalApi"] != true || capabilities["requestAttestation"] != false {
					t.Error("trusted receipt injection did not explicitly negotiate its capability")
				}
			case "mcpServerStatus/list":
			case "thread/inject_items":
				items, _ := req.Params["items"].([]any)
				if len(items) != 1 || req.Params["threadId"] != "local-thread" {
					t.Errorf("invalid receipt injection: %v", req.Params)
					return
				}
				item, _ := items[0].(map[string]any)
				if item["role"] != "developer" || item["type"] != "message" {
					t.Error("trusted receipt was incorrectly inserted as user input")
				}
			case "account/read":
				result["account"] = map[string]string{"type": "chatgpt"}
			case "thread/start", "thread/resume":
				config := req.Params["config"].(map[string]any)
				servers := config["mcp_servers"].(map[string]any)
				for _, name := range []string{"bridged", "empty_headers"} {
					if headers, exists := servers[name].(map[string]any)["http_headers"]; exists {
						t.Errorf("%s: absent headers must be omitted, got %v", name, headers)
					}
				}
				direct := servers["direct"].(map[string]any)
				headers, _ := direct["http_headers"].(map[string]any)
				if headers["X-Kiko-Fixture"] != "fixture" {
					t.Error("non-empty configured headers were not sent")
				}
				result["thread"] = map[string]string{"id": "local-thread"}
			case "turn/start":
				if req.Params["effort"] != "ultra" || req.Params["threadId"] != "local-thread" {
					t.Errorf("wrong call: %v", req.Params)
				}
				result["turn"] = map[string]string{"id": "selected-turn"}
			default:
				t.Errorf("unexpected method: %s", req.Method)
				return
			}
			if socket.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
			if req.Method == "turn/start" {
				if socket.WriteJSON(map[string]any{"method": "turn/completed", "params": map[string]any{
					"threadId": "local-thread", "turn": map[string]string{"id": "selected-turn", "status": "completed"},
				}}) != nil {
					return
				}
			}
		}
	}))
	defer server.Close()
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws"+strings.TrimPrefix(server.URL, "http"))
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "fixture-token")
	servers := map[string]MCPServer{
		"bridged":       {URL: "http://127.0.0.1:7001/mcp", Tools: []string{"read"}},
		"empty_headers": {URL: "http://127.0.0.1:7002/mcp", Tools: []string{"read"}, Headers: map[string]string{}},
		"direct":        {URL: "http://127.0.0.1:7003/mcp", Tools: []string{"read"}, Headers: map[string]string{"X-Kiko-Fixture": "fixture"}},
	}
	for _, native := range []string{"", "local-thread"} {
		c, err := Start(t.Context(), "fixture-sol", t.TempDir(), "", native, servers, Provider{Protocol: "codex_local", Effort: "ultra", TrustedCompletion: "Synthetic verified receipt"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Prompt(t.Context(), "synthetic", nil, func(pi.Update) {})
		_ = c.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectCompletedUserFacingMessages(t *testing.T) {
	item := map[string]any{"type": "agentMessage", "id": "fixture", "text": "completed paragraph"}
	for _, tt := range []struct {
		phase, method         string
		visible, intermediate bool
	}{
		{"commentary", "item/completed", true, true},
		{"commentary", "item/started", false, false},
		{"final_answer", "item/completed", true, false},
		{"", "item/completed", true, false},
		{"partial_answer", "item/completed", false, false},
	} {
		item["phase"] = tt.phase
		got := projectItem(tt.method, item)
		if (got != nil) != tt.visible || tt.visible && (got["type"] != "message_end" || got["intermediate"] != tt.intermediate) {
			t.Fatalf("phase %s %s: %v", tt.phase, tt.method, got)
		}
	}
	item["type"] = "reasoning"
	if got := projectItem("item/completed", item); got != nil {
		t.Fatalf("reasoning projected as a user reply: %v", got)
	}
}
