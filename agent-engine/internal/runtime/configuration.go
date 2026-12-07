package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

const humanMCPServer = "human_confirmation"
const workMCPServer = "work_items"
const attachmentMCPServer = "input_attachments"

func (w *Worker) nativeDirectory(current repository.Work) string {
	return filepath.Join(w.Root, "workspaces", current.WorkspaceID, "sessions", current.SessionID, "pi")
}

func (w *Worker) prepareConfiguration(ctx context.Context, current repository.Work, turn repository.Turn, cfg integration.HarnessConfig, endpoint integration.Endpoint) (pi.Config, string, error) {

	if !configurationOwnerMatches(current, cfg) {
		return pi.Config{}, "", errors.New("execution configuration identity mismatch")
	}
	if cfg.WebhookFile != nil {
		if err := w.materializeWebhookFile(current, *cfg.WebhookFile); err != nil {
			return pi.Config{}, "", err
		}
	}

	// Pi records its cwd in the native history. Recreate the same private
	// directory on every assignment before opening that history.
	temp, err := sessionNodePath("temp", current.SessionID)
	if err != nil {
		return pi.Config{}, "", err
	}
	if err := ensurePrivateDir(temp); err != nil {
		return pi.Config{}, "", err
	}
	native := w.nativeDirectory(current)
	out := pi.Config{Directory: native, RuntimeDirectory: temp, PiCommand: w.Pi, Launcher: w.Launcher, Instruction: cfg.Configuration.Instruction, Model: cfg.Model(), Chat: current.Mode == "chat", MCP: map[string]any{}}
	if w.Sandboxes != nil {
		out.Lifetime = w.Sandboxes.Lifetime
	}
	if turn.Input.CorrectionOnly {
		out.PlanOnly = true
		out.Instruction += prompts.Text("turn/task-plan-only")
		if cfg.HumanToolsToken != "" {
			w.configureHumanTools(&out, turn, cfg, false)
			out.HumanTools.ReapprovalOnly = true
			out.HumanTools.Mode = "task" // The restricted adapter only exposes candidate lookup and reapproval.
		}
		return configurationSignature(out, cfg.APIKey)
	}
	if cfg.ReportOnly {
		cfg.HumanMCPToken = ""
		cfg.HumanToolsToken = ""
	}
	if cfg.HumanToolsToken != "" && (current.Mode == "task" || cfg.HumanMCPToken == "" && cfg.CardToken == "") {
		w.configureHumanTools(&out, turn, cfg, cfg.HumanMCPToken != "")
	}
	if current.Mode == "task" && cfg.CardToken == "" && cfg.WorkLocalToken != "" && cfg.WorkMCPToken != "" {
		out.HumanTools.WorkURL = w.Backend.URL + "/api/internal/v1/sessions/" + current.SessionID + "/work-item-tools"
		out.HumanTools.WorkToken = cfg.WorkLocalToken
		out.HumanTools.WorkRole = cfg.WorkRole
		out.HumanTools.WorkMCPURL = w.Backend.URL + "/mcp/work-items/" + cfg.WorkRole
		out.HumanTools.WorkMCPToken = cfg.WorkMCPToken
		// Role changes alter the set and schema of local boundary tools.
		out.WorkMCPRole = cfg.WorkRole
	}
	if current.Mode == "task" {
		if cfg.CardToken != "" && cfg.HumanToolsToken != "" {
			out.HumanTools.CardConfirmationToken = cfg.HumanToolsToken
			out.HumanTools.CardConfirmationURL = w.Backend.URL + "/api/internal/v1/sessions/" + cfg.SessionID + "/human-tools"
		}
		if cfg.HumanMCPToken != "" {
			out.HumanTools.RecipientsMCPURL = w.Backend.URL + "/mcp/human-confirmations/task"
			out.HumanTools.RecipientsMCPToken = cfg.HumanMCPToken
		}
	}
	if cfg.EmployeeResourcesAllowed() {
		w.configureAssistantTurnMCP(&out, turn.Input.ID, cfg)
	}
	if current.Mode == "chat" {
		w.configureChatTurnMCP(&out, turn.Input.ID, cfg)
		if cfg.CardToken != "" && cfg.HumanToolsToken != "" && !cfg.ConfirmationOnly && !cfg.ReportOnly {
			out.HumanTools.CardConfirmationToken = cfg.HumanToolsToken
			out.HumanTools.CardConfirmationURL = w.Backend.URL + "/api/internal/v1/sessions/" + cfg.SessionID + "/human-tools"
		}
	}
	configureBuiltin(&out, cfg, endpoint)
	if cfg.EmployeeResourcesAllowed() {
		w.configureConversationFiles(&out, current, cfg)
		if err := w.configureEmployeeResources(ctx, &out, current, cfg); err != nil {
			return out, "", err
		}
	} else if current.Mode == "chat" {
		if _, _, err := w.linkSkills(ctx, current, nil); err != nil {
			return out, "", err
		}
	}
	if cfg.EmployeeResourcesAllowed() && !cfg.ReportOnly && !cfg.ConfirmationOnly {
		if current.TaskSpaceID != "" && cfg.TaskSpaceHistoryToken != "" {
			out.HumanTools.TaskSpaceHistoryURL = w.Backend.URL + "/mcp/task-space-history"
			out.HumanTools.TaskSpaceHistoryToken = cfg.TaskSpaceHistoryToken
		}
		if cfg.GroupHistoryToken != "" && current.ConversationID != "" {
			configureContextMCP(&out, "group_history", w.Backend.URL+"/mcp/group-history", cfg.GroupHistoryToken, "group_history_list_contexts")
		}
		w.configureBusinessTools(&out, cfg)
	}
	return configurationSignature(out, cfg.APIKey, cfg.Resources.Skills...)
}

