package repository

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPiHarnessUpgradeRetainsMainConversation(t *testing.T) {
	mainBinary := os.Getenv("KIKO_PI_UPGRADE_MAIN_ENGINE")
	if mainBinary == "" {
		t.Skip("build the main Engine and set KIKO_PI_UPGRADE_MAIN_ENGINE")
	}
	for _, key := range []string{"KIKO_LOCAL_CODEX_WS_URL", "KIKO_LOCAL_CODEX_WS_TOKEN",
		"KIKO_RESPONSES_CODEX_WS_URL", "KIKO_RESPONSES_CODEX_WS_TOKEN", "KIKO_CODEX_MCP_BRIDGE_LISTEN"} {
		t.Setenv(key, "")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	f := modelProxyFixture(t)
	const prior = "PI_BEFORE_ENGINE_UPGRADE_87490"
	const followup = "PI_AFTER_ENGINE_UPGRADE_11320"
	const proof = "ORIGINAL_PI_HISTORY_VISIBLE"
	f.fixtureModel = func(w http.ResponseWriter, body map[string]any) bool {
		messages := fmt.Sprint(body["messages"])
		if !strings.Contains(messages, followup) {
			return false // Use the existing Pi synthetic provider unchanged.
		}
		answer := "HISTORY_MISSING"
		if strings.Contains(messages, prior) {
			answer = proof
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeFixture(t, w, fmt.Sprintf("data: {\"id\":\"upgrade\",\"object\":\"chat.completion.chunk\",\"model\":\"actual\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":null}]}\n\n", answer))
		writeFixture(t, w, "data: {\"id\":\"upgrade\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		writeFixture(t, w, "data: {\"id\":\"upgrade\",\"object\":\"chat.completion.chunk\",\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":3}}\n\n")
		writeFixture(t, w, "data: [DONE]\n\n")
		return true
	}
	c := proxyBrowserClient(t)
	_, w := f.register(t, c, "pi-upgrade@example.test")
	base := "/workspaces/" + w
	modelID := f.createModel(t, c, "chat_completions", true)
	employee := f.api(t, c, "POST", base+"/agents", map[string]any{"name": "Pi employee before upgrade", "platform_model_id": modelID}, "", 201)
	conversation := f.api(t, c, "POST", base+"/conversations/web-direct", map[string]any{"agent_id": employee["id"]}, "", 200)
	session := f.api(t, c, "POST", base+"/sessions", map[string]any{"conversation_id": conversation["id"], "mode": "chat"}, "", 201)
	sid := session["id"].(string)
	// main's durable Session snapshots had no harness field. Leave it absent
	// across the binary replacement; this test does not rewrite native history.
	reviewExec(t, f.db, "UPDATE manager_sessions SET configuration=configuration-'harness' WHERE id=$1", sid)
	modelIDBefore := employee["platform_model_id"]
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	temp, storage := t.TempDir(), t.TempDir()
	branchBinary := filepath.Join(temp, "cx-branch")
	build := exec.CommandContext(ctx, "go", "build", "-o", branchBinary, "./cmd/agent-engine")
	build.Dir = filepath.Join(root, "agent-engine")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build branch Engine: %v\n%s", err, out)
	}
	sessionPath := base + "/sessions/" + sid
	submit := func(text, want string) {
		t.Helper()
		f.api(t, c, "POST", sessionPath+"/inputs", map[string]string{"text": text}, text, 201)
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			evt := f.api(t, c, "GET", sessionPath+"/events?type=agent.message", nil, "", 200)
			if strings.Contains(fmt.Sprint(evt["items"]), want) {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("missing %q: %v", want, f.api(t, c, "GET", sessionPath+"/turns", nil, "", 200))
	}
	native := func() string {
		t.Helper()
		var value string
		if err := f.db.QueryRowContext(ctx, "SELECT native_session_id FROM manager_sessions WHERE id=$1", sid).Scan(&value); err != nil || value == "" {
			t.Fatalf("missing native Pi history identity: %v", err)
		}
		return value
	}
	stop := f.startEngineBinary(t, ctx, root, mainBinary, storage)
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	submit(prior, "Model proxy fixture reply")
	before := native()
	stop()
	stop = nil
	// A configured but unreachable App Server is irrelevant to an employee
	// already bound to Pi. The branch must not probe it or fall back to it.
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://127.0.0.1:1/")
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "synthetic-unreachable-local-codex")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "ws://127.0.0.1:1/")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "synthetic-unreachable-responses-codex")
	stop = f.startEngineBinary(t, ctx, root, branchBinary, storage)
	submit(followup, proof)
	if after := native(); after != before {
		t.Fatalf("Pi history was replaced: native identity before=%q after=%q", before, after)
	}
	afterEmployee := f.api(t, c, "GET", base+"/agents/"+employee["id"].(string), nil, "", 200)
	if afterEmployee["harness"] != "pi" || afterEmployee["platform_model_id"] != modelIDBefore {
		t.Fatal("existing Pi employee binding changed on upgrade")
	}
	t.Log("main Pi turn → CX-branch Pi turn on the same native Session; original model and history unchanged")
}
