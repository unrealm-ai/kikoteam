package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestLocalCodexAuthenticatedEphemeralTurn(t *testing.T) {
	for _, tc := range []struct{ name, model, turnStatus, token, want string }{
		{"success", "test-sol", "completed", "token", ""},
		{"model denied", "unknown", "completed", "token", "没有该模型"},
		{"failed turn", "test-sol", "failed", "token", "未完成文字测试"},
		{"auth denied", "test-sol", "completed", "incorrect", "无法连接"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Errorf("upgrade: %v", err)
					return
				}
				defer func() { _ = conn.Close() }()
				for {
					var req struct {
						ID     int
						Method string
						Params map[string]any
					}
					if conn.ReadJSON(&req) != nil {
						return
					}
					var value any
					switch req.Method {
					case "initialize":
						value = map[string]any{}
					case "initialized":
						continue
					case "account/read":
						value = map[string]any{"account": map[string]any{"type": "chatgpt"}}
					case "model/list":
						if req.Params["includeHidden"] != false {
							t.Error("probe should not include internal model catalog entries")
						}
						if req.Params["cursor"] == nil {
							value = map[string]any{"data": []any{}, "nextCursor": "next"}
						} else {
							value = map[string]any{"data": []map[string]any{{"id": "test-sol", "defaultReasoningEffort": "medium", "supportedReasoningEfforts": []map[string]string{{"reasoningEffort": "medium"}, {"reasoningEffort": "ultra"}}}}}
						}
					case "thread/start":
						if req.Params["model"] != "test-sol" || req.Params["ephemeral"] != true || req.Params["approvalPolicy"] != "never" {
							t.Errorf("unexpected thread configuration: %v", req.Params)
						}
						value = map[string]any{"thread": map[string]any{"id": "t"}}
					case "turn/start":
						if req.Params["effort"] != "medium" {
							t.Error("probe did not use the advertised default")
						}
						value = map[string]any{"turn": map[string]any{"id": "r"}}
					default:
						t.Errorf("unexpected method: %s", req.Method)
						return
					}
					if err = conn.WriteJSON(map[string]any{"id": req.ID, "result": value}); err != nil {
						return
					}
					if req.Method == "turn/start" {
						if err = conn.WriteJSON(map[string]any{"method": "item/agentMessage/delta", "params": map[string]any{"threadId": "t", "turnId": "r", "delta": "KIKO_CODEX_OK"}}); err != nil {
							return
						}
						if err = conn.WriteJSON(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "t", "turn": map[string]any{"id": "r", "status": tc.turnStatus}}}); err != nil {
							t.Error(err)
						}
						return
					}
				}
			}))
			defer server.Close()
			p, err := NewLocalCodexProbe("ws"+strings.TrimPrefix(server.URL, "http"), tc.token)
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := p.Verify(context.Background(), tc.model)
			if err == nil && (catalog == nil || catalog.Default != "medium" || len(catalog.Options) != 2 || catalog.Options[1] != "ultra") {
				t.Fatalf("unexpected reasoning catalog: %+v", catalog)
			}
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v; expected %q", err, tc.want)
			}
		})
	}
}

func TestLocalCodexEndpointConfigIsLocalOnly(t *testing.T) {
	for _, value := range []string{"ws://evil.example:1234", "ws://localhost/?token=secret", "https://localhost", "ws://credential@localhost"} {
		if _, err := NewLocalCodexProbe(value, "token"); err == nil {
			t.Fatalf("unexpectedly accepted %s", value)
		}
	}
	if p, err := NewLocalCodexProbe("", ""); p != nil || err != nil {
		t.Fatalf("optional deployment config: %v %v", p, err)
	}
}
