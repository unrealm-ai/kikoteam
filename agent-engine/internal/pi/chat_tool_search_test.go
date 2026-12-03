package pi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNativeChatSearchLoadsAndCallsDeferredTools(t *testing.T) {
	const direct = "task_delegation_create_session"
	const hidden = "task_delegation_list_delegatable_capabilities"
	const prefix = "mcp__task_delegation__"
	var requests []struct {
		name, input string
	}
	var mu sync.Mutex
	schemaBytes, err := os.ReadFile("../../../backend/contracts/taskdelegation/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var specs []struct {
		Name, Description string
	}
	if err = json.Unmarshal(schemaBytes, &specs); err != nil {
		t.Fatal(err)
	}
	searches := map[string]string{
		"有哪些没开始的待办": "task_delegation_list_todos",
		"创建待办":      "task_delegation_create_todo", "启动已有待办": "task_delegation_start_todo",
		"取消尚未启动的待办": "task_delegation_cancel_todo", "修改待办要求": "task_delegation_supplement_todo",
		"创建定时任务": "task_delegation_create_scheduled_task", "查询已有定时任务": "task_delegation_list_scheduled_tasks",
		"修改定时任务": "task_delegation_update_scheduled_task", "查询已交接事项": "work_item_get_current",
		"修改已交接事项需求": "work_item_amend_requirements", "查询群里通知过的执行结果": "get_trigger_run_result",
		"发送任务详情链接": "send_task_detail_link",
	}
	exposure := map[string]string{hidden: "hidden"}
	for _, name := range searches {
		exposure[name] = "deferred"
	}
	var offered []map[string]any
	for _, spec := range specs {
		if spec.Name == direct || exposure[spec.Name] != "" {
			offered = append(offered, map[string]any{"name": spec.Name, "description": spec.Description,
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}})
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tools" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var req struct {
				ID     json.RawMessage
				Method string
				Params struct{ ProtocolVersion, Name string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil {
				t.Error("bad MCP message")
				w.WriteHeader(400)
				return
			}
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{"protocolVersion": req.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
			case "tools/list":
				result = map[string]any{"tools": offered}
			case "tools/call":
				mu.Lock()
				requests = append(requests, struct{ name, input string }{req.Params.Name, r.Header.Get("X-Fixture-Input")})
				mu.Unlock()
				result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "deferred MCP call accepted"}}}
			default:
				w.WriteHeader(http.StatusAccepted)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
				t.Error(err)
			}
			return
		}
		var req struct {
			Messages []struct {
				Role    string
				Content any
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 {
			t.Error("bad provider request")
			w.WriteHeader(400)
			return
		}
		var query string
		for _, m := range req.Messages {
			if m.Role == "user" {
				query = strings.TrimPrefix(assistantFixtureInputText(m.Content), "搜索：")
			}
		}
		active := map[string]bool{}
		for _, tool := range req.Tools {
			active[tool.Function.Name] = true
		}
		last := req.Messages[len(req.Messages)-1]
		reply := func() {
			writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "content": "done"}, "stop")
		}
		call := func(name, args string) {
			writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "tool_calls": []any{
				map[string]any{"index": 0, "id": "fixture-" + name, "type": "function", "function": map[string]any{"name": name, "arguments": args}},
			}}, "tool_calls")
		}
		if query == "report fixture" {
			if len(active) != 0 {
				t.Errorf("report inherited visible tools: %v", active)
			}
			reply()
			return
		}
		if query == prefix+hidden {
			if active[prefix+hidden] || active[hidden] {
				t.Errorf("hidden directory reached the model: %v", active)
			}
			if last.Role == "user" {
				call("tool_search", string(fixtureJSON(t, map[string]any{"query": query, "limit": 3})))
				return
			}
			if last.Role != "tool" || strings.Contains(assistantFixtureInputText(last.Content), hidden) {
				t.Errorf("exact search reached hidden directory or returned no tool receipt: %+v", last)
			}
			reply()
			return
		}
		name := searches[query]
		if name == "" {
			t.Errorf("unmatched user query %q", query)
			reply()
			return
		}
		if last.Role == "user" {
			if len(active) != 2 || !active[prefix+direct] || !active["tool_search"] {
				t.Errorf("%q initial provider tools: %v", query, active)
			}
			call("tool_search", string(fixtureJSON(t, map[string]any{"query": query, "limit": 3})))
		} else if strings.Contains(assistantFixtureInputText(last.Content), "deferred MCP call accepted") {
			reply()
		} else {
			if !active[prefix+name] {
				t.Errorf("%q did not load %s; active: %v", query, name, active)
				reply()
				return
			}
			call(prefix+name, "{}")
		}
	}))
	defer server.Close()

	cfg := upstreamConfig(t, server.URL+"/v1")
	cfg.HumanToolsExtension = filepath.Join(filepath.Dir(filepath.Dir(cfg.Launcher)), "extensions", "human-tools.mjs")
	setTurn := func(input string, report bool) {
		t.Helper()
		cfg.HumanTools = HumanToolsConfig{Mode: "chat", Input: input}
		cfg.ChatMCP = nil
		if !report {
			cfg.ChatMCP = map[string]ChatMCPServer{"task_delegation": {
				URL: server.URL + "/tools", Headers: map[string]string{"X-Fixture-Input": input},
				RequiredTools: []string{direct}, ToolExposure: exposure,
			}}
		}
		if err := cfg.PrepareHumanTools(); err != nil {
			t.Fatal(err)
		}
	}
	setTurn("first", false)
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	c, err := Start(ctx, cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := c.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	for query, name := range searches {
		setTurn(name, false)
		if _, err := c.Prompt(ctx, "搜索："+query, nil, func(Update) {}); err != nil {
			t.Fatal(err)
		}
	}
	setTurn("hidden-directory-search", false)
	if _, err := c.Prompt(ctx, "搜索："+prefix+hidden, nil, func(Update) {}); err != nil {
		t.Fatal(err)
	}
	setTurn("report", true)
	if _, err := c.Prompt(ctx, "report fixture", nil, func(Update) {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != len(searches) {
		t.Errorf("got %d actual calls, want %d", len(requests), len(searches))
	}
	for _, got := range requests {
		if got.name != got.input || exposure[got.name] != "deferred" {
			t.Errorf("MCP call used the wrong Turn or tool: %+v", got)
		}
	}
}