func configureBuiltin(out *pi.Config, cfg integration.HarnessConfig, endpoint integration.Endpoint) {
	if endpoint.URL == "" || !cfg.EmployeeResourcesAllowed() {
		return
	}
	headers := map[string]string{"Authorization": "Bearer " + endpoint.Token}
	if cfg.Mode == "chat" {
		out.ChatMCP["builtin"] = pi.ChatMCPServer{URL: endpoint.URL, Headers: headers, RequiredTools: []string{"read"}}
	} else {
		out.MCP["builtin"] = map[string]any{"url": endpoint.URL, "headers": headers, "exposure": "direct"}
	}
}

// Rotate chat MCP transports at settled prompt boundaries without replacing Pi.
func (w *Worker) configureChatTurnMCP(out *pi.Config, input string, cfg integration.HarnessConfig) {
	out.HumanToolsExtension = w.humanToolsExtension()
	out.HumanTools.Mode, out.HumanTools.Input = "chat", input
	out.ChatMCP = map[string]pi.ChatMCPServer{}
	out.ChatPromptManaged = cfg.ChatTurnInstruction != nil
	if cfg.ChatTurnInstruction != nil {
		out.HumanTools.ChatTurnInstruction = *cfg.ChatTurnInstruction
	} else if cfg.AttachmentToken == "" {
		out.Instruction += prompts.Text("turn/chat-attachments-legacy")
	}
	w.configureChatHumanMCP(out, input, cfg)
	if cfg.DelegationToken != "" || cfg.ChatDelegationCatalogToken != "" {
		w.configureChatDelegation(out, input, cfg)
	}
}

func (w *Worker) configureChatHumanMCP(out *pi.Config, input string, cfg integration.HarnessConfig) {
	// A schema-only grant cannot be used by the model. Older Managers
	// still support the original catalogue-only compatibility path.
	if cfg.HumanMCPToken == "" && (cfg.ChatCatalogChannel != nil || cfg.ChatHumanCatalogToken == "") {
		return
	}
	route := w.Backend.URL + "/mcp/human-confirmations/chat"
	if cfg.ChatHumanCatalogToken != "" {
		route += "?catalog=stable"
	}
	headers := chatCatalogHeaders(cfg.ChatHumanCatalogToken, input)
	if cfg.HumanMCPToken != "" {
		headers = map[string]string{"Authorization": "Bearer " + cfg.HumanMCPToken, "X-Kiko-Human-Input": input}
	}
	out.ChatMCP[humanMCPServer] = pi.ChatMCPServer{URL: route, Headers: headers,
		RequiredTools: []string{"task_card_confirmation_list", "task_card_confirmation_answer", "task_card_confirmation_receipt"}}
}

func chatCatalogHeaders(token, input string) map[string]string {
	return map[string]string{"X-Kiko-Chat-Catalog": token, "X-Kiko-Catalog-Input": input}
}

