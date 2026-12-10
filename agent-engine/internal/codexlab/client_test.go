package codexlab

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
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
	got, ok := projectItem("item/completed", item)
	if !ok || got.Kind != harness.ToolFinished || got.Tool.Failed || got.Tool.ID != "synthetic" {
		t.Fatalf("bad normalized MCP result: %#v", got)
	}
	item["status"] = "failed"
	if got, ok := projectItem("item/completed", item); !ok || !got.Tool.Failed {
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
			case "thread/read":
				result["thread"] = map[string]any{"id": "local-thread", "status": map[string]string{"type": "idle"}}
			case "thread/start", "thread/resume":
				config := req.Params["config"].(map[string]any)
				servers := config["mcp_servers"].(map[string]any)
				for _, name := range []string{"bridged", "empty_headers"} {
					if headers, exists := servers[name].(map[string]any)["http_headers"]; exists {
						t.Errorf("%s: absent headers must be omitted, got %v", name, headers)
					}
				}
				if toolTimeout := servers["bridged"].(map[string]any)["tool_timeout_sec"]; toolTimeout != float64(465) {
					t.Errorf("business tool timeout not applied: %v", toolTimeout)
				}
				if _, ok := servers["empty_headers"].(map[string]any)["tool_timeout_sec"]; ok {
					t.Error("default MCP server unexpectedly changed its timeout")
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
		"bridged":       {URL: "http://127.0.0.1:7001/mcp", Tools: []string{"read"}, ToolTimeoutSeconds: 465},
		"empty_headers": {URL: "http://127.0.0.1:7002/mcp", Tools: []string{"read"}, Headers: map[string]string{}},
		"direct":        {URL: "http://127.0.0.1:7003/mcp", Tools: []string{"read"}, Headers: map[string]string{"X-Kiko-Fixture": "fixture"}},
	}
	for _, native := range []string{"", "local-thread"} {
		c, err := Start(t.Context(), "fixture-sol", t.TempDir(), "", native, servers, Provider{Protocol: "codex_local", Effort: "ultra", TrustedCompletion: "Synthetic verified receipt"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.RunTurn(t.Context(), "synthetic", nil, func(harness.Event) {})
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
		got, ok := projectItem(tt.method, item)
		if ok != tt.visible || tt.visible && (got.Kind != harness.AssistantMessage || got.Commentary != tt.intermediate) {
			t.Fatalf("phase %s %s: %v", tt.phase, tt.method, got)
		}
	}
	item["type"] = "reasoning"
	if got, ok := projectItem("item/completed", item); ok {
		t.Fatalf("reasoning projected as a user reply: %v", got)
	}
}

func TestManagedLocalCodexHotLoadsOnlyVerifiedConnection(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(localcodex.DirectoryEnv, dir)
	t.Setenv(localcodex.AddressEnv, "ws://localhost:9999/")
	t.Setenv(localcodex.TokenEnv, "must-not-fallback")
	c := localcodex.Connection{Address: "ws://host.docker.internal:4186/", Token: "test-token"}
	if err := os.WriteFile(filepath.Join(dir, localcodex.OfferedFile), []byte(localcodex.AddressEnv+"="+c.Address+"\n"+localcodex.TokenEnv+"="+c.Token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EndpointForProtocol("codex_local"); err == nil {
		t.Fatal("unverified connection or legacy fallback became active")
	}
	if err := localcodex.Activate(dir, c); err != nil {
		t.Fatal(err)
	}
	if u, token, err := EndpointForProtocol("codex_local"); err != nil || u.String() != c.Address || token != c.Token {
		t.Fatalf("did not hot-load the tested connection: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, localcodex.ActiveFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EndpointForProtocol("codex_local"); err == nil {
		t.Fatal("deleted verified file still active")
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "ws://localhost:4187/")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "separate-responses-token")
	if u, token, err := EndpointForProtocol("openai_responses"); err != nil || u.Port() != "4187" || token != "separate-responses-token" {
		t.Fatalf("local state affected API transport: %v", err)
	}
}

func TestCodexHostAliasesKeepLoopbackLocal(t *testing.T) {
	t.Setenv(localcodex.DirectoryEnv, "")
	t.Setenv(localcodex.TokenEnv, "fixture-local-capability")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "fixture-api-capability")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN_FILE", "")
	for _, tc := range []struct {
		protocol, env, address string
		onHost                 bool
	}{
		{"codex_local", localcodex.AddressEnv, "ws://HOST.DOCKER.INTERNAL:4186/", true},
		{"codex_local", localcodex.AddressEnv, "ws://kiko-local-codex.invalid:4186/", true},
		{"codex_local", localcodex.AddressEnv, "ws://127.0.0.1:4186/", false},
		{"codex_local", localcodex.AddressEnv, "ws://[::1]:4186/", false},
		{"openai_responses", "KIKO_RESPONSES_CODEX_WS_URL", "ws://127.0.0.1:4187/", false},
	} {
		t.Setenv(tc.env, tc.address)
		endpoint, err := ResolveEndpoint(tc.protocol)
		if err != nil || endpoint.OnHost() != tc.onHost {
			t.Errorf("%s at %s: OnHost = %v, err = %v", tc.protocol, tc.address, endpoint.OnHost(), err)
		}
	}
}

func TestAPITokenFileIsPrivateAndExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capability")
	if err := os.WriteFile(path, []byte("synthetic-api-capability\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "ws://127.0.0.1:4187/")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN_FILE", path)
	if endpoint, token, err := EndpointForProtocol("openai_responses"); err != nil || endpoint.Port() != "4187" || token != "synthetic-api-capability" {
		t.Fatalf("private file not used: %v", err)
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "conflicting-source")
	if _, _, err := EndpointForProtocol("openai_responses"); err == nil {
		t.Fatal("ambiguous API credential accepted")
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EndpointForProtocol("openai_responses"); err == nil {
		t.Fatal("group- or world-readable API credential accepted")
	}
}

func TestCodexWaitsForOrphanedTurnAndRebindsWithoutSubmitting(t *testing.T) {
	reads, resumes := make(chan int, 1), make(chan int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		socket, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = socket.Close() }()
		readCount, resumeCount := 0, 0
		defer func() { reads <- readCount; resumes <- resumeCount }()
		for {
			var req struct {
				ID     int
				Method string
				Params map[string]any
			}
			if socket.ReadJSON(&req) != nil {
				return
			}
			state := func(kind string) any {
				return map[string]any{"thread": map[string]any{"id": "owned-thread", "status": map[string]string{"type": kind}}}
			}
			var result any = map[string]any{}
			switch req.Method {
			case "initialized":
				continue
			case "initialize":
			case "account/read":
				result = map[string]any{"account": map[string]string{"type": "chatgpt"}}
			case "thread/resume":
				resumeCount++
				if resumeCount != 1 || readCount != 2 || req.Params["threadId"] != "owned-thread" || req.Params["config"] == nil {
					t.Error("first resume must wait for exact thread and apply the current tool config")
				}
				result = state("idle")
			case "thread/read":
				readCount++
				if req.Params["threadId"] != "owned-thread" || req.Params["includeTurns"] != false {
					t.Error("read must be scoped to thread status, not history")
				}
				if readCount == 1 {
					result = state("active")
				} else {
					result = state("idle")
				}
			case "mcpServerStatus/list":
				result = map[string]any{"data": []any{}}
			default:
				t.Errorf("unexpected %s before a newly admitted KIKO prompt", req.Method)
				return
			}
			if socket.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	t.Setenv(localcodex.DirectoryEnv, "")
	t.Setenv(localcodex.AddressEnv, "ws"+strings.TrimPrefix(server.URL, "http"))
	t.Setenv(localcodex.TokenEnv, "test")
	c, err := Start(t.Context(), "fixture-sol", t.TempDir(), "", "owned-thread", nil, Provider{Protocol: "codex_local"})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
	if gotReads, gotResumes := <-reads, <-resumes; gotReads != 2 || gotResumes != 1 {
		t.Fatalf("expected read until idle, one rebind, and no prompt: reads=%d resumes=%d", gotReads, gotResumes)
	}
}

func TestRunTurnSteeringAckIsNotAUserEventAndStopSettles(t *testing.T) {
	const thread, turn = "fixture-thread", "fixture-turn"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() {
			if err := ws.Close(); err != nil {
				t.Errorf("close fixture WebSocket: %v", err)
			}
		}()
		notify := func(method string, params map[string]any) error {
			params["threadId"] = thread
			params["turnId"] = turn
			return ws.WriteJSON(map[string]any{"method": method, "params": params})
		}
		for {
			var req struct {
				ID     int
				Method string
				Params map[string]any
			}
			if ws.ReadJSON(&req) != nil {
				return
			}
			result := map[string]any{}
			switch req.Method {
			case "initialized":
				continue
			case "initialize", "mcpServerStatus/list":
			case "account/read":
				result["account"] = map[string]string{"type": "chatgpt"}
			case "thread/start":
				result["thread"] = map[string]string{"id": thread}
			case "turn/start":
				result["turn"] = map[string]string{"id": turn}
			case "turn/steer", "turn/interrupt":
				if req.Params["threadId"] != thread {
					t.Error("request targeted the wrong native thread")
				}
				if req.Method == "turn/steer" && req.Params["expectedTurnId"] != turn {
					t.Error("steer lacked the active turn identity")
				}
				result["turnId"] = turn
			default:
				t.Errorf("unexpected method: %s", req.Method)
				return
			}
			if ws.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
			switch req.Method {
			case "turn/start":
				if notify("item/completed", map[string]any{"item": map[string]any{
					"id": "root", "type": "userMessage", "content": textInput("root"),
				}}) != nil {
					return
				}
			case "turn/steer":
				// No user item is issued for the queued input. Commentary can
				// still be delivered before the turn settles.
				if notify("item/completed", map[string]any{"item": map[string]string{
					"id": "comment", "type": "agentMessage", "phase": "commentary", "text": "working",
				}}) != nil {
					return
				}
			case "turn/interrupt":
				if notify("turn/completed", map[string]any{"turn": map[string]string{"id": turn, "status": "interrupted"}}) != nil {
					return
				}
			}
		}
	}))
	defer server.Close()
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws"+strings.TrimPrefix(server.URL, "http"))
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "fixture-token")
	t.Setenv("KIKO_LOCAL_CODEX_CONNECTION_DIR", "")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	c, err := Start(ctx, "fixture", t.TempDir(), "", "", nil, Provider{Protocol: "codex_local"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := c.Close(); err != nil {
			t.Errorf("close fixture Codex client: %v", err)
		}
	}()
	accepted := make(chan struct{})
	events := make(chan harness.Event, 8)
	done := make(chan error, 1)
	run, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		_, err := c.RunTurn(run, "root", func() { close(accepted) }, func(e harness.Event) { events <- e })
		done <- err
	}()
	select {
	case <-accepted:
	case <-ctx.Done():
		t.Fatal("root input not accepted")
	}
	if got, err := c.Steer(ctx, "follow-up"); err != nil || got != "accepted" {
		t.Fatalf("steer result=%q, error=%v", got, err)
	}
	if q, err := c.TakeQueue(ctx); err != nil || len(q) != 0 {
		t.Fatalf("fabricated removal proof: %v %v", q, err)
	}
	for _, want := range []harness.EventKind{harness.UserMessage, harness.AssistantMessage} {
		select {
		case event := <-events:
			if event.Kind != want || (want == harness.UserMessage && event.Text != "root") ||
				(want == harness.AssistantMessage && (!event.Commentary || event.Text != "working")) {
				t.Fatalf("unexpected event %#v, kind %v expected", event, want)
			}
		case <-ctx.Done():
			t.Fatal("native event missing")
		}
	}
	stop()
	select {
	case event := <-events:
		if event.Kind != harness.TurnSettled {
			t.Fatalf("unexpected event after stop: %#v", event)
		}
	case <-ctx.Done():
		t.Fatal("stop did not settle")
	}
	select {
	case err := <-done:
		if !errors.Is(err, harness.ErrTurnAborted) {
			t.Fatalf("wrong terminal status: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("stopped turn did not return")
	}
}
