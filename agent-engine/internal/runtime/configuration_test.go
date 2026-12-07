package runtime

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestTaskMCPInputCredentialsDoNotReplacePi(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	current := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "workspace", AgentID: "employee", Mode: "task", TaskID: "task", ConversationID: "conversation"}
	cfg := integration.HarnessConfig{
		SessionID: current.SessionID, WorkspaceID: current.WorkspaceID,
		AgentID: current.AgentID, Mode: current.Mode,
		TaskID: current.TaskID, ConversationID: current.ConversationID,
		WorkRole: "ordinary", WorkMCPToken: "test-first", WorkLocalToken: "test-first-local",
		HumanMCPToken: "human-first", HumanToolsToken: "ask-first",
	}
	cfg.Resources.Plugins = []integration.Plugin{{PluginID: "test", AccountID: "account", Endpoint: "/mcp/plugin-connections/account",
		Headers: map[string]string{"Authorization": "Bearer relay-first"}, Tools: []integration.PluginTool{{Name: "lookup"}}}}
	turn := repository.Turn{Input: repository.Input{ID: "first"}}
	first, firstSignature, err := w.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	turn.Input.ID = "second"
	cfg.WorkMCPToken, cfg.WorkLocalToken = "test-second", "test-second-local"
	cfg.HumanMCPToken, cfg.HumanToolsToken = "human-second", "ask-second"
	cfg.Resources.Plugins[0].Headers = map[string]string{"Authorization": "Bearer relay-second"}
	second, secondSignature, err := w.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := second.MCP[workMCPServer]; ok || firstSignature != secondSignature {
		t.Fatal("rotating task credentials changed static Pi configuration")
	}
	if _, ok := second.MCP[humanMCPServer]; ok || second.HumanTools.RecipientsMCPToken != "human-second" ||
		second.HumanTools.RecipientsMCPURL != "http://manager.invalid/mcp/human-confirmations/task" || !second.HumanTools.RecipientsMCP {
		t.Fatal("task recipient lookup must use this input's native MCP registration")
	}
	if _, ok := second.MCP["plugin_test"]; ok || second.RelayHeaders["plugin_test"]["Authorization"] != "Bearer relay-second" ||
		second.RelayServers["plugin_test"].ToolExposure["lookup"] != "direct" {
		t.Fatal("signed plugin relay must use the current grant and retain its tool allowlist")
	}
	if first.HumanTools.Input == second.HumanTools.Input || second.HumanTools.WorkMCPToken != "test-second" ||
		second.HumanTools.WorkMCPURL != "http://manager.invalid/mcp/work-items/ordinary" {
		t.Fatal("latest Work MCP authority was not refreshed in turn configuration")
	}
	cfg.WorkRole = "review"
	_, reviewSignature, err := w.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if secondSignature == reviewSignature {
		t.Fatal("a change of Work tool definitions must still change the signature")
	}
}

func TestCorrectionConfigurationOnlyCarriesHumanReviewTools(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	current := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "workspace", AgentID: "employee", Mode: "task", TaskID: "task", ConversationID: "conversation"}
	for _, role := range []string{"ordinary", "assignee", "review"} {
		cfg := integration.HarnessConfig{SessionID: current.SessionID, WorkspaceID: current.WorkspaceID, AgentID: current.AgentID, Mode: current.Mode, TaskID: current.TaskID, ConversationID: current.ConversationID,
			HumanMCPToken: "human-mcp", HumanToolsToken: "human-local", WorkRole: role, WorkMCPToken: "work-mcp", WorkLocalToken: "work-local", GroupHistoryToken: "history", CapabilityToken: "capability"}
		turn := repository.Turn{Input: repository.Input{ID: "correction", CorrectionOnly: true}}
		out, signature, e := w.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{URL: "http://runner.invalid", Token: "builtin"})
		if e != nil || signature == "" || !out.PlanOnly || len(out.MCP) != 0 || len(out.Skills) != 0 || out.PolicyExtension != "" || out.HumanToolsExtension == "" || out.WorkMCPRole != "" {
			t.Fatalf("role %s exposed unneeded capabilities: err=%v", role, e)
		}
		if out.HumanTools.Token != cfg.HumanToolsToken || out.HumanTools.Input != turn.Input.ID ||
			out.HumanTools.Mode != "task" || !out.HumanTools.ReapprovalOnly || out.HumanTools.RecipientsMCP ||
			out.HumanTools.WorkToken != "" || out.HumanTools.WorkMCPToken != "" {
			t.Fatalf("role %s did not use only input-scoped review tools", role)
		}
	}
}

