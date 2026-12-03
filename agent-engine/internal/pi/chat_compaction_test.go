package pi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type compactionRequest struct {
	body    string
	summary bool
}

func TestNativeChatAsyncCompaction(t *testing.T) {
	for _, mode := range []string{"next_tool_turn", "idle_release", "native_threshold"} {
		t.Run(mode, func(t *testing.T) { testNativeChatCompaction(t, mode) })
	}
}

func testNativeChatCompaction(t *testing.T, mode string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	hold := make(chan struct{})
	var unblock sync.Once
	var summaries, toolCalls atomic.Int32
	var tokens atomic.Int32
	tokens.Store(400)
	seen := make(chan compactionRequest, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fixture" {
			compactionMCP(t, w, r, &toolCalls)
			return
		}
		var payload struct{ Messages []json.RawMessage }
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &payload) != nil || len(payload.Messages) == 0 {
			t.Error("invalid fixture provider request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := string(payload.Messages[len(payload.Messages)-1])
		body := string(raw)
		summary := strings.Contains(body, "You are a context summarization assistant")
		usage := tokens.Load()
		select {
		case seen <- compactionRequest{body, summary}:
		case <-r.Context().Done():
			return
		}
		if summary && summaries.Add(1) == 1 {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		reply := map[string]any{"role": "assistant", "content": strings.Repeat("y", 24000)}
		reason := "stop"
		switch {
		case summary:
			usage = 400
			reply["content"] = "fixture-compacted-prefix"
		case strings.Contains(last, "fixture-tool-trigger") && strings.Contains(last, `"role":"user"`):
			delete(reply, "content")
			reply["tool_calls"] = []any{map[string]any{"index": 0, "id": "fixture_call", "type": "function", "function": map[string]string{"name": "mcp__task_delegation__task_delegation_create_session", "arguments": "{}"}}}
			reason = "tool_calls"
		}
		writeCompactionSSE(t, w, r, reply, reason, usage)
	}))
	defer server.Close()
	defer unblock.Do(func() { close(hold) })

	cfg := upstreamConfig(t, server.URL+"/v1")
	cfg.Instruction = "Fixture chat policy"
	cfg.HumanToolsExtension = filepath.Join(filepath.Dir(filepath.Dir(cfg.Launcher)), "extensions", "human-tools.mjs")
	setTurn := func(input string) {
		t.Helper()
		cfg.HumanTools = HumanToolsConfig{Mode: "chat", Input: input}
		cfg.ChatMCP = map[string]ChatMCPServer{"task_delegation": {
			URL: server.URL + "/fixture", Headers: map[string]string{"X-Fixture-Input": input},
			RequiredTools: []string{"task_delegation_create_session"},
		}}
		if err := cfg.PrepareHumanTools(); err != nil {
			t.Fatal(err)
		}
	}
	setTurn("initial")
	start := func(id string) *Client {
		t.Helper()
		if err := cfg.PrepareHumanTools(); err != nil {
			t.Fatal(err)
		}
		c, err := Start(ctx, cfg, id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := c.Close(); err != nil {
				t.Error(err)
			}
		})
		return c
	}
	expectRequest := func(summary bool, markers ...string) {
		t.Helper()
		select {
		case req := <-seen:
			if req.summary != summary {
				t.Fatalf("summary request = %v, wanted %v", req.summary, summary)
			}
			if !summary && (!strings.Contains(req.body, cfg.Instruction) || strings.Contains(req.body, "<cwd>")) {
				t.Fatal("main chat prompt policy or cwd projection changed")
			}
			for _, marker := range markers {
				if !strings.Contains(req.body, marker) {
					t.Errorf("provider request lost %q", marker)
				}
			}
		case <-ctx.Done():
			t.Fatal("provider request timed out")
		}
	}
	run := func(c *Client, body string) {
		t.Helper()
		setTurn(strings.SplitN(body, strings.Repeat("z", 10), 2)[0])
		turnCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		if _, err := c.Prompt(turnCtx, body, nil, func(Update) {}); err != nil {
			t.Fatal(err)
		}
	}
	c := start("")
	pid := c.cmd.Process.Pid
	commands, err := c.call(ctx, "get_commands", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(commands), "async-compact-now") {
		t.Fatal("upstream manual compaction command exposed to platform chat")
	}
	id := c.SessionID()
	record, err := loadSession(cfg.Directory, id)
	if err != nil {
		t.Fatal(err)
	}
	closeClient := func() {
		t.Helper()
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 4; i++ {
		if i == 4 {
			tokens.Store(165000)
		} // Above 80% of the 200K window, below the native threshold.
		marker := fmt.Sprintf("raw-prefix-%d", i)
		run(c, marker+strings.Repeat("z", 72000))
		expectRequest(false, marker)
	}
	expectRequest(true, "raw-prefix-1")
	switch mode {
	case "next_tool_turn":
		run(c, "/async-compact-now")
		expectRequest(false, "/async-compact-now")
		run(c, "fixture-tool-trigger")
		expectRequest(false, "fixture-tool-trigger")
		expectRequest(false, "fixture-tool-receipt")
		if got := toolCalls.Load(); got != 1 || pid != c.cmd.Process.Pid {
			t.Fatalf("fixture calls=%d or process changed when rotating the MCP", got)
		}
	case "idle_release":
		// Mirror Worker cleanup: close the process and remove its temporary
		// config, then reconstruct it against the same persistent JSONL.
		closeClient()
		if err := os.RemoveAll(cfg.RuntimeDirectory); err != nil {
			t.Fatal(err)
		}
		unblock.Do(func() { close(hold) })
		c = start(id)
		run(c, "after-idle-release")
		expectRequest(false, "raw-prefix-1", "raw-prefix-4", "after-idle-release")
		expectRequest(true, "raw-prefix-1")
	case "native_threshold":
		tokens.Store(190000)
		run(c, "native-threshold-crossed")
		expectRequest(false, "native-threshold-crossed")
		expectRequest(true, "raw-prefix-1")
	}
	unblock.Do(func() { close(hold) })
	history := waitChatCompaction(t, ctx, record.File)
	if got := strings.Contains(history, `"asyncPrefixCompaction"`); got != (mode != "native_threshold") {
		t.Fatalf("recorded wrong compaction kind, has async marker = %v", got)
	}
	if !strings.Contains(history, "raw-prefix-1") {
		t.Fatal("original prefix no longer on disk")
	}
	if mode == "next_tool_turn" {
		closeClient()
		c = start(id)
		if pid == c.cmd.Process.Pid {
			t.Fatal("real process replacement must have a different PID")
		}
		tokens.Store(400)
		run(c, "after-restart")
		expectRequest(false, "fixture-compacted-prefix", "fixture-tool-trigger", "fixture-tool-receipt", "after-restart")
		if got := toolCalls.Load(); got != 1 {
			t.Fatalf("nearby MCP call replayed after restart: calls=%d", got)
		}
	}
	closeClient()
}

