package pi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNativeRPCChatOmitsOnlyRuntimeCWD(t *testing.T) {
	const project = "/user/chosen/project"
	const policy = "Keep this system instruction"
	const tool = "mcp__fixture__inspect"
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct{ ProtocolVersion string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": req.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "inspect", "description": "Inspect fixture", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "fixture-receipt"}}}
		default:
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer mcp.Close()

	seen := make(chan string, 8)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var req struct {
			Messages []struct {
				Role    string
				Content any
			}
		}
		if err := json.Unmarshal(raw, &req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid fixture request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seen <- string(raw)
		last := req.Messages[len(req.Messages)-1]
		if last.Role == "user" && strings.Contains(assistantFixtureInputText(last.Content), "call the fixture") {
			writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_fixture", "type": "function", "function": map[string]string{"name": tool, "arguments": "{}"}}}}, "tool_calls")
			return
		}
		writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "content": "done"}, "stop")
	}))
	defer provider.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cfg := upstreamConfig(t, provider.URL+"/v1")
	cfg.Instruction = policy
	cfg.MCP = map[string]any{"fixture": map[string]any{"url": mcp.URL, "exposure": "direct"}}
	assertRequest := func(cwd bool, markers ...string) {
		t.Helper()
		select {
		case body := <-seen:
			if got := strings.Contains(body, "<cwd>") || strings.Contains(body, cfg.RuntimeDirectory+"/work"); got != cwd {
				t.Errorf("runtime cwd present = %t, want %t", got, cwd)
			}
			for _, marker := range append([]string{policy, project}, markers...) {
				if !strings.Contains(body, marker) {
					t.Errorf("request lost %q", marker)
				}
			}
		default:
			t.Fatal("model endpoint was not reached")
		}
	}
	run := func(config Config, session, prompt string) string {
		t.Helper()
		c, err := Start(ctx, config, session)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := c.Close(); err != nil {
				t.Error(err)
			}
		}()
		if _, err = c.Prompt(ctx, prompt, nil, func(Update) {}); err != nil {
			t.Fatal(err)
		}
		return c.SessionID()
	}

	// Chat and its next model call after a real native MCP loop.
	run(cfg, "", "call the fixture for "+project)
	assertRequest(false, tool)
	assertRequest(false, tool, "fixture-receipt")

	// Unfiltered task is also a stand-in for an old native session whose saved
	// system message still has cwd. Resume the same file in the patched chat.
	cfg = upstreamConfig(t, provider.URL+"/v1")
	cfg.Instruction = policy
	cfg.Chat = false
	id := run(cfg, "", "old session "+project)
	assertRequest(true)
	cfg.Chat = true
	run(cfg, id, "resume "+project)
	assertRequest(false, "old session", "resume")
}