func (w *Worker) configureChatDelegation(out *pi.Config, input string, cfg integration.HarnessConfig) {
	route := w.Backend.URL + "/mcp/task-delegation"
	headers := map[string]string{"Authorization": "Bearer " + cfg.DelegationToken}
	if cfg.ChatDelegationCatalogToken != "" {
		route += "?catalog=stable"
		if cfg.TaskDetailCardEnabled {
			route += "&task_detail=enabled"
		}
		if cfg.ReportOnly {
			route += "&mode=report"
		}
		if cfg.DelegationToken == "" {
			headers = chatCatalogHeaders(cfg.ChatDelegationCatalogToken, input)
		}
	} else if cfg.ReportOnly {
		// Older Managers can expose an empty report catalogue (Web) or a
		// selection-only catalogue (IM). Without the stable-catalogue grant,
		// keep the legacy startup path: availability cannot be inferred from
		// visible tool names when the authorized catalogue may be empty.
		out.MCP["task_delegation"] = map[string]any{"url": route + "?mode=report", "headers": headers, "exposure": "direct"}
		return
	}
	// Select the new catalog only for a per-input grant in an ordinary chat.
	if cfg.SubSessions && cfg.CardToken != "" && !cfg.ReportOnly && cfg.DelegationToken != "" {
		separator := "?"
		if cfg.ChatDelegationCatalogToken != "" {
			separator = "&"
		}
		route += separator + "task_cards=enabled"
	}
	spec := pi.ChatMCPServer{URL: route, Headers: headers, RequiredTools: []string{"task_delegation_create_session"}}
	if cfg.ChatCatalogChannel != nil && !configureChatDiscovery(&spec, cfg) {
		return
	}
	if !cfg.ReportOnly {
		if spec.ToolExposure == nil {
			spec.ToolExposure = map[string]string{}
		}
		subSessionTools := []string{"task_card_start_sub_session", "task_card_inspect_sub_session", "task_card_send_to_sub_session", "task_card_stop_sub_session"}
		if cfg.SubSessions && cfg.CardToken != "" {
			spec.RequiredTools = subSessionTools
			for _, name := range subSessionTools {
				spec.ToolExposure[name] = "direct"
			}
			for _, name := range []string{"task_delegation_create_session", "task_delegation_list_sessions", "task_delegation_get_session", "task_delegation_supplement_task", "task_delegation_stop_session"} {
				spec.ToolExposure[name] = "hidden"
			}
		} else {
			for _, name := range subSessionTools {
				spec.ToolExposure[name] = "hidden"
			}
		}
	}
	out.ChatMCP["task_delegation"] = spec
}

func configureChatDiscovery(spec *pi.ChatMCPServer, cfg integration.HarnessConfig) bool {
	if cfg.DelegationToken == "" {
		return false // Only a schema grant: never offer business tools for discovery.
	}
	if cfg.ReportOnly {
		if !*cfg.ChatCatalogChannel {
			return false
		}
		spec.Exposure = "hidden"
		spec.RequiredTools = []string{"select_artifacts_for_delivery"}
		spec.ToolExposure = map[string]string{"select_artifacts_for_delivery": "direct"}
		if cfg.TaskDetailCardEnabled {
			spec.ToolExposure["send_task_detail_link"] = "direct"
			spec.RequiredTools = append(spec.RequiredTools, "send_task_detail_link")
		}
		return true
	}
	spec.Description = "任务委派；另可搜索待办、定时执行、事项变更及当前渠道支持的结果交付工具"
	spec.ToolExposure = map[string]string{
		"task_card_todo_list":   "deferred",
		"task_card_todo_create": "deferred", "task_card_todo_start": "deferred",
		"task_card_todo_cancel": "deferred", "task_card_todo_update": "deferred",
		"task_card_schedule_create": "deferred", "task_card_schedule_list": "deferred",
		"task_card_schedule_update": "deferred",
		"task_card_schedule_cancel": "deferred",
		"work_item_get_current":     "deferred", "work_item_amend_requirements": "deferred",
		"get_trigger_run_result": "deferred", "send_task_detail_link": "deferred",
		"select_artifacts_for_delivery": "direct",
	}
	return true
}