func TestReportChatOnlyUsesSelectionEndpoint(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat", ReportOnly: true, DelegationToken: "chat-scope", HumanToolsToken: "human", HumanMCPToken: "human"}
	turn := repository.Turn{Input: repository.Input{ID: "report"}}
	out, _, err := w.prepareConfiguration(t.Context(), chat, turn, cfg, integration.Endpoint{URL: "http://runner.invalid", Token: "runner"})
	if err != nil {
		t.Fatal(err)
	}
	server, ok := out.MCP["task_delegation"].(map[string]any)
	if !ok || len(out.MCP) != 1 || len(out.ChatMCP) != 0 || server["url"] != "http://manager.invalid/mcp/task-delegation?mode=report" {
		t.Fatal("legacy report exposed other tools", out.MCP)
	}
	cfg.ReportOnly = false
	ordinary, _, err := w.prepareConfiguration(t.Context(), chat, turn, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	legacy := ordinary.ChatMCP["task_delegation"]
	if legacy.ToolExposure["task_card_start_sub_session"] != "hidden" || !slices.Equal(legacy.RequiredTools, []string{"task_delegation_create_session"}) {
		t.Fatal("legacy chat must retain delegation and hide sub-session tools", legacy.ToolExposure)
	}
	if out.Instruction != ordinary.Instruction || strings.Contains(out.Instruction, "<system-reminder>") {
		t.Fatal("task report changed the stable system instruction")
	}
}

func TestChatCanDelegateWhenRunnerEndpointIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer server.Close()
	runner := &integration.Runner{URL: server.URL, HTTP: server.Client()}
	cfg := integration.HarnessConfig{Mode: "chat", ChatExecution: true, DelegationToken: "delegate"}
	cfg.Resources.Plugins = []integration.Plugin{{PluginID: "docs"}}
	endpoint, err := prepareTurnEndpoint(t.Context(), runner, NewID(), &cfg, repository.Turn{})
	if err != nil || endpoint.URL != "" || cfg.EmployeeResourcesAllowed() || cfg.DelegationToken == "" || len(cfg.Resources.Plugins) != 0 || cfg.ChatTurnInstruction == nil {
		t.Fatalf("chat fallback failed: err=%v endpoint=%s", err, endpoint.URL)
	}
	cfg.Mode = "task"
	if _, err = prepareTurnEndpoint(t.Context(), runner, NewID(), &cfg, repository.Turn{}); err == nil {
		t.Fatal("task proceeded without its environment")
	}
}

func TestChatEmployeeResourcesFollowTurnScope(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "https://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", ConversationID: "conv", SessionID: chat.SessionID, Mode: "chat", ChatExecution: true, CapabilityToken: "per-input", TaskProgressToken: "task-only"}
	cfg.Resources.Plugins = []integration.Plugin{{PluginID: "docs", AccountID: "test", Endpoint: "/mcp/plugin-connections/test", Tools: []integration.PluginTool{{Name: "search"}}}}
	for _, mode := range []string{"ordinary", "report", "confirmation"} {
		cfg.ReportOnly, cfg.ConfirmationOnly = mode == "report", mode == "confirmation"
		turn := repository.Turn{Input: repository.Input{ID: mode}}
		out, _, err := w.prepareConfiguration(t.Context(), chat, turn, cfg, integration.Endpoint{URL: "http://runner.invalid", Token: "builtin"})
		if err != nil {
			t.Fatal(err)
		}
		_, builtin := out.ChatMCP["builtin"]
		_, plugin := out.ChatMCP["plugin_docs"]
		ordinary := mode == "ordinary"
		if builtin != ordinary || plugin != ordinary || (out.HumanTools.CapabilityToken != "") != ordinary || (out.PolicyExtension != "") != ordinary || len(out.RelayServers) != 0 {
			t.Fatalf("incorrect %s tool scope: builtin=%t plugin=%t policy=%t", mode, builtin, plugin, out.PolicyExtension != "")
		}
	}
}

