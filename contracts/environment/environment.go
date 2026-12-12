// Package environment defines the private Environment contract shared by
// Backend, Agent Engine and Runner.
package environment

import "time"

const (
	Process     = "process"
	Podman      = "podman"
	LossTimeout = 15 * time.Second
)

// Descriptor identifies the logical environment and its current physical instance.
type Descriptor struct {
	ID         string `json:"environment_id"`
	Mode       string `json:"sandbox_mode"`
	Generation int64  `json:"instance_generation,string"`
	ProviderID string `json:"provider_instance_id,omitempty"`

	WorkspaceID         string    `json:"workspace_id"`
	AgentID             string    `json:"agent_id"`
	ConversationID      string    `json:"conversation_id,omitempty"`
	TaskSpaceID         string    `json:"task_space_id,omitempty"`
	TaskID              string    `json:"task_id,omitempty"`
	SessionID           string    `json:"sandbox_session_id,omitempty"`
	LegacyTaskDirectory bool      `json:"legacy_task_directory,omitempty"`
	EngineID            string    `json:"engine_id"`
	Lifecycle           string    `json:"lifecycle"`
	State               string    `json:"state"`
	ReclaimAllowed      bool      `json:"reclaim_allowed"`
	ConfigToken         string    `json:"config_token,omitempty"`
	Sessions            []Session `json:"sessions"`
}

// Released generations no longer grant Runner configuration or execution.
func (d Descriptor) Released() bool {
	return d.State == "stopped" || (d.Mode == Podman && d.State == "unknown")
}

type Report struct {
	EngineID   string `json:"engine_id"`
	State      string `json:"state"`
	Generation int64  `json:"instance_generation,string,omitempty"`
	ProviderID string `json:"provider_instance_id,omitempty"`
}

type Session struct {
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
