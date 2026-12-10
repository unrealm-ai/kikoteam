package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Start an isolated Mac App Server with no Codex login and point this test at
// it. The actual Engine, Pi, App Server and Postgres use a synthetic provider.
func TestCodexResponsesWorkspaceAndPlatformEndToEnd(t *testing.T) {
	if os.Getenv("KIKO_RESPONSES_CODEX_WS_URL") == "" {
		t.Skip("isolated Responses App Server is not configured")
	}
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "")
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "")
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_LISTEN", addr)
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN", "http://"+addr)
	f := modelProxyFixture(t)
	f.fixtureModel = func(w http.ResponseWriter, body map[string]any) bool {
		if body["input"] == nil {
			return false
		}
		id := "resp_caps"
		text := "OK"
		input := fmt.Sprint(body["input"])
		for _, marker := range []string{"MATRIX_WORKSPACE", "MATRIX_PLATFORM", "MATRIX_SWITCHED", "MATRIX_SHARED_PI"} {
			if strings.Contains(input, marker) {
				text = marker + "_REPLY"
			}
		}
		item := map[string]any{"id": "msg_caps", "type": "message", "role": "assistant", "status": "completed",
			"content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}}}
		resp := func(status string, output []any) map[string]any {
			return map[string]any{"id": id, "object": "response", "model": "actual", "status": status, "output": output,
				"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15,
					"input_tokens_details": map[string]int{"cached_tokens": 0}, "output_tokens_details": map[string]int{"reasoning_tokens": 0}}}
		}
		if body["stream"] != true {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(resp("completed", []any{item})); err != nil {
				t.Error(err)
			}
			return true
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(kind string, fields map[string]any) {
			fields["type"] = kind
			data, err := json.Marshal(fields)
			if err != nil {
				t.Error(err)
				return
			}
			writeFixture(t, w, "event: "+kind+"\ndata: "+string(data)+"\n\n")
		}
		send("response.created", map[string]any{"response": resp("in_progress", []any{})})
		send("response.output_item.added", map[string]any{"output_index": 0, "item": map[string]any{
			"id": "msg_caps", "type": "message", "role": "assistant", "status": "in_progress", "content": []any{}}})
		send("response.output_text.delta", map[string]any{"item_id": "msg_caps", "output_index": 0, "delta": text})
		send("response.output_item.done", map[string]any{"output_index": 0, "item": item})
		send("response.completed", map[string]any{"response": resp("completed", []any{item})})
		return true
	}

	c := proxyBrowserClient(t)
	owner, w := f.register(t, c, "codex-matrix@example.test")
	base := "/workspaces/" + w
	piModel := f.createModel(t, c, "chat_completions", true)
	platformModel := map[string]any{"name": "CX official", "protocol": "openai_responses",
		"base_url": f.provider.URL + "/v1", "upstream_model_id": "actual", "api_key": "supplier-only", "enabled": true,
		"prices": map[string]string{"input": "1000000", "output": "1000000", "cache_read": "0", "cache_write": "0"}}
	platformProof := f.api(t, c, "POST", "/platform-models/test", platformModel, "", 200)
	if platformProof["receipt"] == nil {
		t.Fatalf("platform CX probe did not return a receipt: %v", platformProof)
	}
	platformModel["test_receipt"] = platformProof["receipt"]
	platformID := f.api(t, c, "POST", "/platform-models", platformModel, "", 201)["id"]
	workspaceModel := map[string]any{"name": "CX workspace API", "protocol": "openai_responses",
		"base_url": f.provider.URL + "/v1", "model_id": "actual", "api_key": "supplier-only"}
	proof := f.api(t, c, "POST", base+"/model-profiles/test", workspaceModel, "", 200)
	if proof["receipt"] == nil {
		t.Fatalf("workspace CX probe did not return a receipt: %v", proof)
	}
	workspaceModel["test_receipt"] = proof["receipt"]
	workspaceID := f.api(t, c, "POST", base+"/model-profiles", workspaceModel, "", 201)["id"]
	legacy := f.api(t, c, "POST", base+"/agents", map[string]any{"name": "Pi stays Pi", "platform_model_id": piModel}, "", 201)
	sharedPi := f.api(t, c, "POST", base+"/agents", map[string]any{"name": "Workspace API on Pi", "model_profile_id": workspaceID}, "", 201)
	workspace := f.api(t, c, "POST", base+"/agents", map[string]any{"name": "Workspace API on CX", "model_profile_id": workspaceID, "harness": "codex"}, "", 201)
	official := f.api(t, c, "POST", base+"/agents", map[string]any{"name": "Official API on CX", "platform_model_id": platformID, "harness": "codex"}, "", 201)
	if legacy["harness"] != "pi" || sharedPi["harness"] != "pi" || workspace["harness"] != "codex" || official["harness"] != "codex" {
		t.Fatalf("employees did not retain their selected or default harnesses")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	stop := f.startEngine(t, ctx, root)
	defer stop()
	run := func(agent map[string]any, prompt, want, mode string) {
		t.Helper()
		conv := f.api(t, c, "POST", base+"/conversations", map[string]any{"agent_id": agent["id"]}, "", 201)["id"]
		session := f.api(t, c, "POST", base+"/sessions", map[string]any{"conversation_id": conv, "mode": mode, "input": map[string]string{"text": prompt}}, prompt, 201)["id"]
		timer := time.NewTimer(24 * time.Second)
		defer timer.Stop()
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-timer.C:
				t.Fatalf("no answer %q via %s in %s: %v", want, agent["harness"], mode,
					f.api(t, c, "GET", base+"/sessions/"+session.(string)+"/turns", nil, "", 200))
			case <-tick.C:
				result := f.api(t, c, "GET", base+"/sessions/"+session.(string)+"/events?type=agent.message", nil, "", 200)
				if strings.Contains(fmt.Sprint(result["items"]), want) {
					return
				}
			}
		}
	}
	run(legacy, "MATRIX_PI", "Model proxy fixture reply", "chat")
	run(sharedPi, "MATRIX_SHARED_PI", "MATRIX_SHARED_PI_REPLY", "chat")
	run(workspace, "MATRIX_WORKSPACE", "MATRIX_WORKSPACE_REPLY", "chat")
	run(official, "MATRIX_PLATFORM", "MATRIX_PLATFORM_REPLY", "task")
	assertUsage := func(agent map[string]any, want int, checkPayer bool) {
		t.Helper()
		var count int
		if err := f.db.QueryRowContext(ctx, "SELECT count(*) FROM platform_model_usage WHERE agent_id=$1", agent["id"]).Scan(&count); err != nil || count != want {
			t.Fatalf("usage for %s: count=%d err=%v", agent["name"], count, err)
		}
		if checkPayer {
			var payer, status string
			if err := f.db.QueryRowContext(ctx, "SELECT payer_account_id,status FROM platform_model_usage WHERE agent_id=$1", agent["id"]).Scan(&payer, &status); err != nil ||
				payer != owner || (status != "settled" && status != "usage_recorded") {
				t.Fatalf("platform billing result: payer=%s state=%s err=%v", payer, status, err)
			}
		}
	}
	assertUsage(workspace, 0, false)
	assertUsage(official, 1, true)
	wsPath := base + "/agents/" + workspace["id"].(string)
	f.api(t, c, "PATCH", wsPath, map[string]any{"platform_model_id": piModel, "version": workspace["version"]}, "", 409)
	switched := f.api(t, c, "PATCH", wsPath, map[string]any{"platform_model_id": platformID, "version": workspace["version"]}, "", 200)
	if switched["harness"] != "codex" || switched["platform_model_id"] != platformID {
		t.Fatalf("switching within CX did not preserve the engine: %v", switched)
	}
	run(switched, "MATRIX_SWITCHED", "MATRIX_SWITCHED_REPLY", "chat")
	assertUsage(workspace, 1, true)
	t.Log("Pi without a local login, workspace CX API, platform CX API with owner billing, and same-engine model switch passed")
}