func TestAttachmentToolUsesStableAssignmentCredentialForConversationTasks(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	work := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", TaskID: "task", Mode: "task"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", ConversationID: "conv", TaskID: "task", SessionID: work.SessionID, Mode: "task", AttachmentToken: "assignment-token"}
	first, sig, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "first"}}, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.Instruction, "没有实际读取文件，不要声称已看到内容") || strings.Contains(first.Instruction, "attachment_get") {
		t.Fatal("keep truthful reporting in the prompt and attachment lookup guidance in the tool")
	}
	server, ok := first.MCP[attachmentMCPServer].(map[string]any)
	if !ok || server["url"] != "http://manager.invalid/mcp/input-attachments" || server["exposure"] != "direct" {
		t.Fatalf("unexpected attachment MCP: %#v", server)
	}
	headers, ok := server["headers"].(map[string]string)
	if !ok || len(headers) != 1 || headers["Authorization"] != "Bearer assignment-token" {
		t.Fatalf("attachment capability must not capture an Input in its static config: %#v", headers)
	}
	_, next, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "next"}}, cfg, integration.Endpoint{})
	if err != nil || next != sig {
		t.Fatal("next input unnecessarily changes Pi config", err)
	}

	for _, scenario := range []string{"chat", "report", "task_space", "correction", "no_token"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
			wc, cc := work, cfg
			input := repository.Input{ID: "test-input"}
			switch scenario {
			case "chat":
				wc.Mode, cc.Mode = "chat", "chat"
				wc.TaskID, cc.TaskID = "", ""
			case "report":
				cc.ReportOnly = true
			case "task_space":
				wc.ConversationID, cc.ConversationID = "", ""
				wc.TaskSpaceID, cc.TaskSpaceID = "space", "space"
			case "correction":
				input.CorrectionOnly = true
			case "no_token":
				cc.AttachmentToken = ""
			}
			out, _, e := w.prepareConfiguration(t.Context(), wc, repository.Turn{Input: input}, cc, integration.Endpoint{})
			if _, visible := out.MCP[attachmentMCPServer]; e != nil || visible {
				t.Fatal("attachment tool exposed outside regular conversation task", e)
			}
		})
	}
}

func TestChatBusinessToolsRotateAtTheTurnBoundary(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	work := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "c", Mode: "chat"}
	instruction := "ordinary"
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", ConversationID: "c", SessionID: work.SessionID, Mode: "chat", ChatExecution: true, ChatTurnInstruction: &instruction,
		AttachmentToken: "attachment", GroupHistoryToken: "group", ImageGenerationToken: "image", VideoGenerationToken: "video", ImageEditEnabled: true, XiaohongshuToken: "xhs", WorkMCPToken: "file", TaskProgressToken: "must-stay-task-only"}
	for _, kind := range []string{"ordinary", "report", "confirmation"} {
		cfg.ReportOnly, cfg.ConfirmationOnly = kind == "report", kind == "confirmation"
		out, _, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: kind}}, cfg, integration.Endpoint{})
		if err != nil {
			t.Fatal(err)
		}
		for server, tool := range map[string]string{"input_attachments": "attachment_get", "group_history": "group_history_list_contexts", "artifacts": "artifact_publish", "image_generation": "edit_image", "video_generation": "generate_video", "xiaohongshu": "publish_note"} {
			spec, ok := out.ChatMCP[server]
			if ok != (kind == "ordinary") || (ok && !slices.Contains(spec.RequiredTools, tool)) {
				t.Errorf("%s %s: %+v", kind, server, spec)
			}
		}
		if _, ok := out.ChatMCP["task_progress"]; ok {
			t.Fatal("chat got task progress")
		}
	}
}

func TestChatPassesAttachmentReferencesToTaskWithoutExposingReader(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat", DelegationToken: "delegation"}
	out, _, err := w.prepareConfiguration(t.Context(), chat, repository.Turn{}, cfg, integration.Endpoint{})
	if err != nil || len(out.MCP) != 0 || out.ChatMCP["task_delegation"].URL == "" ||
		!strings.Contains(out.Instruction, "只转交所需的文件引用") || strings.Contains(out.Instruction, "attachment_ids") || strings.Contains(out.Instruction, "attachment_paths") {
		t.Fatal("chat should delegate references without being granted an attachment reader", err)
	}
}

