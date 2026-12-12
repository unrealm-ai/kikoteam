// Package environment defines the private Environment contract shared by
// Backend, Agent Engine and Runner.
package environment

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	Process     = "process"
	Podman      = "podman"
	LossTimeout = 15 * time.Second
)

// Descriptor identifies the logical environment and its current physical instance.
// LegacyID carries the same UUID for clients using the old protocol.
type Descriptor struct {
	ID         string `json:"environment_id"`
	LegacyID   string `json:"sandbox_id,omitempty"`
	Mode       string `json:"sandbox_mode"`
	Generation int64  `json:"instance_generation,string"`
	ProviderID string `json:"provider_instance_id,omitempty"`

	Restore             bool      `json:"restore_workspace,omitempty"`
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
	return d.State == "stopped" || d.Mode == Podman && d.State == "unknown"
}

func (d *Descriptor) UnmarshalJSON(data []byte) error {
	type fields Descriptor
	var in fields
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	id, err := ResolveID(in.ID, in.LegacyID)
	if err != nil {
		return err
	}
	in.ID = id
	if in.Mode == "" {
		in.Mode = Process
	}
	*d = Descriptor(in)
	return nil
}

// ResolveID accepts the original protocol spelling during a rolling upgrade.
func ResolveID(id, legacy string) (string, error) {
	if id == "" {
		return legacy, nil
	}
	if legacy != "" && id != legacy {
		return "", errors.New("conflicting environment identifiers")
	}
	return id, nil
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
