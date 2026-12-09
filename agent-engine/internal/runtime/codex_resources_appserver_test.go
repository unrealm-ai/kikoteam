package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

type wireCodexFunction struct{ name, namespace string }

func wireCodexTool(list any, name, namespace string) wireCodexFunction {
	items, _ := list.([]any)
	for _, raw := range items {
		tool, _ := raw.(map[string]any)
		n, _ := tool["name"].(string)
		if tool["type"] == "namespace" {
			if next := wireCodexTool(tool["tools"], name, n); next.name != "" {
				return next
			}
		} else if n == name || strings.HasSuffix(n, "__"+name) {
			return wireCodexFunction{n, namespace}
		}
	}
	return wireCodexFunction{}
}

// Use the real, isolated App Server over WebSocket, but a deterministic local
// model provider, fake Manager authority and fake approved remote MCP relay.
func callCodexResourcesWithRealAppServer(t *testing.T, prompt string, servers map[string]codexlab.MCPServer, skillFile string) {
	t.Helper()
	if os.Getenv("KIKO_RESPONSES_CODEX_WS_URL") == "" {
		t.Skip("isolated Responses App Server not configured")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer synthetic-cx-resource-fixture" {
			http.Error(w, "unexpected synthetic upstream request", http.StatusUnauthorized)
			return
		}
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid fixture request", 400)
			return
		}
		input := fmt.Sprint(req["input"])
		skillArgs, _ := json.Marshal(map[string]string{"path": skillFile})
		step, tool, args := "skill", codexSkillTool, string(skillArgs)
		if strings.Contains(input, "Pinned private fixture body") {
			step, tool, args = "relay", "example", "{}"
		}
		if strings.Contains(input, "REMOTE_TOOL_RESULT") {
			step, tool = "final", ""
		}
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(event string, rest map[string]any) {
			rest["type"] = event
			raw, err := json.Marshal(rest)
			if err != nil {
				t.Error("cannot encode synthetic model output")
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		}
		id, itemID := "resp_"+step, "item_"+step
		var start, finish map[string]any
		argumentEvent := "response.function_call_arguments.delta"
		if tool == "" {
			start = map[string]any{"type": "message", "id": itemID, "role": "assistant", "content": []any{}, "status": "in_progress"}
			finish = map[string]any{"type": "message", "id": itemID, "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "CX_SKILL_AND_PLUGIN_OK", "annotations": []any{}}}, "status": "completed"}
		} else {
			n := wireCodexTool(req["tools"], tool, "")
			if n.name == "" {
				// Current Codex wire can host MCP in deferred Code Mode.
				// Use the advertised runtime tool, never invent a namespace.
				var exec wireCodexFunction
				for _, raw := range req["input"].([]any) {
					item, _ := raw.(map[string]any)
					if item["type"] == "additional_tools" {
						exec = wireCodexTool(item["tools"], "exec", "")
					}
				}
				if exec.name != "exec" || exec.namespace != "functions" || !strings.Contains(input, "Deferred tool namespaces:") {
					t.Errorf("%s was not visible via direct or deferred tools", tool)
					http.Error(w, "granted fixture tool not available", 400)
					return
				}
				script := fmt.Sprintf("let t = ALL_TOOLS.find(x => x.name.endsWith(%q)); if (!t) throw Error('missing granted MCP tool'); text(JSON.stringify(await tools[t.name](%s)));", "__"+tool, args)
				start = map[string]any{"type": "custom_tool_call", "id": itemID, "call_id": "call_" + step, "name": exec.name, "namespace": exec.namespace, "input": "", "status": "in_progress"}
				finish = map[string]any{"type": "custom_tool_call", "id": itemID, "call_id": "call_" + step, "name": exec.name, "namespace": exec.namespace, "input": script, "status": "completed"}
				argumentEvent, args = "response.custom_tool_call_input.delta", script
			} else {
				start = map[string]any{"type": "function_call", "id": itemID, "call_id": "call_" + step, "name": n.name, "arguments": "", "status": "in_progress"}
				finish = map[string]any{"type": "function_call", "id": itemID, "call_id": "call_" + step, "name": n.name, "arguments": args, "status": "completed"}
				if n.namespace != "" {
					start["namespace"], finish["namespace"] = n.namespace, n.namespace
				}
			}
		}
		emit("response.created", map[string]any{"response": map[string]any{"id": id, "object": "response", "model": "gpt-6.2-sol", "status": "in_progress", "output": []any{}}})
		emit("response.output_item.added", map[string]any{"output_index": 0, "item": start})
		if tool == "" {
			emit("response.output_text.delta", map[string]any{"item_id": itemID, "output_index": 0, "delta": "CX_SKILL_AND_PLUGIN_OK"})
		} else {
			emit(argumentEvent, map[string]any{"item_id": itemID, "output_index": 0, "delta": args})
		}
		emit("response.output_item.done", map[string]any{"output_index": 0, "item": finish})
		emit("response.completed", map[string]any{"response": map[string]any{"id": id, "object": "response", "model": "gpt-6.2-sol", "status": "completed", "output": []any{finish}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15, "input_tokens_details": map[string]int{"cached_tokens": 0}, "output_tokens_details": map[string]int{"reasoning_tokens": 0}}}})
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	c, err := codexlab.Start(ctx, "gpt-6.2-sol", t.TempDir(), prompt, "", servers, codexlab.Provider{
		Protocol: "openai_responses", BaseURL: upstream.URL + "/v1", APIKey: "synthetic-cx-resource-fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var final string
	_, err = c.Prompt(ctx, "Exercise two explicitly granted fixture tools.", nil, func(event pi.Update) {
		if event["type"] == "message_end" && event["intermediate"] != true {
			final = fmt.Sprint(event["message"])
		}
	})
	if err != nil || !strings.Contains(final, "CX_SKILL_AND_PLUGIN_OK") {
		t.Fatalf("actual CX tool discovery/call sequence failed: %v", err)
	}
}

// Opt-in only. The recorded model transport is a real local Codex login,
// while both resources and their Manager/third-party data remain synthetic.
func callCodexResourcesWithMacLogin(t *testing.T, prompt string, servers map[string]codexlab.MCPServer, skillFile string) {
	t.Helper()
	model := os.Getenv("KIKO_CODEX_RESOURCE_LIVE_MODEL")
	if model == "" {
		t.Skip("set KIKO_CODEX_RESOURCE_LIVE_MODEL for Mac login smoke")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	c, err := codexlab.Start(ctx, model, t.TempDir(), prompt, "", servers, codexlab.Provider{Protocol: "codex_local"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var final string
	_, err = c.Prompt(ctx, "This is a fixture integration check. First actually call the KIKO Runner read tool to read `"+skillFile+"`. Then actually call the available third-party tool named example. Do not substitute filesystem or network calls for these tools. If both calls succeed, output only CX_SKILL_AND_PLUGIN_OK.", nil, func(event pi.Update) {
		if event["type"] == "message_end" && event["intermediate"] != true {
			final = fmt.Sprint(event["message"])
		}
	})
	if err != nil || !strings.Contains(final, "CX_SKILL_AND_PLUGIN_OK") {
		t.Fatalf("native CX tool discovery/call sequence failed: %v", err)
	}
}