func TestStableChatCatalogKeepsCredentialsSeparate(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat",
		ChatDelegationCatalogToken: "delegate-catalog", DelegationToken: "delegate-live",
		ChatHumanCatalogToken: "human-catalog", HumanMCPToken: "human-live", HumanToolsToken: "human-local"}
	turn := repository.Turn{Input: repository.Input{ID: "this-input"}}
	for _, tc := range []struct {
		name, delegation, human string
		report, private         bool
	}{
		{name: "private", delegation: "delegate-live", human: "human-live", private: true},
		{name: "report", delegation: "delegate-live", human: "human-catalog", report: true, private: true},
		{name: "confirmation-only", delegation: "delegate-catalog", human: "human-live", private: true},
		{name: "group", delegation: "delegate-live"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			c.ReportOnly = tc.report
			if tc.name == "confirmation-only" {
				c.DelegationToken = ""
			}
			if !tc.private {
				c.ChatHumanCatalogToken, c.HumanMCPToken, c.HumanToolsToken = "", "", ""
			}
			out, _, err := w.prepareConfiguration(t.Context(), chat, turn, c, integration.Endpoint{})
			if err != nil {
				t.Fatal(err)
			}
			delegation := out.ChatMCP["task_delegation"]
			expect := "http://manager.invalid/mcp/task-delegation?catalog=stable"
			if tc.report {
				expect += "&mode=report"
			}
			if delegation.URL != expect {
				t.Fatal("stable catalog did not retain report routing restriction")
			}
			assertCatalogHeaders(t, delegation, tc.delegation, turn.Input.ID)
			human, exists := out.ChatMCP[humanMCPServer]
			if exists != tc.private {
				t.Fatal("human tool family depends on conversation, not current turn")
			}
			if exists {
				assertCatalogHeaders(t, human, tc.human, turn.Input.ID)
			}
		})
	}
}

func assertCatalogHeaders(t *testing.T, m pi.ChatMCPServer, token, input string) {
	t.Helper()
	h := m.Headers
	if strings.HasSuffix(token, "-catalog") {
		if h["X-Kiko-Chat-Catalog"] != token || h["X-Kiko-Catalog-Input"] != input || h["Authorization"] != "" {
			t.Fatal("schema-only credential was used as callable authorization")
		}
	} else if h["Authorization"] != "Bearer "+token || h["X-Kiko-Chat-Catalog"] != "" {
		t.Fatal("existing authorization was not kept separate from catalog")
	}
}

func TestNegotiatedTaskVocabulary(t *testing.T) {
	w := Worker{Backend: &integration.Backend{URL: "http://manager.invalid"}}
	for _, modern := range []bool{false, true} {
		cfg := integration.HarnessConfig{Mode: "chat", CardToken: "card", DelegationToken: "delegate", SubSessions: modern}
		out := pi.Config{ChatMCP: map[string]pi.ChatMCPServer{}}
		w.configureChatDelegation(&out, "input", cfg)
		w.configureCardTools(&out, cfg)
		cards := out.ChatMCP["task_cards"]
		if cards.Exposure != "hidden" || cards.ToolExposure["task_card_revise"] != "direct" || cards.ToolExposure["begin_task"] != "" {
			t.Fatalf("wrong card vocabulary for modern=%v: %+v", modern, cards)
		}
		delegation := out.ChatMCP["task_delegation"]
		if (delegation.ToolExposure["task_delegation_create_session"] == "hidden") != modern ||
			slices.Contains(delegation.RequiredTools, "task_card_start_sub_session") != modern {
			t.Fatalf("wrong delegation vocabulary for modern=%v: %+v", modern, delegation)
		}
		cfg.Mode = "task"
		out.RelayServers = map[string]pi.RelayServer{}
		out.RelayHeaders = map[string]map[string]string{}
		w.configureCardTools(&out, cfg)
		tools := out.RelayServers["task_cards"].ToolExposure
		if len(tools) != 2 || tools["task_card_submit_result"] != "direct" || tools["finish_task"] != "" {
			t.Fatalf("wrong worker vocabulary for modern=%v: %v", modern, tools)
		}
	}
}