func (w *Worker) configureEmployeeResources(ctx context.Context, out *pi.Config, current repository.Work, cfg integration.HarnessConfig) error {
	dir, missing, err := w.linkSkills(ctx, current, cfg.Resources.Skills)
	if err != nil {
		return err
	}
	if dir != "" {
		out.Skills = []string{dir}
	}
	if current.Mode == "task" || len(cfg.Resources.Plugins) > 0 || dir != "" {
		w.configureRemotePlugins(out, current, cfg)
	}
	problems := append(cfg.Resources.Problems, missing...)
	if len(problems) != 0 {
		data, err := json.Marshal(problems)
		if err != nil {
			return err
		}
		message := prompts.Fill("turn/capability-unavailable", map[string]string{"problems_json": string(data)})
		appendBusinessInstruction(out, message)
	}
	return nil
}

func appendBusinessInstruction(out *pi.Config, message string) {
	if out.ChatPromptManaged {
		out.HumanTools.ChatTurnInstruction += message
	} else {
		out.Instruction += message
	}
}

func (w *Worker) configureCardTools(out *pi.Config, cfg integration.HarnessConfig) {
	headers := map[string]string{"Authorization": "Bearer " + cfg.CardToken, "X-Kiko-Work-Input": out.HumanTools.Input}
	url := w.Backend.URL + "/mcp/work-items/task-cards"
	submit := "task_card_submit_result"
	chatTools := []string{"task_card_create", "task_card_revise", "task_card_get", "task_card_list"}
	exposure := map[string]string{submit: "direct", "task_card_read_artifact": "direct"}
	if cfg.Mode == "task" {
		out.RelayServers["task_cards"] = pi.RelayServer{URL: url, ToolExposure: exposure}
		out.RelayHeaders["task_cards"] = headers
		return
	}
	for _, name := range chatTools {
		exposure[name] = "direct"
	}
	out.ChatMCP["task_cards"] = pi.ChatMCPServer{URL: url, Headers: headers, Exposure: "hidden", ToolExposure: exposure, RequiredTools: append(chatTools, submit, "task_card_read_artifact")}
	out.ChatMCP["task_progress"] = pi.ChatMCPServer{URL: w.Backend.URL + "/mcp/task-progress", Headers: map[string]string{"Authorization": "Bearer " + cfg.TaskProgressToken, "X-Kiko-Progress-Input": out.HumanTools.Input}, RequiredTools: []string{"task_card_update_progress"}}
}

func (w *Worker) configureBusinessTools(out *pi.Config, cfg integration.HarnessConfig) {
	if cfg.CardToken != "" {
		w.configureCardTools(out, cfg)
	}
	if cfg.Mode == "task" && cfg.TaskProgressToken != "" && !cfg.ReportOnly {
		out.RelayServers["task_progress"] = pi.RelayServer{URL: w.Backend.URL + "/mcp/task-progress", ToolExposure: map[string]string{"task_card_update_progress": "direct"}}
		out.RelayHeaders["task_progress"] = map[string]string{"Authorization": "Bearer " + cfg.TaskProgressToken, "X-Kiko-Progress-Input": out.HumanTools.Input}
		out.Instruction += prompts.Text("turn/task-progress")
	}
	w.configureImageTool(out, cfg.ImageGenerationToken, cfg.ImageEditEnabled)
	w.configureVideoTool(out, cfg.VideoGenerationToken)
	if cfg.XiaohongshuToken != "" && !cfg.ReportOnly {
		out.HumanToolsExtension = w.humanToolsExtension()
		exposure := map[string]string{"list_accounts": "direct", "post_comment": "direct"}
		if cfg.ConversationID != "" {
			exposure["publish_note"] = "direct"
		}
		configureBusinessRelay(out, "xiaohongshu", w.Backend.URL+"/mcp/platform-plugins/xiaohongshu", cfg.XiaohongshuToken, 465, exposure)
	}
}

func (w *Worker) configureConversationFiles(out *pi.Config, current repository.Work, cfg integration.HarnessConfig) {
	if current.ConversationID != "" {
		message := prompts.Text("turn/project-file")
		if !out.Model.Vision {
			message += prompts.Text("turn/no-vision")
		}
		appendBusinessInstruction(out, message)
	}
	if cfg.ReportOnly || cfg.ConfirmationOnly {
		return
	}
	if current.Mode == "chat" && cfg.WorkMCPToken != "" {
		out.ChatMCP["artifacts"] = pi.ChatMCPServer{URL: w.Backend.URL + "/mcp/work-items/chat-artifacts", Headers: map[string]string{"Authorization": "Bearer " + cfg.WorkMCPToken, "X-Kiko-Work-Input": out.HumanTools.Input}, RequiredTools: []string{"artifact_publish"}}
	}
	if cfg.AttachmentToken == "" || current.ConversationID == "" {
		return
	}
	configureContextMCP(out, attachmentMCPServer, w.Backend.URL+"/mcp/input-attachments", cfg.AttachmentToken, "attachment_get")
	appendBusinessInstruction(out, prompts.Text("turn/attachment-boundary"))
}