func waitChatCompaction(t *testing.T, ctx context.Context, historyPath string) string {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		raw, err := os.ReadFile(historyPath)
		if err != nil {
			t.Fatal(err)
		}
		history := string(raw)
		if strings.Contains(history, `"type":"compaction"`) && strings.Contains(history, "fixture-compacted-prefix") {
			return history
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("Pi did not commit its compaction")
		}
	}
}

func writeCompactionSSE(t *testing.T, w http.ResponseWriter, r *http.Request, delta map[string]any, reason string, tokens int32) {
	t.Helper()
	w.Header().Set("Content-Type", "text/event-stream")
	for _, chunk := range []struct {
		delta  map[string]any
		finish any
	}{{delta, nil}, {map[string]any{}, reason}} {
		value := fixtureJSON(t, map[string]any{"id": "fixture", "object": "chat.completion.chunk",
			"choices": []any{map[string]any{"index": 0, "delta": chunk.delta, "finish_reason": chunk.finish}},
			"usage":   map[string]int32{"prompt_tokens": tokens, "completion_tokens": 10, "total_tokens": tokens + 10}})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", value); err != nil {
			if r.Context().Err() == nil {
				t.Error(err)
			}
			return
		}
	}
	if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil && r.Context().Err() == nil {
		t.Error(err)
	}
}

func compactionMCP(t *testing.T, w http.ResponseWriter, r *http.Request, toolCalls *atomic.Int32) {
	t.Helper()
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
		result = map[string]any{"tools": []any{map[string]any{"name": "task_delegation_create_session", "description": "Create fixture task", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
	case "tools/call":
		if input := r.Header.Get("X-Fixture-Input"); input != "fixture-tool-trigger" {
			t.Errorf("tool call used wrong Turn config: %q", input)
		}
		toolCalls.Add(1)
		result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "fixture-tool-receipt"}}}
	default:
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
		t.Error(err)
	}
}

func TestChatCompactionRequiresPackagedExtension(t *testing.T) {
	cfg := upstreamConfig(t, "http://127.0.0.1:1")
	cfg.Launcher = filepath.Join(t.TempDir(), "scripts", "pi.sh")
	if _, err := cfg.prepare(); err == nil || !strings.Contains(err.Error(), "compaction extension missing") {
		t.Fatalf("chat scope unexpectedly started without plugin: %v", err)
	}
	for _, mode := range []string{"task", "plan_only"} {
		cfg.Chat = mode != "task"
		cfg.PlanOnly = mode == "plan_only"
		env, err := cfg.prepare()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(env, "\n"), "KIKO_CHAT_COMPACTION_EXTENSION=") {
			t.Fatalf("plugin exposed in %s", mode)
		}
	}
}