func TestCardDelegationVisibleInOrdinaryIM(t *testing.T) {
	w := Worker{Backend: &integration.Backend{URL: "http://manager.invalid"}}
	channel := true
	cfg := integration.HarnessConfig{Mode: "chat", CardToken: "card", DelegationToken: "delegate", SubSessions: true, ChatCatalogChannel: &channel, ChatDelegationCatalogToken: "schema"}
	out := pi.Config{ChatMCP: map[string]pi.ChatMCPServer{}}
	w.configureChatDelegation(&out, "input", cfg)
	m := out.ChatMCP["task_delegation"]
	if !strings.Contains(m.URL, "task_cards=enabled") ||
		!slices.Equal(m.RequiredTools, []string{"task_card_start_sub_session", "task_card_inspect_sub_session", "task_card_send_to_sub_session", "task_card_stop_sub_session"}) {
		t.Fatalf("wrong IM card delegation catalog: %+v", m)
	}
	for _, name := range []string{"create_session", "list_sessions", "get_session", "supplement_task", "stop_session"} {
		if m.ToolExposure["task_delegation_"+name] != "hidden" {
			t.Fatalf("legacy delegate tool still exposed: %s", name)
		}
	}
	for _, name := range []string{"task_card_todo_create", "task_card_todo_list", "task_card_todo_start", "task_card_todo_cancel", "task_card_todo_update", "task_card_schedule_create", "task_card_schedule_list", "task_card_schedule_update", "task_card_schedule_cancel"} {
		if m.ToolExposure[name] != "deferred" {
			t.Fatalf("independent tool no longer searchable: %s", name)
		}
	}
	cfg.ReportOnly = true
	w.configureChatDelegation(&out, "input", cfg)
	m = out.ChatMCP["task_delegation"]
	if strings.Contains(m.URL, "task_cards=enabled") || !slices.Equal(m.RequiredTools, []string{"select_artifacts_for_delivery"}) {
		t.Fatalf("report-only catalog changed: %+v", m)
	}
}

func TestAssistantTurnCredentialsDoNotReplacePi(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	worker := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	current := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "workspace", AgentID: "employee", Mode: "task", ConversationID: "conversation"}
	cfg := integration.HarnessConfig{SessionID: current.SessionID, WorkspaceID: current.WorkspaceID, AgentID: current.AgentID,
		Mode: current.Mode, ConversationID: current.ConversationID, AssistantToolSet: "demo"}
	var stable string
	for _, step := range []struct {
		input, management, demo string
		report                  bool
	}{
		{input: "initial-no-grant"},
		{input: "first", management: "management-1", demo: "demo-1"},
		{input: "second", management: "management-2", demo: "demo-2"},
		{input: "demo-only", demo: "demo-3"},
		{input: "revoked"},
		{input: "pure-report", management: "stale-management", demo: "stale-demo", report: true},
	} {
		cfg.EmployeeManagementToken, cfg.AssistantMCPToken, cfg.ReportOnly = step.management, step.demo, step.report
		out, signature, err := worker.prepareConfiguration(t.Context(), current, repository.Turn{Input: repository.Input{ID: step.input}}, cfg, integration.Endpoint{})
		if err != nil || signature == "" || out.HumanToolsExtension == "" {
			t.Fatalf("%s: configuration unusable: %v", step.input, err)
		}
		if stable != "" && stable != signature {
			t.Fatalf("%s: per-turn credential changed the native Pi signature", step.input)
		}
		stable = signature
		if _, exists := out.MCP["employee_management"]; exists {
			t.Fatal("static Pi config contains employee management")
		}
		if _, exists := out.MCP["assistant_demo"]; exists {
			t.Fatal("static Pi config contains assistant demo")
		}
		management, demo := step.management, step.demo
		if step.report {
			management, demo = "", ""
		}
		if out.HumanTools.Mode != "task" || out.HumanTools.Input != step.input ||
			out.HumanTools.EmployeeManagementToken != management || out.HumanTools.AssistantDemoToken != demo {
			t.Fatalf("%s: wrong per-turn Assistant authorization", step.input)
		}
		if (management != "" || demo != "") != (out.HumanTools.AssistantMCPBaseURL == "http://manager.invalid/mcp/assistant") {
			t.Fatalf("%s: wrong per-turn Assistant endpoint", step.input)
		}
	}
}

func TestAssistantTurnCredentialsNotExposedToChatOrCorrection(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	worker := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	for _, mode := range []string{"task", "chat"} {
		current := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "workspace", AgentID: "employee", Mode: mode, ConversationID: "conversation"}
		cfg := integration.HarnessConfig{SessionID: current.SessionID, WorkspaceID: current.WorkspaceID, AgentID: current.AgentID,
			Mode: mode, ConversationID: current.ConversationID, EmployeeManagementToken: "fixture", AssistantToolSet: "demo", AssistantMCPToken: "fixture-demo",
			HumanToolsToken: "fixture-human"}
		turn := repository.Turn{Input: repository.Input{ID: "bound-input", CorrectionOnly: mode == "task"}}
		out, _, err := worker.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{})
		if err != nil || out.HumanTools.EmployeeManagementToken != "" || out.HumanTools.AssistantDemoToken != "" || out.HumanTools.AssistantMCPBaseURL != "" {
			t.Fatalf("%s: Assistant authorization escaped ordinary task scope: %v", mode, err)
		}
	}
}