func configureContextMCP(out *pi.Config, name, url, token, tool string) {
	headers := map[string]string{"Authorization": "Bearer " + token}
	if out.Chat {
		out.ChatMCP[name] = pi.ChatMCPServer{URL: url, Headers: headers, RequiredTools: []string{tool}}
		return
	}
	out.MCP[name] = map[string]any{"url": url, "headers": headers, "exposure": "direct"}
}

func configureBusinessRelay(out *pi.Config, name, url, token string, timeout int, exposure map[string]string) {
	headers := map[string]string{"Authorization": "Bearer " + token}
	if out.Chat {
		tools := make([]string, 0, len(exposure))
		for tool := range exposure {
			tools = append(tools, tool)
		}
		sort.Strings(tools)
		out.ChatMCP[name] = pi.ChatMCPServer{URL: url, Headers: headers, RequiredTools: tools, Exposure: "hidden", ToolExposure: exposure, Timeout: timeout}
		return
	}
	out.RelayServers[name] = pi.RelayServer{URL: url, Timeout: timeout, ToolExposure: exposure}
	out.RelayHeaders[name] = headers
}

func (w *Worker) configureImageTool(out *pi.Config, token string, edit bool) {
	if token == "" {
		return
	}
	out.HumanToolsExtension = w.humanToolsExtension()
	exposure := map[string]string{"generate_image": "direct"}
	if edit {
		exposure["edit_image"] = "direct"
		appendBusinessInstruction(out, prompts.Text("turn/image-edit"))
	}
	configureBusinessRelay(out, "image_generation", w.Backend.URL+"/mcp/platform-plugins/image-generation", token, 340, exposure)
	appendBusinessInstruction(out, prompts.Text("turn/image-generate"))
}

func (w *Worker) configureVideoTool(out *pi.Config, token string) {
	if token == "" {
		return
	}
	out.HumanToolsExtension = w.humanToolsExtension()
	configureBusinessRelay(out, "video_generation", w.Backend.URL+"/mcp/platform-plugins/video-generation", token, 75, map[string]string{"generate_video": "direct"})
	appendBusinessInstruction(out, prompts.Text("turn/video-generate"))
}

func (w *Worker) configureHumanTools(out *pi.Config, turn repository.Turn, cfg integration.HarnessConfig, recipientsMCP bool) {
	out.HumanToolsExtension = w.humanToolsExtension()
	out.HumanTools = pi.HumanToolsConfig{
		URL:   w.Backend.URL + "/api/internal/v1/sessions/" + cfg.SessionID + "/human-tools",
		Token: cfg.HumanToolsToken, Input: turn.Input.ID, Mode: cfg.Mode, RecipientsMCP: recipientsMCP,
	}
}

// Enable the existing extension throughout an ordinary task Session, including
// turns that have no Assistant authorization. A missing grant removes its
// registration at the next prompt boundary, not the native Pi process.
func (w *Worker) configureAssistantTurnMCP(out *pi.Config, input string, cfg integration.HarnessConfig) {
	out.HumanToolsExtension = w.humanToolsExtension()
	out.HumanTools.Mode, out.HumanTools.Input = cfg.Mode, input
	if cfg.ReportOnly {
		return
	}
	out.HumanTools.EmployeeManagementToken = cfg.EmployeeManagementToken
	if cfg.AssistantToolSet == "demo" {
		out.HumanTools.AssistantDemoToken = cfg.AssistantMCPToken
	}
	if out.HumanTools.EmployeeManagementToken != "" || out.HumanTools.AssistantDemoToken != "" {
		out.HumanTools.AssistantMCPBaseURL = w.Backend.URL + "/mcp/assistant"
	}
}

func (w *Worker) humanToolsExtension() string {
	return filepath.Join(filepath.Dir(filepath.Dir(w.Launcher)), "extensions/human-tools.mjs")
}

