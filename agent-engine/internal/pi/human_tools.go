package pi

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// ChatMCPServer is a turn snapshot, not a startup definition.
type ChatMCPServer = harness.ChatMCPServer

type MCPDefinition = harness.MCPDefinition

type HumanToolsConfig struct {
	harness.TurnContext        `json:"-"`
	PreserveAssistantCatalogue bool   `json:"preserve_assistant_catalogue,omitempty"`
	ReportOnly                 bool   `json:"report_only,omitempty"`
	ConfirmationOnly           bool   `json:"confirmation_only,omitempty"`
	CataloguePath              string `json:"catalogue_path,omitempty"`
	StableMCP                  bool   `json:"stable_mcp,omitempty"`
	FixedChatCatalog           bool   `json:"fixed_chat_catalog,omitempty"`
	CapabilityToken            string `json:"capability_token,omitempty"`
	TaskSpaceHistoryURL        string `json:"task_space_history_url,omitempty"`
	TaskSpaceHistoryToken      string `json:"task_space_history_token,omitempty"`
	RecipientsMCPURL           string `json:"recipients_mcp_url,omitempty"`
	RecipientsMCPToken         string `json:"recipients_mcp_token,omitempty"`
	AssistantMCPBaseURL        string `json:"assistant_mcp_base_url,omitempty"`
	AssistantDemoToken         string `json:"assistant_demo_token,omitempty"`
	EmployeeManagementToken    string `json:"employee_management_token,omitempty"`
	WorkMCPURL                 string `json:"work_mcp_url,omitempty"`
	WorkMCPToken               string `json:"work_mcp_token,omitempty"`
	WorkURL                    string `json:"work_url,omitempty"`
	WorkToken                  string `json:"work_token,omitempty"`
	WorkRole                   string `json:"work_role,omitempty"`
	URL                        string `json:"url"`
	Token                      string `json:"token"`
	Input                      string `json:"input"`
	CardConfirmationToken      string `json:"card_confirmation_token,omitempty"`
	CardConfirmationURL        string `json:"card_confirmation_url,omitempty"`
	Mode                       string `json:"mode"`
	RecipientsMCP              bool   `json:"recipients_mcp,omitempty"`
	ReapprovalOnly             bool   `json:"reapproval_only,omitempty"`
}

func (h HumanToolsConfig) validForPlan(enabled bool) bool {
	if !enabled {
		return h == (HumanToolsConfig{})
	}
	return h.ReapprovalOnly && !h.FixedChatCatalog && h.CapabilityToken == "" && h.Mode == "task" && h.TurnContext == (harness.TurnContext{}) && h.URL != "" && h.Token != "" && h.Input != "" && !h.RecipientsMCP &&
		h.RecipientsMCPURL == "" && h.RecipientsMCPToken == "" &&
		h.TaskSpaceHistoryURL == "" && h.TaskSpaceHistoryToken == "" &&
		h.WorkMCPURL == "" && h.WorkMCPToken == "" && h.WorkURL == "" && h.WorkToken == "" && h.WorkRole == "" &&
		h.AssistantMCPBaseURL == "" && h.AssistantDemoToken == "" && h.EmployeeManagementToken == ""
}

func (c Config) humanToolsPath() string {
	return filepath.Join(c.RuntimeDirectory, "human-tools.json")
}

// Turn-bound credentials are excluded from the Pi configuration signature.
// Publish them atomically so a reused process never sees a partial file.
// The extension refreshes its native transport only between settled prompts.
func (c Config) PrepareHumanTools() error {
	if c.HumanToolsExtension == "" {
		return nil
	}
	notice := "turn/task-terminal-batch"
	if c.HumanTools.Mode == "chat" {
		notice = "turn/chat-terminal-batch"
	}
	var reminderVariants *[4]string
	if c.HumanTools.Mode == "chat" {
		variants := c.HumanTools.TurnContext.PiReminderVariants()
		reminderVariants = &variants
	}
	data, err := json.Marshal(struct {
		TerminalBatchNotice string     `json:"terminal_batch_notice"`
		ReminderVariants    *[4]string `json:"chat_reminder_variants,omitempty"`
		HumanToolsConfig
		TurnCapabilityPlugins any                          `json:"turn_capability_plugins,omitempty"`
		RelayServers          map[string]RelayServer       `json:"relay_servers,omitempty"`
		RelayHeaders          map[string]map[string]string `json:"relay_headers,omitempty"`
		ChatMCP               map[string]ChatMCPServer     `json:"chat_mcp,omitempty"`
	}{prompts.Text(notice), reminderVariants, c.HumanTools, c.TurnCapabilityPlugins, c.RelayServers, c.RelayHeaders, c.ChatMCP})
	if err != nil {
		return err
	}
	if err = os.MkdirAll(c.RuntimeDirectory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(c.RuntimeDirectory, ".human-tools-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }() //nolint:errcheck // Best-effort cleanup after write/rename.
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), c.humanToolsPath())
}