func TestAssistantTurnSetupErrorIsNotSuccessfulModelTurn(t *testing.T) {
	e := promptSetupFailure(map[string]any{"type": "extension_error", "event": "before_agent_start", "error": "[kiko_assistant_mcp_unavailable]"})
	if !errors.Is(e, promptSetupError("assistant_mcp_unavailable")) || promptErrorKind(e) != "assistant_mcp_unavailable" {
		t.Fatalf("wrong Assistant startup outcome: %v", e)
	}
	if e := promptSetupFailure(map[string]any{"type": "message_update", "event": "before_agent_start", "error": "[kiko_assistant_mcp_unavailable]"}); e != nil {
		t.Fatal("ordinary message content was treated as a trusted failure marker")
	}
}

// Signatures are what Worker compares before deciding whether to replace Pi.
func TestChatSignatureOnlyChangesForStartupConfiguration(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat"}
	var prior string
	for i, input := range []string{"user-1", "user-2", "report", "user-3"} {
		cfg.ReportOnly = input == "report"
		cfg.HumanMCPToken = "human-" + input
		cfg.HumanToolsToken = "local-" + input
		cfg.ChatHumanCatalogToken = "catalog-" + input
		cfg.ChatDelegationCatalogToken = "delegation-schema-" + input
		cfg.DelegationToken = "delegation-" + input
		out, signature, err := w.prepareConfiguration(t.Context(), chat, repository.Turn{Input: repository.Input{ID: input}}, cfg, integration.Endpoint{})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.MCP) != 0 || signature == "" || i > 0 && signature != prior {
			t.Fatalf("%s changed the startup signature or leaked into static MCP", input)
		}
		prior = signature
		human := out.ChatMCP[humanMCPServer]
		if cfg.ReportOnly {
			if human.Headers["Authorization"] != "" || human.Headers["X-Kiko-Catalog-Input"] != input || !strings.Contains(out.ChatMCP["task_delegation"].URL, "mode=report") {
				t.Fatal("wrong report permissions")
			}
		} else if human.Headers["Authorization"] != "Bearer human-"+input || human.Headers["X-Kiko-Human-Input"] != input {
			t.Fatal("wrong human credentials")
		}
	}
	cfg.Configuration.Instruction = "changed startup settings"
	_, next, err := w.prepareConfiguration(t.Context(), chat, repository.Turn{Input: repository.Input{ID: "user-4"}}, cfg, integration.Endpoint{})
	if err != nil || next == prior {
		t.Fatal("a changed system prompt must replace Pi", err)
	}
}

func TestTaskSignatureSeparatesRoundGrantsFromStartupModes(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	work := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", TaskID: NewID(), TaskSpaceID: NewID(), Mode: "task"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: work.SessionID, TaskID: work.TaskID, TaskSpaceID: work.TaskSpaceID, Mode: "task", WorkRole: "assignee"}
	var original string
	for _, input := range []string{"first", "next"} {
		cfg.HumanToolsToken = "ask-" + input
		cfg.HumanMCPToken = "recipients-" + input
		cfg.WorkLocalToken = "local-" + input
		cfg.WorkMCPToken = "work-" + input
		cfg.TaskProgressToken = "progress-" + input
		cfg.TaskSpaceHistoryToken = "history-" + input
		out, signature, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: input}}, cfg, integration.Endpoint{})
		if err != nil || signature == "" || (original != "" && original != signature) {
			t.Fatalf("per-turn task grants changed the startup signature: %v", err)
		}
		if out.HumanTools.Input != input || out.HumanTools.RecipientsMCPToken != cfg.HumanMCPToken ||
			out.HumanTools.WorkMCPToken != cfg.WorkMCPToken || out.HumanTools.TaskSpaceHistoryToken != cfg.TaskSpaceHistoryToken ||
			out.RelayHeaders["task_progress"]["Authorization"] != "Bearer "+cfg.TaskProgressToken {
			t.Fatal("task snapshot did not carry this Turn's grants")
		}
		original = signature
	}
	cfg.WorkRole = "review"
	_, reviewSignature, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "review"}}, cfg, integration.Endpoint{})
	if err != nil || reviewSignature == original {
		t.Fatal("a changed work role must reload tool definitions", err)
	}
	correction, signature, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "correction", CorrectionOnly: true}}, cfg, integration.Endpoint{})
	if err != nil || signature == original || signature == reviewSignature || !correction.PlanOnly || len(correction.ChatMCP) != 0 || len(correction.RelayServers) != 0 {
		t.Fatal("correction-only must replace Pi with its restricted configuration", err)
	}
}

