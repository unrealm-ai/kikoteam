package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Codex uses the same signed Manager routes as Pi, never the Pi extension's
// privileged endpoints. Only a grant for the current input can open a route.
func labServers(c harness.SessionConfig, taskSpaceHistory harness.AuthorizedRoute, endpoint integration.Endpoint, backend string, allowStart bool) map[string]codexlab.MCPServer {
	out := map[string]codexlab.MCPServer{}
	base, _ := url.Parse(backend)
	permit := map[string]bool{}
	for _, n := range []string{
		"task_card_create", "task_card_get", "task_card_list", "task_card_update_progress",
		"task_card_supplement", "task_card_stop", "task_card_submit_result",
		"file_materialize", "save_artifact_to_task_card", "reply_with_files", "send_task_detail_link", "get_trigger_run_result",
		"task_card_confirmation_list", "task_card_confirmation_answer", "task_card_confirmation_receipt",
		"task_card_todo_create", "task_card_todo_list", "task_card_todo_start", "task_card_todo_update", "task_card_todo_cancel",
		"task_card_schedule_create", "task_card_schedule_list", "task_card_schedule_update", "task_card_schedule_cancel",
		"generate_image", "edit_image", "generate_video",
	} {
		permit[n] = true
	}
	if allowStart {
		permit["task_card_start_sub_session"] = true
	}
	spaceHistoryTools := toolcontract.TaskSpaceHistoryTools()
	add := func(name, endpoint string, headers map[string]string, tools []string, timeout int) {
		switch name {
		case "task_cards", "task_progress", "task_delegation", "artifacts", humanMCPServer,
			attachmentMCPServer, "task_space_history", "image_generation", "video_generation", "xiaohongshu":
		default:
			return // A plugin's same-named tool is not a platform tool.
		}
		u, e := url.Parse(endpoint)
		if e != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() && (base == nil || u.Host != base.Host || u.Scheme != base.Scheme)) || u.User != nil || u.Fragment != "" {
			return
		}
		toolTimeout := 0
		if name == "xiaohongshu" {
			if endpoint != backend+"/mcp/platform-plugins/xiaohongshu" || timeout <= 0 {
				return
			}
			toolTimeout = timeout
		}
		set := map[string]bool{}
		var selected []string
		for _, t := range tools {
			allowed := permit[t]
			switch name {
			case "xiaohongshu":
				allowed = t == "list_accounts" || t == "post_comment" || t == "publish_note"
			case "task_space_history":
				allowed = slices.Contains(spaceHistoryTools, t)
			}
			if allowed && !set[t] {
				selected = append(selected, t)
				set[t] = true
			}
		}
		if len(selected) == 0 || headers["Authorization"] == "" {
			return
		}
		sort.Strings(selected)
		var required string
		for _, t := range selected {
			if t == "task_card_create" || t == "task_card_submit_result" ||
				t == "task_card_start_sub_session" || t == "task_card_confirmation_answer" {
				required = t
				break
			}
		}
		out[name] = codexlab.MCPServer{URL: endpoint, Headers: headers, Tools: selected, RequiredTool: required, ToolTimeoutSeconds: toolTimeout}
	}
	if endpoint.URL != "" && endpoint.Token != "" {
		out[runnerMCPServer] = codexlab.MCPServer{URL: endpoint.URL, Headers: map[string]string{"Authorization": "Bearer " + endpoint.Token, runnerProfileHeader: "codex"}, Tools: codexBuiltinNames, RequiredTool: "read"}
	}
	for name, entry := range c.ChatMCP {
		if name == runnerMCPServer || entry.Headers["Authorization"] == "" {
			continue
		}
		var tools []string
		for _, required := range entry.RequiredTools {
			if entry.ToolExposure[required] != "hidden" && entry.ToolExposure[required] != "deferred" {
				tools = append(tools, required)
			}
		}
		if len(entry.ToolExposure) > 0 {
			for name, exposure := range entry.ToolExposure {
				if exposure == "direct" {
					tools = append(tools, name)
				}
			}
		}
		add(name, entry.URL, entry.Headers, tools, entry.Timeout)
	}
	// Task attachments use a signed stateless context endpoint.
	if entry, ok := c.MCP[attachmentMCPServer].(map[string]any); ok {
		address, _ := entry["url"].(string)
		headers, _ := entry["headers"].(map[string]string)
		add(attachmentMCPServer, address, headers, []string{"file_materialize"}, 0)
	}
	if cfg := taskSpaceHistory; cfg.Token != "" {
		add("task_space_history", cfg.URL, map[string]string{
			"Authorization": "Bearer " + cfg.Token, "X-Kiko-Task-Space-Input": cfg.Input,
		}, spaceHistoryTools, 0)
	}
	for name, entry := range c.RelayServers {
		var tools []string
		for name, exposure := range entry.ToolExposure {
			if exposure == "direct" {
				tools = append(tools, name)
			}
		}
		add(name, entry.URL, c.RelayHeaders[name], tools, entry.Timeout)
	}
	projectCodexGroupHistory(out, c, backend)
	return out
}

