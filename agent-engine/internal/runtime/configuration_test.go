package runtime

import (
	"errors"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"net/http"
	"net/http/httptest"
	"reflect"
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
		HumanMCPToken: "human-first", HumanToolsToken: "ask-first", CardToken: "card",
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
	if first.HumanTools.Input == second.HumanTools.Input || second.HumanTools.WorkMCPToken != "" || second.HumanTools.WorkToken != "" {
		t.Fatal("task-card grants changed or legacy Work tools still mounted")
	}
	cfg.WorkRole = "review"
	_, reviewSignature, err := w.prepareConfiguration(t.Context(), current, turn, cfg, integration.Endpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if secondSignature != reviewSignature {
		t.Fatal("legacy work role must not change the task-card tool shape")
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
	if len(out.MCP) != 0 || len(out.ChatMCP) != 0 {
		t.Fatal("legacy report must not mount legacy tools", out)
	}
	cfg.ReportOnly = false
	ordinary, _, err := w.prepareConfiguration(t.Context(), chat, turn, cfg, integration.Endpoint{})
	if err != nil || ordinary.ChatMCP["task_delegation"].URL != "" {
		t.Fatal("current Engine must not fall back to legacy delegation", err)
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
	if !strings.Contains(first.Instruction, "本轮模型未验证视觉输入") || strings.Contains(first.Instruction, "没有实际读取文件") || strings.Contains(first.Instruction, "attachment_get") {
		t.Fatal("keep the conditional vision warning, not duplicated attachment guidance")
	}
	server, ok := first.MCP[attachmentMCPServer].(map[string]any)
	if !ok || server["url"] != "http://manager.invalid/mcp/input-attachments?profile=task" || server["exposure"] != "direct" {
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
		for server, tool := range map[string]string{"input_attachments": "file_materialize", "group_history": "group_history_list_contexts", "artifacts": "save_artifact_to_task_card", "image_generation": "edit_image", "video_generation": "generate_video", "xiaohongshu": "publish_note"} {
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
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat", DelegationToken: "delegation", FixedChatCatalog: true, ChatCatalogTaskCards: true}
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
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat", FixedChatCatalog: true,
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
			expect := "http://manager.invalid/mcp/task-delegation?profile=conversation"
			if delegation.URL != expect {
				t.Fatal("stable catalog did not retain report routing restriction")
			}
			if delegation.Headers["X-Kiko-Chat-Catalog"] != "delegate-catalog" || delegation.Headers["X-Kiko-Catalog-Input"] != turn.Input.ID ||
				(c.DelegationToken == "" && delegation.Headers["Authorization"] != "") ||
				(c.DelegationToken != "" && delegation.Headers["Authorization"] != "Bearer "+c.DelegationToken) {
				t.Fatal("delegation discovery was confused with execution authority")
			}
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
		cfg := integration.HarnessConfig{Mode: "chat", CardToken: "card", DelegationToken: "delegate", SubSessions: modern, FixedChatCatalog: true, ChatCatalogTaskCards: modern}
		out := preparedSession{SessionConfig: harness.SessionConfig{ChatMCP: map[string]pi.ChatMCPServer{}}}
		w.configureChatDelegation(&out, "input", cfg)
		w.configureCardTools(&out, cfg)
		cards := out.ChatMCP["task_cards"]
		if cards.Exposure != "hidden" || cards.ToolExposure["task_card_supplement"] != "direct" || cards.ToolExposure["begin_task"] != "" {
			t.Fatalf("wrong card vocabulary for modern=%v: %+v", modern, cards)
		}
		delegation := out.ChatMCP["task_delegation"]
		if delegation.Exposure != "hidden" || delegation.ToolExposure["reply_now"] != "" || delegation.ToolExposure["task_delegation_create_session"] == "direct" ||
			slices.Contains(delegation.RequiredTools, "task_card_start_sub_session") != modern {
			t.Fatalf("wrong delegation vocabulary for modern=%v: %+v", modern, delegation)
		}
		cfg.Mode = "task"
		out.RelayServers = map[string]pi.RelayServer{}
		out.RelayHeaders = map[string]map[string]string{}
		w.configureCardTools(&out, cfg)
		tools := out.RelayServers["task_cards"].ToolExposure
		if len(tools) != 4 || tools["save_artifact_to_task_card"] != "direct" || tools["file_materialize"] != "direct" || tools["reply_now"] != "" || tools["task_card_get"] != "direct" || tools["task_card_supplement"] != "" || tools["task_card_stop"] != "" || tools["task_card_submit_result"] != "direct" || tools["finish_task"] != "" {
			t.Fatalf("wrong worker vocabulary for modern=%v: %v", modern, tools)
		}
	}
}

func TestMainChatMaterializerUsesOneToolNamespace(t *testing.T) {
	w := Worker{Backend: &integration.Backend{URL: "http://manager.invalid"}}
	for _, hasCards := range []bool{false, true} {
		cfg := integration.HarnessConfig{Mode: "chat", FixedChatCatalog: true, ChatCatalogTaskCards: hasCards,
			CardToken: "card", AttachmentToken: "input-only"}
		out := preparedSession{SessionConfig: harness.SessionConfig{Chat: true, ChatMCP: map[string]pi.ChatMCPServer{}}}
		w.configureFixedChatWorkCatalogue(&out, cfg)
		w.configureConversationFiles(&out, repository.Work{Mode: "chat", ConversationID: "conversation"}, cfg)
		spec, ok := out.ChatMCP["task_cards"]
		if !ok || !slices.Contains(spec.RequiredTools, "file_materialize") {
			t.Fatalf("card availability %v changed the model name: %+v", hasCards, out.ChatMCP)
		}
		if _, found := out.ChatMCP[attachmentMCPServer]; found {
			t.Fatal("duplicate attachment tool name")
		}
		if hasCards != strings.Contains(spec.URL, "/work-items/task-cards") || !hasCards && spec.Headers["Authorization"] != "Bearer input-only" {
			t.Fatal("fallback did not retain input-only authority", spec.URL)
		}
	}
}

func TestCardDelegationVisibleInOrdinaryIM(t *testing.T) {
	w := Worker{Backend: &integration.Backend{URL: "http://manager.invalid"}}
	channel := true
	cfg := integration.HarnessConfig{Mode: "chat", CardToken: "card", DelegationToken: "delegate", SubSessions: true, ChatCatalogChannel: &channel, ChatDelegationCatalogToken: "schema", FixedChatCatalog: true, ChatCatalogTaskCards: true}
	out := preparedSession{SessionConfig: harness.SessionConfig{ChatMCP: map[string]pi.ChatMCPServer{}}}
	w.configureChatDelegation(&out, "input", cfg)
	m := out.ChatMCP["task_delegation"]
	if !strings.Contains(m.URL, "profile=conversation") ||
		!slices.Equal(m.RequiredTools, []string{"task_card_start_sub_session"}) {
		t.Fatalf("wrong IM card delegation catalog: %+v", m)
	}
	for _, name := range []string{"create_session", "list_sessions", "get_session", "supplement_task", "stop_session"} {
		if m.Exposure != "hidden" || m.ToolExposure["task_delegation_"+name] == "direct" {
			t.Fatalf("legacy delegate tool still exposed: %s", name)
		}
	}
	for _, name := range []string{"task_card_todo_create", "task_card_todo_list", "task_card_todo_start", "task_card_todo_cancel", "task_card_todo_update", "task_card_schedule_create", "task_card_schedule_list", "task_card_schedule_update", "task_card_schedule_cancel"} {
		if m.ToolExposure[name] != "direct" {
			t.Fatalf("independent tool no longer searchable: %s", name)
		}
	}
	cfg.ReportOnly = true
	w.configureChatDelegation(&out, "input", cfg)
	m = out.ChatMCP["task_delegation"]
	if !strings.Contains(m.URL, "profile=conversation") || !slices.Equal(m.RequiredTools, []string{"task_card_start_sub_session"}) {
		t.Fatalf("fixed tool definitions changed in report-only turn: %+v", m)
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
	event, _ := pi.ProjectUpdate(pi.Update{"type": "extension_error", "event": "before_agent_start", "error": "[kiko_assistant_mcp_unavailable]"})
	e := promptSetupFailure(event)
	if !errors.Is(e, promptSetupError("assistant_mcp_unavailable")) || promptErrorKind(e) != "assistant_mcp_unavailable" {
		t.Fatalf("wrong Assistant startup outcome: %v", e)
	}
	event, _ = pi.ProjectUpdate(pi.Update{"type": "message_update", "event": "before_agent_start", "error": "[kiko_assistant_mcp_unavailable]"})
	if e := promptSetupFailure(event); e != nil {
		t.Fatal("ordinary message content was treated as a trusted failure marker")
	}
}

// Signatures are what Worker compares before deciding whether to replace Pi.
func TestChatSignatureOnlyChangesForStartupConfiguration(t *testing.T) {
	t.Setenv("KIKO_RUNTIME_TEMP_ROOT", t.TempDir())
	w := Worker{Root: t.TempDir(), Backend: &integration.Backend{URL: "http://manager.invalid"}}
	chat := repository.Work{Assignment: repository.Assignment{SessionID: NewID()}, WorkspaceID: "w", AgentID: "a", ConversationID: "conv", Mode: "chat"}
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat", FixedChatCatalog: true}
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
			if human.Headers["Authorization"] != "" || human.Headers["X-Kiko-Catalog-Input"] != input || !strings.Contains(out.ChatMCP["task_delegation"].URL, "profile=conversation") {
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
	cfg := integration.HarnessConfig{WorkspaceID: "w", AgentID: "a", SessionID: work.SessionID, TaskID: work.TaskID, TaskSpaceID: work.TaskSpaceID, Mode: "task", WorkRole: "assignee", CardToken: "card"}
	cfg.CardContext = `{"task_id":"` + work.TaskID + `","task_space_id":"` + work.TaskSpaceID + `"}`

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
			out.HumanTools.WorkMCPToken != "" || out.HumanTools.TaskSpaceHistoryToken != cfg.TaskSpaceHistoryToken ||
			out.RelayHeaders["task_progress"]["Authorization"] != "Bearer "+cfg.TaskProgressToken {
			t.Fatal("task snapshot did not carry this Turn's grants")
		}
		original = signature
	}

	noBusiness := cfg
	noBusiness.CardContext = `{"task_id":"` + work.TaskID + `"}`
	without, _, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "handoff"}}, noBusiness, integration.Endpoint{})
	if err != nil || without.HumanTools.TaskSpaceHistoryURL != "" || without.HumanTools.TaskSpaceHistoryToken != "" {
		t.Fatalf("internal handoff grouping advertised history: %v", err)
	}
	cfg.WorkRole = "review"
	_, reviewSignature, err := w.prepareConfiguration(t.Context(), work, repository.Turn{Input: repository.Input{ID: "review"}}, cfg, integration.Endpoint{})
	if err != nil || reviewSignature != original {
		t.Fatal("retired work role changed current tool definitions", err)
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
		var exposure map[string]string
		for _, mode := range []string{"ordinary", "report", "restricted guest", "new user"} {
			cfg := integration.HarnessConfig{
				WorkspaceID: "w", AgentID: "a", SessionID: chat.SessionID, ConversationID: "conv", Mode: "chat",
				FixedChatCatalog: true, ChatCatalogTaskCards: true, ChatCatalogChannel: &channel,
				ChatDelegationCatalogToken: "schema", ChatHumanCatalogToken: "schema-human",
				DelegationToken: "live", HumanMCPToken: "confirmation-live", TaskDetailCardEnabled: channel,
				ReportOnly: mode == "report", ConfirmationOnly: mode == "restricted guest",
			}
			if cfg.ConfirmationOnly {
				cfg.DelegationToken = ""
			}
			out, signature, err := w.prepareConfiguration(t.Context(), chat, repository.Turn{Input: repository.Input{ID: mode}}, cfg, integration.Endpoint{})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ConfirmationOnly {
				if len(out.ChatMCP) != 1 || out.ChatMCP[humanMCPServer].URL == "" ||
					!out.HumanTools.ConfirmationOnly || out.HumanTools.CataloguePath != "" || signature == startup ||
					out.Directory == w.nativeDirectory(chat) || len(out.Skills) != 0 {
					t.Fatalf("restricted guest must have a separate journal and only answer tools: %+v", out)
				}
				continue
			}
			if startup != "" && startup != signature {
				t.Fatalf("channel=%v %s unexpectedly triggered a restart", channel, mode)
			}
			startup = signature
			delegation := out.ChatMCP["task_delegation"]
			if delegation.Exposure != "hidden" || delegation.ToolExposure["work_item_get_current"] == "direct" ||
				delegation.ToolExposure["task_delegation_create_session"] == "direct" || delegation.ToolExposure["task_card_schedule_create"] != "direct" ||
				(exposure != nil && !reflect.DeepEqual(exposure, delegation.ToolExposure)) {
				t.Fatalf("%s: tool catalogue missing, varied or exposed legacy tools: %+v", mode, delegation)
			}
			exposure = delegation.ToolExposure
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
		if out.Instruction != cfg.Configuration.Instruction || !out.ChatPromptManaged || out.TurnContext.ChatTurnInstruction != tc.prompt {
			t.Fatalf("misplaced per-turn prompting for %s", tc.input)
		}
		if initial == "" {
			initial = signature
		} else if signature != initial {
			t.Fatalf("turn %s would restart Pi", tc.input)
		}
	}
}

func TestFixedChatTaskAndHumanDirectoryKeepsShapeAcrossRounds(t *testing.T) {
	w := Worker{Backend: &integration.Backend{URL: "http://manager.invalid"}}
	for _, isChannel := range []bool{false, true} {
		var first map[string]pi.ChatMCPServer
		for _, kind := range []string{"ordinary", "report", "confirmation"} {
			cfg := integration.HarnessConfig{
				FixedChatCatalog: true, ChatCatalogTaskCards: true, ChatCatalogChannel: &isChannel,
				ChatDelegationCatalogToken: kind + "-catalog", ChatHumanCatalogToken: kind + "-human",
				ReportOnly: kind == "report", ConfirmationOnly: kind == "confirmation",
			}
			if !cfg.ConfirmationOnly {
				cfg.DelegationToken = kind + "-exec"
				if !cfg.ReportOnly {
					cfg.CardToken, cfg.TaskProgressToken, cfg.WorkMCPToken = "card", "progress", "artifact"
				}
			}
			if !cfg.ReportOnly {
				cfg.HumanMCPToken = kind + "-answer"
			}
			out := preparedSession{}
			w.configureChatTurnMCP(&out, kind, cfg)
			w.configureFixedChatWorkCatalogue(&out, cfg)
			if len(out.ChatMCP) != 5 {
				t.Fatalf("expected all core directory families on %s: %v", kind, out.ChatMCP)
			}
			if _, hasExec := out.ChatMCP["task_delegation"].Headers["Authorization"]; hasExec == cfg.ConfirmationOnly {
				t.Fatal("confirmation gained delegation authority")
			}
			if _, hasExec := out.ChatMCP[humanMCPServer].Headers["Authorization"]; hasExec == cfg.ReportOnly {
				t.Fatal("report gained human answer authority")
			}
			for _, name := range []string{"task_cards", "task_progress", "artifacts"} {
				_, active := out.ChatMCP[name].Headers["Authorization"]
				if active != (kind == "ordinary") {
					t.Fatalf("%s authority for %s", name, kind)
				}
			}
			for key, spec := range out.ChatMCP {
				spec.Headers = nil
				out.ChatMCP[key] = spec
			}
			if first == nil {
				first = out.ChatMCP
			} else if !reflect.DeepEqual(first, out.ChatMCP) {
				t.Fatalf("%s changed the public catalogue layout", kind)
			}
		}
	}
}