func configurationSignature(out pi.Config, key string, skills ...integration.Skill) (pi.Config, string, error) {
	if len(skills) == 0 {
		skills = nil
	}
	// The key is included only in this in-memory hash, never in a public event.
	data, err := json.Marshal(struct {
		Config      pi.Config
		Skills      []integration.Skill
		Key         string
		Environment map[string]string
		// Local definitions are registered at startup. Only their shape and
		// endpoint belong here; the input and bearer rotate between prompts.
		HasHumanTools       bool
		RecipientsMCPURL    string
		RecipientsMCP       bool
		TaskSpaceHistoryURL string
	}{out, skills, key, out.Environment, out.HumanTools.Token != "", out.HumanTools.RecipientsMCPURL, out.HumanTools.RecipientsMCP, out.HumanTools.TaskSpaceHistoryURL})
	if err != nil {
		return out, "", err
	}
	return out, digest(data), nil
}

func configurationOwnerMatches(w repository.Work, c integration.HarnessConfig) bool {
	if c.SessionID != w.SessionID || c.WorkspaceID != w.WorkspaceID || c.AgentID != w.AgentID || c.Mode != w.Mode || c.TaskID != w.TaskID {
		return false
	}
	if w.TaskSpaceID != "" {
		return w.Mode == "task" && w.TaskID != "" && w.ConversationID == "" && c.ConversationID == "" && c.TaskSpaceID == w.TaskSpaceID
	}
	return w.ConversationID != "" && c.ConversationID == w.ConversationID && c.TaskSpaceID == ""
}
func (w *Worker) configureRemotePlugins(out *pi.Config, current repository.Work, cfg integration.HarnessConfig) {
	out.Environment = map[string]string{}
	out.RelayServers = map[string]pi.RelayServer{}
	out.RelayHeaders = map[string]map[string]string{}
	serverNames := map[string]string{}
	counts := map[string]int{}
	for _, p := range cfg.Resources.Plugins {
		counts[p.PluginID]++
	}
	for _, plugin := range cfg.Resources.Plugins {
		name := "plugin_" + plugin.PluginID
		if counts[plugin.PluginID] > 1 {
			name = "plugin_" + plugin.AccountID
		}
		serverNames[plugin.AccountID] = name
		exposure := map[string]string{}
		for _, tool := range plugin.Tools {
			exposure[tool.Name] = "direct"
		}
		if strings.HasPrefix(plugin.Endpoint, "/mcp/plugin-connections/") {
			if current.Mode == "chat" {
				tools := make([]string, 0, len(plugin.Tools))
				for _, tool := range plugin.Tools {
					tools = append(tools, tool.Name)
				}
				out.ChatMCP[name] = pi.ChatMCPServer{URL: w.Backend.URL + plugin.Endpoint, Headers: plugin.Headers, Exposure: "hidden", ToolExposure: exposure, RequiredTools: tools}
				continue
			}
			out.RelayServers[name] = pi.RelayServer{URL: w.Backend.URL + plugin.Endpoint, ToolExposure: exposure}
			out.RelayHeaders[name] = plugin.Headers
			continue
		}
		headers := map[string]string{}
		for header, value := range plugin.Headers {
			key := "KIKO_PLUGIN_" + strings.ReplaceAll(name, "-", "") + "_AUTH"
			out.Environment[key] = value
			headers[header] = "${" + key + "}"
		}
		out.MCP[name] = map[string]any{"url": plugin.Endpoint, "headers": headers, "exposure": "hidden", "toolExposure": exposure}
	}
	if cfg.CapabilityToken != "" {
		out.PolicyExtension = filepath.Join(filepath.Dir(filepath.Dir(w.Launcher)), "extensions/capability-policy.mjs")
		policyPlugins := []map[string]any{}
		for _, p := range cfg.Resources.Plugins {
			policyPlugins = append(policyPlugins, map[string]any{"plugin_id": p.PluginID, "account_id": p.AccountID, "server": serverNames[p.AccountID], "tools": p.Tools, "relay": strings.HasPrefix(p.Endpoint, "/mcp/plugin-connections/")})
		}
		token := cfg.CapabilityToken
		if current.Mode == "chat" {
			out.HumanTools.CapabilityToken = token
			token = ""
		}
		out.Policy = map[string]any{"url": w.Backend.URL + "/api/internal/v1/sessions/" + current.SessionID + "/capability-calls", "token": token, "plugins": policyPlugins}
	}
}