func projectCodexGroupHistory(out map[string]codexlab.MCPServer, c harness.SessionConfig, backend string) {
	const name = "group_history"
	managerURL := backend + "/mcp/group-history"
	var address string
	var headers, exposure map[string]string
	if c.Chat {
		entry := c.ChatMCP[name]
		address, headers, exposure = entry.URL, entry.Headers, entry.ToolExposure
	} else {
		entry, _ := c.MCP[name].(map[string]any)
		address, _ = entry["url"].(string)
		headers, _ = entry["headers"].(map[string]string)
	}
	if address != managerURL || headers["Authorization"] == "" {
		return
	}
	// Pi discovers the rest of this signed catalogue itself. Its chat
	// readiness probe lists only list_contexts, not the whole tool set.
	var tools []string
	for _, tool := range toolcontract.GroupHistoryTools() {
		if exposure[tool] != "hidden" && exposure[tool] != "deferred" {
			tools = append(tools, tool)
		}
	}
	if len(tools) != 0 {
		sort.Strings(tools)
		out[name] = codexlab.MCPServer{URL: address, Headers: headers, Tools: tools}
	}
}

func requireCodexHandoffCardTools(servers map[string]codexlab.MCPServer) error {
	card, ok := servers["task_cards"]
	if !ok {
		return codexlab.ErrTaskCardMCPUnavailable
	}
	want := []string{"task_card_get", "task_card_submit_result"}
	for _, name := range want {
		if !slices.Contains(card.Tools, name) {
			return codexlab.ErrTaskCardMCPUnavailable
		}
	}
	card.RequiredTools = want
	servers["task_cards"] = card
	return nil
}

func configureCodexBoundaries(servers map[string]codexlab.MCPServer, cfg integration.HarnessConfig, turn repository.Turn, backend string) {
	if cfg.CardBoundaryMCPToken == "" || cfg.ReportOnly || cfg.ConfirmationOnly {
		return
	}
	profile := cfg.Mode
	tools := []string{"task_card_confirmation_list_candidates", "task_card_confirmation_request"}
	if turn.Input.CorrectionOnly {
		profile = "correction-" + profile
	} else {
		tools = append(tools, "task_card_confirmation_replace", "task_card_list_eligible_employees", "task_card_handoff")
	}
	if profile != "chat" && profile != "task" && profile != "correction-chat" && profile != "correction-task" {
		return
	}
	servers["kiko_card_boundary"] = codexlab.MCPServer{
		URL:     backend + "/mcp/human-confirmations/boundary/" + profile,
		Headers: map[string]string{"Authorization": "Bearer " + cfg.CardBoundaryMCPToken, "X-Kiko-Human-Input": turn.Input.ID},
		Tools:   tools, RequiredTool: "task_card_confirmation_request",
	}
}

func labSignature(model, instruction string, servers map[string]codexlab.MCPServer) string {
	data, _ := json.Marshal(servers)
	return digest([]byte("codex-local-lab\x00" + model + "\x00" + instruction + "\x00" + string(data)))
}

type bridgedCodex struct {
	*codexlab.Client
	cleanup         func()
	gate            *codexlab.TurnGate
	recordDirectory string
	protocol        string
}

func (c *bridgedCodex) Close() error { c.cleanup(); return c.Client.Close() }

func (c *bridgedCodex) persistNativeReference() error {
	return writeCodexSessionRecord(c.recordDirectory, c.SessionID(), c.protocol)
}

func (c *bridgedCodex) settleTools(ctx context.Context) (toolSettlement, error) {
	receipt, uncertain, err := c.gate.Seal(ctx)
	out := toolSettlement{humanUnresolved: uncertain == "human", workUnresolved: uncertain == "handoff"}
	switch receipt.Kind {
	case "human":
		out.humanRequest = receipt.ID
	case "handoff":
		out.workBoundary = receipt.ID
	}
	return out, err
}

