package service

import (
	"context"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type Engine struct {
	ID           string `json:"engine_id"`
	HostID       string `json:"host_id"`
	Endpoint     string `json:"endpoint"`
	Capacity     int    `json:"capacity"`
	HeartbeatSeq int64  `json:"heartbeat_seq,string"`
	Accepting    bool   `json:"accepting"`
}
type Assignment struct {
	SessionID    string `json:"session_id"`
	AssignmentID string `json:"assignment_id"`
	Generation   int64  `json:"generation,string"`
}
type HarnessConfig struct {
	FrozenTaskAdmission        bool                      `json:"-"`
	ReasoningEffort            string                    `json:"reasoning_effort,omitempty"`
	XiaohongshuToken           string                    `json:"xiaohongshu_token,omitempty"`
	ScheduleTimezone           string                    `json:"schedule_timezone,omitempty"`
	VideoGenerationToken       string                    `json:"video_generation_token,omitempty"`
	ImageEditEnabled           bool                      `json:"image_edit_enabled,omitempty"`
	ImageGenerationToken       string                    `json:"image_generation_token,omitempty"`
	EmployeeManagementToken    string                    `json:"employee_management_token,omitempty"`
	PreserveAssistantCatalogue bool                      `json:"preserve_assistant_catalogue,omitempty"`
	EmployeeManagementEligible bool                      `json:"-"`
	KikoAssistant              bool                      `json:"-"`
	AssistantToolSet           string                    `json:"assistant_tool_set,omitempty"`
	AssistantMCPToken          string                    `json:"assistant_mcp_token,omitempty"`
	AttachmentToken            string                    `json:"attachment_token,omitempty"`
	ChatExecution              bool                      `json:"chat_execution,omitempty"`
	ReportOnly                 bool                      `json:"report_only,omitempty"`
	WebhookFile                *WebhookFile              `json:"webhook_file,omitempty"`
	Employee                   EmployeePrompt            `json:"-"`
	ChatScene                  ChatScenePrompt           `json:"-"`
	TodoStarted                bool                      `json:"-"`
	WorkRole                   string                    `json:"work_role,omitempty"`
	WorkLocalToken             string                    `json:"work_local_token,omitempty"`
	WorkMCPToken               string                    `json:"work_mcp_token,omitempty"`
	WorkAssignmentID           string                    `json:"-"`
	WorkSourceAgentID          string                    `json:"-"`
	ConfirmationOnly           bool                      `json:"confirmation_only,omitempty"`
	CardBoundaryCorrection     bool                      `json:"-"`
	CardBoundaryMCPToken       string                    `json:"card_boundary_mcp_token,omitempty"`
	HumanTools                 bool                      `json:"-"`
	HumanToolsToken            string                    `json:"human_tools_token,omitempty"`
	HumanMCPToken              string                    `json:"human_mcp_token,omitempty"`
	GroupHistoryToken          string                    `json:"group_history_token,omitempty"`
	TaskSpaceHistoryToken      string                    `json:"task_space_history_token,omitempty"`
	CardEnabled                bool                      `json:"-"`
	SubSessions                bool                      `json:"sub_sessions,omitempty"`
	CardToken                  string                    `json:"task_card_token,omitempty"`
	CardContext                string                    `json:"task_card_context,omitempty"`
	TaskProgressToken          string                    `json:"task_progress_token,omitempty"`
	TriggerID                  string                    `json:"-"`
	TriggerVersion             int64                     `json:"-"`
	TriggerEventID             string                    `json:"-"`
	WebGroup                   bool                      `json:"-"`
	ChannelPrincipalID         *string                   `json:"-"`
	ChannelGeneration          int64                     `json:"-"`
	InputID                    string                    `json:"-"`
	CapabilityToken            string                    `json:"capability_token,omitempty"`
	Resources                  platform.RuntimeResources `json:"resources"`
	DelegationToken            string                    `json:"delegation_token,omitempty"`
	SessionID                  string                    `json:"session_id"`
	WorkspaceID                string                    `json:"workspace_id"`
	AgentID                    string                    `json:"agent_id"`
	ConversationID             string                    `json:"conversation_id,omitempty"`
	TaskSpaceID                string                    `json:"task_space_id,omitempty"`
	TaskID                     string                    `json:"task_id,omitempty"`
	Mode                       string                    `json:"mode"`
	Configuration              Configuration             `json:"configuration"`
	APIKey                     string                    `json:"api_key"`

	ChatDelegationCatalogToken string  `json:"chat_delegation_catalog_token,omitempty"`
	ChatHumanCatalogToken      string  `json:"chat_human_catalog_token,omitempty"`
	TaskDetailCardEnabled      bool    `json:"task_detail_card_enabled,omitempty"`
	ChatCatalogChannel         bool    `json:"chat_catalog_channel"`
	FixedChatCatalog           bool    `json:"fixed_chat_catalog,omitempty"`
	ChatCatalogTaskCards       bool    `json:"chat_catalog_task_cards,omitempty"`
	ChatCatalogPrivate         bool    `json:"-"`
	ChatCatalogGroup           bool    `json:"chat_catalog_group,omitempty"`
	ChatAdmissionKey           string  `json:"chat_admission_key,omitempty"`
	ChatPromptSections         bool    `json:"-"`
	ChatTurnInstruction        *string `json:"chat_turn_instruction,omitempty"`
}

func (c *HarnessConfig) ConfigureClientFeatures(cards, promptSections, subSessions bool) {
	c.ChatPromptSections = promptSections
	c.CardEnabled = c.CardEnabled && cards && (!c.ChatCatalogChannel || subSessions)
	c.SubSessions = c.CardEnabled && subSessions
	if !c.CardEnabled {
		c.CardContext = ""
	}
}

// EmployeeResourcesAllowed is evaluated from the trusted source of the active Input.
func (c HarnessConfig) EmployeeResourcesAllowed() bool {
	return c.Mode == "task" || (c.Mode == "chat" && c.ChatExecution && !c.ReportOnly && !c.ConfirmationOnly)
}

type WebhookFile struct {
	EventID string `json:"event_id"`
	SHA256  string `json:"sha256"`
	Body    []byte `json:"body"`
}
type EngineStore interface {
	RegisterEngine(context.Context, Engine) error
	HeartbeatEngine(context.Context, string, int64, bool) error
	Dispatch(context.Context) error
	Assignments(context.Context, string) ([]Assignment, error)
	HarnessConfig(context.Context, string, string, string, int64, string) (HarnessConfig, string, error)
	Release(context.Context, string, string, string, int64) error
	Sandboxes(context.Context, string) ([]Sandbox, error)
	SandboxState(context.Context, string, string, string) error
}

// Sandbox is a limited Runner configuration; it never contains model keys.
type Sandbox struct {
	ID                  string           `json:"sandbox_id"`
	WorkspaceID         string           `json:"workspace_id"`
	AgentID             string           `json:"agent_id"`
	ConversationID      string           `json:"conversation_id,omitempty"`
	TaskSpaceID         string           `json:"task_space_id,omitempty"`
	TaskID              string           `json:"task_id,omitempty"`
	SessionID           string           `json:"sandbox_session_id,omitempty"`
	LegacyTaskDirectory bool             `json:"legacy_task_directory,omitempty"`
	EngineID            string           `json:"engine_id"`
	Lifecycle           string           `json:"lifecycle"`
	State               string           `json:"state"`
	ReclaimAllowed      bool             `json:"reclaim_allowed"`
	ConfigToken         string           `json:"config_token,omitempty"`
	Sessions            []SandboxSession `json:"sessions"`
}
type SandboxSession struct {
	Chat           bool    `json:"chat,omitempty"`
	ChatTurnID     *string `json:"chat_turn_id,omitempty"`
	ConversationID string  `json:"conversation_id,omitempty"`
	TaskSpaceID    string  `json:"task_space_id,omitempty"`
	TaskID         string  `json:"task_id,omitempty"`
	SessionID      string  `json:"session_id"`
	AssignmentID   *string `json:"assignment_id"`
	Generation     int64   `json:"generation,string"`
	Lifecycle      string  `json:"lifecycle"`
	EngineID       *string `json:"engine_id"`
}

// GenerationScope binds a platform tool to its authorized turn and plugin version.
type GenerationScope struct {
	DelegationIdentity
	Input, Version string
}
