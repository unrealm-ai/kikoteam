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
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Codex uses the same signed Manager routes as Pi, never the Pi extension's
// privileged endpoints. Only a grant for the current input can open a route.
func labServers(c pi.Config, endpoint integration.Endpoint, backend string, allowStart bool) map[string]codexlab.MCPServer {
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
		"task_space_history_list_tasks", "task_space_history_get_task", "task_space_history_save_summary",
		"generate_image", "edit_image", "generate_video",
	} {
		permit[n] = true
	}
	if allowStart {
		permit["task_card_start_sub_session"] = true
	}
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
			if name == "xiaohongshu" {
				allowed = t == "list_accounts" || t == "post_comment" || t == "publish_note"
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
		out["kiko_runner"] = codexlab.MCPServer{URL: endpoint.URL, Headers: map[string]string{"Authorization": "Bearer " + endpoint.Token}, Tools: chatBuiltinNames, RequiredTool: "read"}
	}
	for name, entry := range c.ChatMCP {
		if name == "builtin" || entry.Headers["Authorization"] == "" {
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
	if cfg := c.HumanTools; cfg.TaskSpaceHistoryToken != "" {
		add("task_space_history", cfg.TaskSpaceHistoryURL, map[string]string{
			"Authorization": "Bearer " + cfg.TaskSpaceHistoryToken, "X-Kiko-Task-Space-Input": cfg.Input,
		}, []string{"task_space_history_list_tasks", "task_space_history_get_task", "task_space_history_save_summary"}, 0)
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

func projectCodexGroupHistory(out map[string]codexlab.MCPServer, c pi.Config, backend string) {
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
	for _, tool := range []string{"group_history_get_query", "group_history_list_contexts", "group_history_read_messages"} {
		if exposure[tool] != "hidden" && exposure[tool] != "deferred" {
			tools = append(tools, tool)
		}
	}
	if len(tools) != 0 {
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
	cleanup func()
	gate    *codexlab.TurnGate
}

func (c *bridgedCodex) Close() error { c.cleanup(); return c.Client.Close() }

func (w *Worker) startCodex(ctx context.Context, current repository.Work, input repository.Input, cfg integration.HarnessConfig, instruction, nativeID string, servers map[string]codexlab.MCPServer) (harnessClient, error) {
	protocol := cfg.Configuration.Protocol
	target, err := codexlab.ResolveEndpoint(protocol)
	if err != nil {
		return nil, err
	}
	onHost := target.Hostname() == "host.docker.internal"
	var cwd string
	if onHost {
		cwd = os.Getenv("KIKO_LOCAL_CODEX_WORK_ROOT")
		if !filepath.IsAbs(cwd) || w.CodexMCP == nil {
			return nil, errors.New("host Codex requires an isolated work directory and MCP bridge")
		}
	} else {
		// A fresh conversation doesn't have to wait for Runner to create
		// durable storage. CX has a private, stable node-local directory.
		session, e := sessionNodePath("temp", current.SessionID)
		if e != nil {
			return nil, e
		}
		if e = ensurePrivateDir(session); e != nil {
			return nil, e
		}
		cwd = filepath.Join(session, "codex-work")
		if e = ensurePrivateDir(cwd); e != nil {
			return nil, e
		}
	}
	if w.CodexMCP == nil {
		return nil, errors.New("Codex requires a per-turn MCP bridge")
	}
	servers, gate, cleanup, err := w.CodexMCP.RegisterTurn(servers, onHost)
	if err != nil {
		return nil, err
	}
	provider := codexlab.Provider{Protocol: protocol, BaseURL: cfg.Configuration.BaseURL, APIKey: cfg.APIKey, Effort: cfg.ReasoningEffort}
	if input.ProcessCompletion {
		provider.TrustedCompletion = prompts.Fill("turn/codex-process-completion", map[string]string{"receipt": input.Text})
	} else if input.CorrectionOnly {
		provider.TrustedCompletion = prompts.Text("turn/task-plan-only")
	} else if input.HumanRequestID != nil {
		// useHumanResume verified the authorized source, card, revision and
		// status. Keep raw answers in the input, never at developer priority.
		provider.TrustedCompletion = prompts.Text("turn/codex-human-resume")
	}
	c, err := target.Start(ctx, cfg.Configuration.ModelID, cwd, instruction, nativeID, servers, provider)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &bridgedCodex{Client: c, cleanup: cleanup, gate: gate}, nil
}