func (w *Worker) planCodex(current repository.Work, turn repository.Turn, cfg integration.HarnessConfig,
	endpoint *integration.Endpoint, config harness.SessionConfig, turnContext harness.TurnContext, taskSpaceHistory harness.AuthorizedRoute, runtimeDir string, lane groupNativeLane) (turnLaunch, error) {
	if cfg.WorkRole == "assignee" || cfg.WorkRole == "review" || turn.Input.CorrectionOnly && cfg.CardBoundaryMCPToken == "" {
		return turnLaunch{}, errors.New("Codex does not support this execution scope")
	}
	if !cfg.EmployeeResourcesAllowed() {
		*endpoint = integration.Endpoint{}
	}
	servers := labServers(config, taskSpaceHistory, *endpoint, w.Backend.URL,
		current.Mode == "chat" && cfg.SubSessions && cfg.CardToken != "" && !cfg.ReportOnly)
	if turn.Input.CorrectionOnly {
		// Deliberately empty before mounting the restricted approval lane.
		servers = map[string]codexlab.MCPServer{}
	}
	configureCodexBoundaries(servers, cfg, turn, w.Backend.URL)
	instruction := codexTurnInstructions(config, turnContext, servers)
	// The initial resource selection is common; this adapter projects it
	// into the native Runner read path and the Codex MCP allowlist.
	cfg.Resources.Skills = config.Skills
	skillPrompt, err := projectCodexResources(w.Root, w.Backend.URL, current, turn, cfg, servers)
	if err != nil {
		return turnLaunch{}, err
	}
	if current.CardHandoffExecution && !turn.Input.CorrectionOnly {
		if err = requireCodexHandoffCardTools(servers); err != nil {
			return turnLaunch{}, err
		}
	}
	if skillPrompt != "" {
		instruction += "\n" + skillPrompt
	}
	model := config.Model
	signature := labSignature(model.Protocol+"\x00"+model.BaseURL+"\x00"+model.ID+"\x00"+model.Key+"\x00"+cfg.ReasoningEffort, instruction, servers)
	if lane.persistent {
		signature = digest([]byte(signature + "\x00" + lane.key))
	}
	return turnLaunch{
		signature: signature, nativeRuntimeDirectory: runtimeDir,
		humanBoundary:   cfg.CardBoundaryMCPToken != "",
		workBoundary:    cfg.CardBoundaryMCPToken != "" && !turn.Input.CorrectionOnly,
		allowCommentary: cfg.EmployeeResourcesAllowed() && (turn.Input.PrincipalType == "web" || turn.Input.PrincipalType == "channel"),
		start: func(ctx context.Context, native string, _ *harness.StartupTimings) (harness.Client, error) {
			return w.startCodex(ctx, current, turn.Input, cfg, instruction, native, servers)
		},
	}, nil
}

func (w *Worker) startCodex(ctx context.Context, current repository.Work, input repository.Input, cfg integration.HarnessConfig, instruction, nativeID string, servers map[string]codexlab.MCPServer) (harnessClient, error) {
	protocol := cfg.Configuration.Protocol
	target, err := codexlab.ResolveTurnEndpoint(ctx, protocol)
	if err != nil {
		return nil, err
	}
	onHost := target.OnHost()
	if w.CodexMCP == nil {
		return nil, errors.New("Codex requires a per-turn MCP bridge")
	}
	dirs, err := prepareCodexSessionDirectories(w.Root, current.WorkspaceID, current.SessionID, protocol == "codex_local", onHost)
	if err != nil {
		return nil, err
	}
	lane := groupLane(current, cfg, input)
	if lane.isolated {
		// Both API and host Codex use the App Server's native storage; a
		// group may only resume a thread referenced by its exact local shard.
		nativeID = ""
		if lane.persistent {
			dirs.record, err = lane.directory(dirs.record)
			if err != nil {
				return nil, err
			}
			nativeID, err = groupNativeRecord(dirs.record, protocol)
			if err != nil {
				return nil, err
			}
		}
	}
	servers, gate, cleanup, err := w.CodexMCP.RegisterTurn(servers, onHost)
	if err != nil {
		return nil, err
	}
	provider := codexlab.Provider{
		Protocol: protocol, BaseURL: cfg.Configuration.BaseURL, APIKey: cfg.APIKey, Effort: cfg.ReasoningEffort,
		Ephemeral:         lane.isolated && !lane.persistent,
		TrustedCompletion: trustedSceneInstruction(input),
	}
	c, err := target.Start(ctx, cfg.Configuration.ModelID, dirs.work, instruction, nativeID, servers, provider)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &bridgedCodex{Client: c, cleanup: cleanup, gate: gate, recordDirectory: dirs.record, protocol: protocol}, nil
}

// The DB remains authoritative. This private, rebuildable record is for
// correlating KIKO's per-Session directory with App Server-managed history.
func writeCodexSessionRecord(dir, nativeID, protocol string) error {
	payload, err := json.Marshal(struct {
		ThreadID string `json:"native_thread_id"`
		Protocol string `json:"protocol"`
	}{nativeID, protocol})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	file := filepath.Join(dir, "session.json")
	if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() &&
		info.Mode().Perm() == 0600 && info.Size() == int64(len(payload)) {
		if current, err := os.ReadFile(file); err == nil && string(current) == string(payload) {
			return nil
		}
	}
	tmp, err := os.CreateTemp(dir, ".session-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(payload)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func codexTurnInstructions(prepared harness.SessionConfig, turn harness.TurnContext, servers map[string]codexlab.MCPServer) string {
	instruction := prepared.Instruction
	if !prepared.Chat || !prepared.ChatPromptManaged {
		instruction += "\n\n" + prompts.Text("session/input-source")
	}
	runnerGuidance := ""
	if _, runnerAvailable := servers[runnerMCPServer]; runnerAvailable {
		runnerGuidance = "\n" + prompts.Text("session/runner-tool-boundary")
	}
	instruction += "\n\n" + prompts.Fill("session/kiko-tool-boundary", map[string]string{"runner_guidance": runnerGuidance})
	if reminder := turn.Reminder(false, false); reminder != "" {
		instruction += "\n\n" + reminder
	}
	return instruction
}
