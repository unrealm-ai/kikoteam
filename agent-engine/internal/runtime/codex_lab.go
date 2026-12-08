package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

// This isolated lab reuses the existing KIKO authorization snapshots. It does
// not wire native Pi-extension writes or unmanaged third-party endpoints.
func labServers(c pi.Config, endpoint integration.Endpoint, backend string, allowStart bool) map[string]codexlab.MCPServer {
	out := map[string]codexlab.MCPServer{}
	base, _ := url.Parse(backend)
	permit := map[string]bool{}
	for _, n := range []string{
		"task_delegation_create_session", "task_delegation_list_sessions", "task_delegation_get_session", "task_delegation_supplement_task", "task_delegation_stop_session",
		"start_sub_session", "inspect_sub_session", "send_to_sub_session", "stop_sub_session",
		"list_pending_human_confirmations", "submit_human_confirmation", "get_human_confirmation_receipt",
		"work_item_get_current", "work_item_list_handoff_employees", "task_delegation_list_todos", "task_delegation_list_scheduled_tasks", "list_human_confirmation_scopes", "list_human_confirmation_recipients",
		"begin_task", "create_task", "list_task_cards", "list_tasks", "get_task", "read_task_artifact",
		"update_task_progress", "attachment_get", "group_history_list_contexts", "group_history_get_messages", "task_space_history_list_tasks",
		// Current task-card names for capabilities already permitted above.
		"task_card_create", "task_card_get", "task_card_list", "task_card_update_progress",
		"task_card_confirmation_list", "task_card_confirmation_answer", "task_card_confirmation_receipt",
	} {
		permit[n] = true
	}
	if allowStart {
		permit["task_card_start_sub_session"] = true
	}
	add := func(name, endpoint string, headers map[string]string, tools []string) {
		u, e := url.Parse(endpoint)
		if e != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() && (base == nil || u.Host != base.Host || u.Scheme != base.Scheme)) || u.User != nil || u.Fragment != "" {
			return
		}
		set := map[string]bool{}
		var selected []string
		for _, t := range tools {
			if permit[t] && !set[t] {
				selected = append(selected, t)
				set[t] = true
			}
		}
		if len(selected) == 0 {
			return
		}
		sort.Strings(selected)
		out[name] = codexlab.MCPServer{URL: endpoint, Headers: headers, Tools: selected}
	}
	if endpoint.URL != "" {
		out["kiko_runner"] = codexlab.MCPServer{URL: endpoint.URL, Headers: map[string]string{"Authorization": "Bearer " + endpoint.Token}, Tools: []string{"read", "find", "grep", "ls", "write", "edit"}, RequiredTool: "read"}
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
		add(name, entry.URL, entry.Headers, tools)
	}
	for name, entry := range c.RelayServers {
		var tools []string
		for name, exposure := range entry.ToolExposure {
			if exposure == "direct" {
				tools = append(tools, name)
			}
		}
		add(name, entry.URL, c.RelayHeaders[name], tools)
	}
	return out
}

func labSignature(model, instruction string, servers map[string]codexlab.MCPServer) string {
	data, _ := json.Marshal(servers)
	return digest([]byte("codex-local-lab\x00" + model + "\x00" + instruction + "\x00" + string(data)))
}

type bridgedCodex struct {
	*codexlab.Client
	cleanup func()
}

func (c *bridgedCodex) Close() error { c.cleanup(); return c.Client.Close() }

func (w *Worker) startCodex(ctx context.Context, current repository.Work, cfg integration.HarnessConfig, instruction, nativeID string, servers map[string]codexlab.MCPServer) (harnessClient, error) {
	protocol := cfg.Configuration.Protocol
	target, _, err := codexlab.EndpointForProtocol(protocol)
	if err != nil {
		return nil, err
	}
	onHost := target.Hostname() == "host.docker.internal"
	cwd := filepath.Join(filepath.Dir(w.nativeDirectory(current)), "codex-lab-work")
	if onHost {
		cwd = os.Getenv("KIKO_LOCAL_CODEX_WORK_ROOT")
		if !filepath.IsAbs(cwd) || w.CodexMCP == nil {
			return nil, errors.New("host Codex requires an isolated work directory and MCP bridge")
		}
	} else if err = ensurePrivateDir(cwd); err != nil {
		return nil, err
	}
	cleanup := func() {}
	if w.CodexMCP != nil {
		servers, cleanup, err = w.CodexMCP.Register(servers, onHost)
		if err != nil {
			return nil, err
		}
	}
	c, err := codexlab.Start(ctx, cfg.Configuration.ModelID, cwd, instruction, nativeID, servers, codexlab.Provider{Protocol: protocol, BaseURL: cfg.Configuration.BaseURL, APIKey: cfg.APIKey, Effort: cfg.ReasoningEffort})
	if err != nil {
		cleanup()
		return nil, err
	}
	return &bridgedCodex{Client: c, cleanup: cleanup}, nil
}
