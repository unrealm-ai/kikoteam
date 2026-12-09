package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestCodexProjectsOnlyManagerSignedPluginRelays(t *testing.T) {
	plugin := NewID()
	a, b, c, d, e := NewID(), NewID(), NewID(), NewID(), NewID()
	connection := func(id, target, token string) integration.Plugin {
		return integration.Plugin{PluginID: plugin, AccountID: id, Endpoint: target, Headers: map[string]string{
			"Authorization": token, "X-Api-Key": "synthetic-upstream-credential-must-not-pass",
		}, Tools: []integration.PluginTool{{Name: "zeta"}, {Name: "alpha"}, {Name: "zeta"}}}
	}
	for _, backend := range []string{"http://backend:8080", "http://127.0.0.1:39872"} {
		routes := codexPluginRoutes(backend, []integration.Plugin{
			connection(a, "/mcp/plugin-connections/"+a, "Bearer signed"),
			connection(b, "/mcp/plugin-connections/"+b, "Bearer other"),
			connection(c, "http://127.0.0.1:9981/mcp", "Bearer upstream"),
			connection(d, "/mcp/plugin-connections/"+a, "Bearer wrong-account"),
			connection(e, "/mcp/plugin-connections/"+e, ""),
		})
		if len(routes) != 2 || routes["plugin_"+a].URL != backend+"/mcp/plugin-connections/"+a || routes["plugin_"+b].URL != backend+"/mcp/plugin-connections/"+b {
			t.Fatalf("unexpected relay route selection: %#v", routes)
		}
		aRoute := routes["plugin_"+a]
		if !reflect.DeepEqual(aRoute.Headers, map[string]string{"Authorization": "Bearer signed"}) || !reflect.DeepEqual(aRoute.Tools, []string{"alpha", "zeta"}) {
			t.Fatalf("unexpected relay header or tool narrowing: %#v", aRoute)
		}
	}
}