func TestChatDiscoveryTracksCurrentAuthorityWithoutChangingPi(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	for _, channel := range []bool{false, true} {
		var startup string
		for _, mode := range []string{"ordinary", "report", "confirmation", "new user"} {
			cfg := integration.HarnessConfig{
				WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat",
				ChatCatalogChannel: &channel, ChatDelegationCatalogToken: "schema", ChatHumanCatalogToken: "schema-human",
				DelegationToken: "live", HumanMCPToken: "confirmation-live", TaskDetailCardEnabled: channel,
			}
			if mode == "report" {
				cfg.ReportOnly = true
			}
			if mode == "confirmation" {
				cfg.DelegationToken = ""
				cfg.TaskDetailCardEnabled = false
			}
			out, signature, err := w.prepareConfiguration(t.Context(), chat, repository.Turn{Input: repository.Input{ID: mode}}, cfg, integration.Endpoint{})
			if err != nil || startup != "" && startup != signature {
				t.Fatalf("channel=%v %s unexpectedly triggered a restart: %v", channel, mode, err)
			}
			startup = signature
			delegation, hasDelegation := out.ChatMCP["task_delegation"]
			_, hasHuman := out.ChatMCP[humanMCPServer]
			switch mode {
			case "report":
				if hasHuman || hasDelegation != channel {
					t.Fatal("report offered more than authorized channel tools")
				}
				if channel && (delegation.Exposure != "hidden" || len(delegation.ToolExposure) != 2 ||
					delegation.ToolExposure["select_artifacts_for_delivery"] != "direct" || delegation.ToolExposure["send_task_detail_link"] != "direct") {
					t.Fatal("IM report must only see eligible delivery tools")
				}
			case "confirmation":
				if hasDelegation || !hasHuman {
					t.Fatal("confirmation-only offered ordinary tasks or hid the confirmation tools")
				}
			default:
				if !hasHuman || !hasDelegation || delegation.ToolExposure["task_delegation_create_session"] != "" ||
					delegation.ToolExposure["task_card_schedule_create"] != "deferred" ||
					delegation.ToolExposure["get_trigger_run_result"] != "deferred" || delegation.ToolExposure["send_task_detail_link"] != "deferred" {
					t.Fatal("ordinary turn must directly expose core tools and defer optional operations")
				}
			}
		}
	}
}

func TestScopedChatInstructionDoesNotChangePiSignature(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Launcher: "/fixture/bin/pi-launcher", Backend: &integration.Backend{URL: "https://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat"}
	channel := false
	cfg.ChatCatalogChannel = &channel
	cfg.ChatDelegationCatalogToken = "scoped-catalog"
	cfg.Configuration.Instruction = "stable employee and platform"
	var initial string
	for _, tc := range []struct {
		input, prompt, delegation, human string
		report                           bool
	}{
		{"ordinary", "ordinary private instructions", "delegation", "per-input", false},
		{"report", "web report instructions", "delegation", "", true},
		{"confirmation", "restricted confirmation instructions", "", "per-input-second", false},
	} {
		cfg.ChatTurnInstruction, cfg.DelegationToken, cfg.HumanMCPToken, cfg.ReportOnly = &tc.prompt, tc.delegation, tc.human, tc.report
		turn := repository.Turn{Input: repository.Input{ID: tc.input}}
		out, signature, err := w.prepareConfiguration(t.Context(), chat, turn, cfg, integration.Endpoint{})
		if err != nil {
			t.Fatal(err)
		}
		if out.Instruction != cfg.Configuration.Instruction || !out.ChatPromptManaged || out.HumanTools.ChatTurnInstruction != tc.prompt {
			t.Fatalf("misplaced per-turn prompting for %s", tc.input)
		}
		if initial == "" {
			initial = signature
		} else if signature != initial {
			t.Fatalf("turn %s would restart Pi", tc.input)
		}
	}
}
