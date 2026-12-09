package repository

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	pc "github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	gateway "github.com/unrealm-ai/kikoteam/backend/internal/webgw/mcp"
)

func mountWorkspaceMCPFixture(t *testing.T, mux *http.ServeMux, db *sql.DB, auth *service.AuthService, agents *service.AgentService, models *service.ModelService, cap *service.RuntimeService, mgr *manager.Service, origin, root string) {
	t.Helper()
	links := &service.WorkspaceMCP{Store: &WorkspaceMCPStore{DB: db}, Secret: []byte(strings.Repeat("m", 32)), Origin: origin}
	cap.Plugins.Probe = &runtimeProbe{}
	mux.Handle("/api/", (&pc.Server{Auth: auth, Workspaces: &service.WorkspaceService{Store: NewWorkspaceStore(db)}, WorkspaceMCP: links, Agents: agents, Models: models, Skills: cap.Skills, Plugins: cap.Plugins, Packages: cap.Packages, Catalog: &ResourceCatalog{DB: db, Assets: cap.Skills.Assets, Plugins: cap.Plugins}, Origin: origin}).Handler())
	h, err := (gateway.Gateway{Plugins: cap.Plugins, Links: links, Business: mux, Manager: mgr}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/mcp/workspace/{token}", h)
	mux.Handle("/", http.FileServer(http.Dir(filepath.Join(root, "web", "dist"))))
}

// The deterministic upstream requests native Pi tools in sequence. Manager,
// Engine, Runner, artifact storage and the two client transports are real.
func workspaceMCPReply(t *testing.T, w http.ResponseWriter, b runtimeRequest) {
	var user string
	var tools []string
	for _, m := range b.Messages {
		if m.Role == "user" {
			user = fmt.Sprint(m.Content)
			tools = nil
		}
		if m.Role == "tool" {
			tools = append(tools, fmt.Sprint(m.Content))
		}
	}
	if !strings.Contains(user, "MCP-DELIVERY") {
		humanTextStream(t, w, "已收到工作区提问")
		return
	}
	id := receiptID(b, cardFieldID)
	if len(tools) > 0 && strings.Contains(tools[len(tools)-1], `"isError":true`) {
		t.Errorf("delivery tool failed: %.450s", tools[len(tools)-1])
		humanTextStream(t, w, "未能交付")
		return
	}
	var name string
	var args any
	switch len(tools) {
	case 0:
		name = "task_cards__task_card_create"
		args = map[string]any{"title": "工作区接入验收", "goal": "将验收报告交付给工作区", "request_key": "mcp-delivery", "needs_acceptance": true}
	case 1:
		name = "builtin__bash_start"
		args = map[string]any{"command": "mkdir -p outputs && printf 'workspace MCP verified' > outputs/mcp-report.txt", "yield_time_ms": 1000}
	case 2:
		name = "artifacts__save_artifact_to_task_card"
		args = map[string]string{"task_id": id, "path": "outputs/mcp-report.txt"}
	case 3:
		name = "task_cards__task_card_submit_result"
		args = map[string]string{"task_id": id, "result": "验收报告已交付"}
	default:
		humanTextStream(t, w, "请查收工作区验收报告")
		return
	}
	humanToolStream(t, w, []string{"mcp__" + name}, []any{args})
}

type mcpTestClient struct {
	t       *testing.T
	ctx     context.Context
	session *sdk.ClientSession
}

func connectWorkspaceMCP(t *testing.T, ctx context.Context, link string) mcpTestClient {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "workspace-e2e", Version: "1"}, nil)
	s, err := c.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: link}, nil)
	if err != nil {
		t.Fatal("MCP handshake failed")
	}
	t.Cleanup(func() { _ = s.Close() })
	return mcpTestClient{t, ctx, s}
}
func (c mcpTestClient) tool(name string, in map[string]any) map[string]any {
	c.t.Helper()
	r, err := c.session.CallTool(c.ctx, &sdk.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		c.t.Fatalf("%s: %s", name, err)
	}
	if r.IsError {
		c.t.Fatalf("%s: %.500s", name, r.Content[0].(*sdk.TextContent).Text)
	}
	v, ok := r.StructuredContent.(map[string]any)
	if !ok {
		c.t.Fatalf("%s: unexpected result %T", name, r.StructuredContent)
	}
	return v
}
func verifyWorkspaceMCP(t *testing.T, ctx context.Context, db *sql.DB, origin, token, w, model string, wait func(func() bool)) {
	t.Helper()
	base := origin + "/api/v1/workspaces/" + w
	browser := func(method, path, body string) map[string]any {
		t.Helper()
		r, e := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		r.AddCookie(&http.Cookie{Name: "kiko_session", Value: token})
		r.Header.Set("X-CSRF-Protection", "1")
		r.Header.Set("Content-Type", "application/json")
		res, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close() //nolint:errcheck // Test cleanup.
		var v map[string]any
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil || res.StatusCode >= 300 {
			t.Fatalf("workspace HTTP %s: status %d %v %v", path, res.StatusCode, v["error"], e)
		}
		return v
	}
	active := browser("PUT", "/mcp-link", `{"version":0}`)
	link := active["url"].(string)
	m := connectWorkspaceMCP(t, ctx, link)
	tools, err := m.session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) < 50 {
		t.Fatal("workspace tool discovery", err)
	}
	if m.tool("get_workspace", nil)["id"] != w {
		t.Fatal("workspace mismatch")
	}
	employee := m.tool("create_agent", map[string]any{"body": map[string]string{"name": "接入验收员工", "model_profile_id": model}})
	agent := employee["id"].(string)
	setupWorkspaceMCPResources(t, m, agent)
	q := map[string]any{"agent_id": agent, "idempotency_key": "first-mcp-question", "text": "MCP-DELIVERY 请生成验收报告"}
	receipt := m.tool("ask_employee", q)
	if replay := m.tool("ask_employee", q); replay["input_id"] != receipt["input_id"] || replay["replayed"] != true {
		t.Fatal("question replay duplicated")
	}
	private := browser("POST", "/conversations/web-direct", fmt.Sprintf(`{"agent_id":%q}`, agent))
	denied, e := m.session.CallTool(ctx, &sdk.CallToolParams{Name: "get_conversation", Arguments: map[string]any{"conversation_id": private["id"]}})
	if e != nil || !denied.IsError {
		t.Fatal("MCP could read a member's private chat")
	}
	changed := map[string]any{"agent_id": agent, "text": "conflicting text", "idempotency_key": q["idempotency_key"]}
	conflict, e := m.session.CallTool(ctx, &sdk.CallToolParams{Name: "ask_employee", Arguments: changed})
	if e != nil || !conflict.IsError || !strings.Contains(conflict.Content[0].(*sdk.TextContent).Text, "idempotency_conflict") {
		t.Fatal("conflicting input reused receipt")
	}
	input := m.tool("get_session_input", map[string]any{"session_id": receipt["session_id"], "input_id": receipt["input_id"]})
	if input["principal_type"] != "workspace_mcp" || input["workspace_mcp_version"] != float64(1) {
		t.Fatal("input attribution", input["principal_type"])
	}
	result := func() map[string]any {
		return m.tool("get_question_result", map[string]any{"input_id": receipt["input_id"]})
	}
	wait(func() bool { return result()["turn_status"] == "completed" })
	r := result()
	if !strings.Contains(fmt.Sprint(r["reply"], r["messages"]), "请查收工作区验收报告") {
		t.Fatal("question result did not contain the formal reply")
	}
	var correctAttribution bool
	err = db.QueryRowContext(ctx, `SELECT count(*)>=2 AND bool_and(event->>'principal_type'='workspace_mcp' AND (event->>'workspace_mcp_version') IS NOT DISTINCT FROM '1')
 FROM manager_session_events WHERE session_id=$1 AND event->>'message_id'=$2 AND event->>'type' IN ('user.message','input.updated')`, receipt["session_id"], receipt["input_id"]).Scan(&correctAttribution)
	if err != nil || !correctAttribution {
		t.Fatal("Manager and Engine events must retain the originating link version", err)
	}
	activity := m.tool("observe_session", map[string]any{"session_id": receipt["session_id"]})
	if len(activity["activity"].([]any)) == 0 || activity["after_cursor"] == "" {
		t.Fatal("session observation did not return events and a cursor")
	}
	cards := r["tasks"].([]any)
	if len(cards) != 1 {
		t.Fatalf("expected one correlated task; result=%v", r)
	}
	id := cards[0].(map[string]any)["task_id"].(string)
	readCard := func() map[string]any {
		return m.tool("get_task", map[string]any{"task_id": id})["card"].(map[string]any)
	}
	card := readCard()
	files := card["files"].([]any)
	if len(files) != 1 || card["state"] != "review" {
		t.Fatalf("delivery: %v", card)
	}
	f := files[0].(map[string]any)
	data := m.tool("get_session_artifact_content", map[string]any{"session_id": f["session_id"], "artifact_id": f["artifact_id"]})
	if data["content_base64"] != "d29ya3NwYWNlIE1DUCB2ZXJpZmllZA==" {
		t.Fatal("immutable artifact differs")
	}
	if part := m.tool("get_task_artifact_content", map[string]any{"task_id": id, "artifact_id": f["artifact_id"], "offset_bytes": 10}); part["content_base64"] != "TUNQIHZlcmlmaWVk" {
		t.Fatal("task artifact range differs", part)
	}
	for _, pick := range []struct {
		tool, key string
	}{
		{"get_session_artifact_content", "session_id"},
		{"get_task_artifact_content", "task_id"},
	} {
		wrong, e := m.session.CallTool(ctx, &sdk.CallToolParams{Name: pick.tool, Arguments: map[string]any{
			pick.key: manager.NewID(), "artifact_id": f["artifact_id"],
		}})
		if e != nil || !wrong.IsError {
			t.Fatalf("%s resolved file without its session/task: %v", pick.tool, e)
		}
	}
	c := browser("GET", "/conversations/"+receipt["conversation_id"].(string), "")
	if c["workspace_mcp"] != true {
		t.Fatal("web conversation missing")
	}
	if browser("GET", "/tasks/"+id, "")["task_id"] != id {
		t.Fatal("web card differs")
	}
	const note = "MCP follow-up"
	reserved := m.tool("reserve_web_attachment", map[string]any{"conversation_id": receipt["conversation_id"], "idempotency_key": "note", "body": map[string]any{"name": "note.txt", "size": len(note)}})
	uploaded := m.tool("upload_attachment", map[string]any{"conversation_id": receipt["conversation_id"], "attachment_id": reserved["id"], "content_base64": base64.StdEncoding.EncodeToString([]byte(note))})
	if uploaded["status"] != "ready" {
		t.Fatal("follow-up attachment is not ready")
	}
	follow := m.tool("ask_employee", map[string]any{"conversation_id": receipt["conversation_id"], "text": "谢谢", "attachment_ids": []any{uploaded["id"]}, "idempotency_key": "followup"})
	wait(func() bool {
		return m.tool("get_question_result", map[string]any{"input_id": follow["input_id"]})["turn_status"] == "completed"
	})
	if result()["turn_id"] != r["turn_id"] || follow["input_id"] == receipt["input_id"] {
		t.Fatal("reply correlation changed after follow-up")
	}
	if script := os.Getenv("KIKO_WORKSPACE_MCP_BROWSER"); script != "" {
		cmd := exec.CommandContext(ctx, "node", script, origin, w, receipt["web_url"].(string), id)
		cmd.Stdin = strings.NewReader(token)
		if output, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("browser acceptance: %v %.1200s", e, output)
		}
	} else {
		browser("POST", "/mcp-link/rotate", `{"version":1}`)
	}
	// An initialized client and a new HTTP request both lose their old authority.
	if _, err = m.session.CallTool(ctx, &sdk.CallToolParams{Name: "get_workspace"}); err == nil {
		t.Fatal("rotated URL still accepted")
	}
	state := browser("GET", "/mcp-link", "")
	if state["enabled"] == false {
		state = browser("PUT", "/mcp-link", fmt.Sprintf(`{"version":%.0f}`, state["version"]))
	}
	current := browser("POST", "/mcp-link/reveal", fmt.Sprintf(`{"version":%.0f}`, state["version"]))
	fresh := connectWorkspaceMCP(t, ctx, current["url"].(string))
	if fresh.tool("get_task", map[string]any{"task_id": id})["task_id"] != id {
		t.Fatal("rotation lost history")
	}
	fresh.tool("decide_task_card", map[string]any{"task_id": id, "body": map[string]any{"edition": card["edition"], "state": "delivered"}})
	if browser("GET", "/tasks/"+id, "")["card"].(map[string]any)["state"] != "delivered" {
		t.Fatal("task acceptance through MCP was not visible on the web")
	}
	browser("DELETE", "/mcp-link", fmt.Sprintf(`{"version":%.0f}`, state["version"]))
	if _, err = fresh.session.CallTool(ctx, &sdk.CallToolParams{Name: "get_workspace"}); err == nil {
		t.Fatal("deleted link still accepted")
	}
	var principals int
	if e := db.QueryRow("SELECT count(*) FROM platform_accounts WHERE mcp_workspace_id=$1", w).Scan(&principals); e != nil || principals != 1 {
		t.Fatal("service identity changed", e)
	}
}
func setupWorkspaceMCPResources(t *testing.T, m mcpTestClient, agent string) {
	t.Helper()
	body := func(v any) map[string]any { return map[string]any{"body": v} }
	const skillDoc = "---\nname: workspace-check\ndescription: Verify a workspace setup\n---\nReturn the current workspace name.\n"
	const reference = "Read the current workspace name."
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	if err := writer.AddFS(fstest.MapFS{"SKILL.md": {Data: []byte(skillDoc)}, "references/check.txt": {Data: []byte(reference)}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	imp := m.tool("import_skill", body(map[string]string{"source": "zip", "zip_base64": base64.StdEncoding.EncodeToString(archive.Bytes())}))
	skill := m.tool("create_skill", body(map[string]any{"import_id": imp["id"], "name": "工作区检查"}))
	file := m.tool("read_skill_version_file", map[string]any{"skill_id": skill["id"], "skill_version_id": skill["current_version_id"], "path": "references/check.txt"})
	if file["content_base64"] != base64.StdEncoding.EncodeToString([]byte(reference)) {
		t.Fatal("uploaded Skill asset differs")
	}
	plugin := m.tool("upload_plugin", map[string]any{"definition_json": `{"name":"Workspace catalog probe","endpoint":"https://mcp.example.test/tools","auth_type":"none"}`})
	if m.tool("get_plugin_version", map[string]any{"plugin_id": plugin["id"], "version_id": plugin["version_id"]})["id"] != plugin["id"] {
		t.Fatal("plugin version missing")
	}
	m.tool("put_shared_plugin_account", map[string]any{"plugin_id": plugin["id"], "body": map[string]any{"plugin_version_id": plugin["version_id"], "name": "Shared", "version": 0}})
	if len(m.tool("test_plugin_connection", map[string]any{"plugin_id": plugin["id"], "plugin_version_id": plugin["version_id"]})["tools"].([]any)) != 2 {
		t.Fatal("plugin discovery failed")
	}
	for _, resource := range []struct {
		kind        string
		id, version any
	}{{"skill", skill["id"], skill["current_version_id"]}, {"plugin", plugin["id"], plugin["version_id"]}} {
		packs := m.tool("list_capability_packages", map[string]any{"agent_id": agent})["items"].([]any)
		pack := packs[0].(map[string]any)
		params := map[string]any{resource.kind + "_id": resource.id, "body": map[string]any{"version_id": resource.version, "targets": []any{map[string]any{"agent_id": agent, "package_id": pack["id"], "package_version": pack["version"]}}}}
		m.tool("assign_"+resource.kind, params)
	}
	packs := m.tool("list_capability_packages", map[string]any{"agent_id": agent})["items"].([]any)
	pack := packs[0].(map[string]any)
	if len(pack["skills"].([]any)) != 1 || len(pack["plugins"].([]any)) < 1 {
		t.Fatal("resource assignments missing", pack)
	}
}