func TestCodexResourcesThroughPerTurnBridge(t *testing.T) {
	t.Setenv("KIKO_CONTEXT_ROOT", t.TempDir())
	root := t.TempDir()
	active := atomic.Bool{}
	active.Store(true)
	var capabilityChecks, pluginCalls atomic.Int64
	work := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: NewID(),
		AgentID: NewID(), ConversationID: NewID(), Mode: "chat"}
	public := integration.Skill{SkillID: NewID(), VersionID: NewID(), Name: "pinned-skill", Scope: "workspace"}
	explicit := integration.Skill{SkillID: NewID(), VersionID: NewID(), Name: "only-when-asked", Scope: "official"}
	plugin := integration.Plugin{PluginID: NewID(), AccountID: NewID(),
		Headers: map[string]string{"Authorization": "Bearer deployment-relay-token"},
		Tools:   []integration.PluginTool{{Name: "example"}}}
	plugin.Endpoint = "/mcp/plugin-connections/" + plugin.AccountID
	publish := func(skill integration.Skill, extra string) string {
		t.Helper()
		scope := "official"
		if skill.Scope == "workspace" {
			scope = filepath.Join("workspaces", work.WorkspaceID)
		}
		target := filepath.Join(root, scope, "skills", skill.SkillID, "versions", skill.VersionID, "files")
		if err := os.MkdirAll(filepath.Join(target, "references"), 0700); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{
			"SKILL.md":            []byte("---\nname: " + skill.Name + "\ndescription: Pinned capability description\n" + extra + "---\nPinned private fixture body"),
			"references/guide.md": []byte("Pinned reference"),
			"archive.zip":         {0x00, 0xFF},
		} {
			if err := os.WriteFile(filepath.Join(target, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		return target
	}
	target := publish(public, "")
	publish(explicit, "disable-model-invocation: true\n")
	if err := os.Symlink(filepath.Join(root, "other-workspace-file"), filepath.Join(target, "escape")); err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/internal/v1/sessions/" + work.SessionID + "/capability-calls":
			capabilityChecks.Add(1)
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer scoped-capability" {
				t.Error("Skill authorization did not bind the current phase")
				http.Error(w, "wrong authorization", 401)
				return
			}
			var data map[string]string
			if json.NewDecoder(r.Body).Decode(&data) != nil || data["phase"] != "skill_check" ||
				data["skill_id"] != public.SkillID && data["skill_id"] != explicit.SkillID ||
				data["version_id"] != public.VersionID && data["version_id"] != explicit.VersionID {
				t.Error("Skill authorization did not bind selected release")
				http.Error(w, "wrong scope", 403)
				return
			}
			if !active.Load() {
				http.Error(w, "grant revoked", 403)
				return
			}
			_, _ = io.WriteString(w, `{"allowed":true}`)
		case plugin.Endpoint:
			if r.Header.Get("Authorization") != "Bearer deployment-relay-token" || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Cookie") != "" {
				t.Error("Unsigned caller credentials escaped the bridge")
				http.Error(w, "wrong relay", 401)
				return
			}
			var rpc struct {
				ID     json.RawMessage
				Method string
				Params struct{ Name string }
			}
			if json.NewDecoder(r.Body).Decode(&rpc) != nil {
				http.Error(w, "invalid MCP request", 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			var result any
			switch rpc.Method {
			case "initialize":
				result = map[string]any{"protocolVersion": "2025-03-26", "serverInfo": map[string]string{"name": "fixture-plugin", "version": "1"}, "capabilities": map[string]any{"tools": map[string]any{}}}
			case "notifications/initialized", "notifications/cancelled":
				w.WriteHeader(http.StatusAccepted)
				return
			case "ping":
				result = map[string]any{}
			case "tools/list":
				result = map[string]any{"tools": []map[string]any{{"name": "example", "description": "Fixture plugin tool", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
			case "tools/call":
				if rpc.Params.Name != "example" {
					t.Error("wrong plugin tool in fixture")
				}
				pluginCalls.Add(1)
				result = map[string]any{"content": []map[string]string{{"type": "text", "text": "REMOTE_TOOL_RESULT"}}}
			default:
				http.Error(w, "unknown MCP method", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result})
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	cfg := integration.HarnessConfig{Mode: "chat", ChatExecution: true, WorkspaceID: work.WorkspaceID,
		AgentID: work.AgentID, SessionID: work.SessionID, ConversationID: work.ConversationID, CapabilityToken: "scoped-capability",
		Resources: integration.Resources{Skills: []integration.Skill{public, explicit}, Plugins: []integration.Plugin{plugin}}}
	if _, problems, err := (&Worker{Root: root}).linkSkills(t.Context(), work, cfg.Resources.Skills); err != nil || len(problems) != 0 {
		t.Fatalf("failed to link pinned versions: %v %v", problems, err)
	}
	servers := map[string]codexlab.MCPServer{}
	turn := repository.Turn{Input: repository.Input{ID: NewID()}}
	prompt, err := projectCodexResources(root, backend.URL, work, turn, cfg, servers)
	if err != nil || !strings.Contains(prompt, public.Name) || strings.Contains(prompt, explicit.Name) ||
		strings.Contains(prompt, target) || strings.Contains(prompt, "fixture body") {
		t.Fatalf("unexpected Skill catalogue: %v %q", err, prompt)
	}
	wire := httptest.NewUnstartedServer(nil)
	defer wire.Close()
	origin := "http://" + wire.Listener.Addr().String()
	bridge, err := codexlab.NewMCPBridge(origin, origin, backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	wire.Config.Handler = bridge
	wire.Start()
	applied, _, closeRoutes, err := bridge.RegisterTurn(servers, true)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRoutes()
	for key, server := range applied {
		if !strings.HasPrefix(server.URL, wire.URL+"/kiko-codex-mcp/") || server.LocalHandler != nil || len(server.Headers) != 0 {
			t.Fatalf("%s leaked connection implementation", key)
		}
	}
	call := func(server, name, args string) (int, string) {
		t.Helper()
		data := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, applied[server].URL, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer synthetic-caller")
		req.Header.Set("X-Api-Key", "synthetic-caller")
		req.Header.Set("Cookie", "synthetic-caller=test")
		res, err := wire.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	skill := func(args string, want string) {
		t.Helper()
		status, body := call(codexSkillServer, codexSkillTool, args)
		if status != 200 || !strings.Contains(body, want) || strings.Contains(body, target) || strings.Contains(body, "scoped-capability") {
			t.Fatalf("unexpected Skill RPC result: %d %s", status, body)
		}
	}
	skill(`{"skill":"pinned-skill"}`, "Pinned private fixture body")
	skill(`{"skill":"pinned-skill","path":"references/guide.md"}`, "Pinned reference")
	skill(`{"skill":"pinned-skill","path":"archive.zip"}`, "runner_only")
	skill(`{"skill":"only-when-asked"}`, "Pinned private fixture body")
	skill(`{"skill":"pinned-skill","path":"escape"}`, "文件不可用")
	skill(`{"skill":"pinned-skill","path":"../other-workspace-file"}`, "未获准")
	skill(`{"skill":"not-in-this-workspace"}`, "未获准")
	if capabilityChecks.Load() != 5 {
		t.Fatalf("unexpected live authorization count: %d", capabilityChecks.Load())
	}
	active.Store(false)
	skill(`{"skill":"pinned-skill"}`, "未获准")
	name := "plugin_" + plugin.PluginID
	if status, body := call(name, "example", "{}"); status != 200 || !strings.Contains(body, "REMOTE_TOOL_RESULT") {
		t.Fatalf("signed plugin was not usable: %d %s", status, body)
	}
	if status, _ := call(name, "outside_catalogue", "{}"); status != 403 || pluginCalls.Load() != 1 {
		t.Fatal("bridge forwarded a non-granted plugin tool")
	}
	t.Run("real App Server", func(t *testing.T) {
		active.Store(true)
		callCodexResourcesWithRealAppServer(t, prompt, applied)
	})
	t.Run("Mac with local login", func(t *testing.T) {
		active.Store(true)
		checks, calls := capabilityChecks.Load(), pluginCalls.Load()
		callCodexResourcesWithMacLogin(t, prompt, applied)
		if capabilityChecks.Load() <= checks || pluginCalls.Load() <= calls {
			t.Fatal("ordinary native Codex did not actually use both approved tools")
		}
	})
	closeRoutes()
	if status, _ := call(codexSkillServer, codexSkillTool, `{"skill":"pinned-skill"}`); status != 404 {
		t.Fatal("revoked turn route remained open")
	}
	for _, kind := range []string{"report", "restricted-confirmation", "correction", "not-authorized"} {
		testCfg, testTurn := cfg, turn
		switch kind {
		case "report":
			testCfg.ReportOnly = true
		case "restricted-confirmation":
			testCfg.ConfirmationOnly = true
		case "correction":
			testTurn.Input.CorrectionOnly = true
		case "not-authorized":
			testCfg.ChatExecution = false
		}
		routes := map[string]codexlab.MCPServer{}
		prompt, err := projectCodexResources(root, backend.URL, work, testTurn, testCfg, routes)
		if err != nil || prompt != "" || len(routes) != 0 {
			t.Fatalf("%s received extra capability: %v", kind, err)
		}
	}
	taskWork, taskCfg := work, cfg
	taskWork.Mode, taskCfg.Mode = "task", "task"
	routes := map[string]codexlab.MCPServer{}
	if _, err := projectCodexResources(root, backend.URL, taskWork, turn, taskCfg, routes); err != nil || len(routes) != 2 {
		t.Fatalf("ordinary CX task capability projection: %v", err)
	}
}
