package runner

import (
	"errors"
	"path/filepath"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// The owner selects the persistent project shared by this Environment's Sessions.
func (s scope) validOwner() bool {
	if s.TaskSpaceID != "" {
		return s.ConversationID == "" && validID(s.TaskSpaceID) && validID(s.TaskID) && (validID(s.SessionID) || (s.LegacyTaskDirectory && s.Lifecycle == "archived" && s.SessionID == ""))
	}
	return validID(s.ConversationID) && s.TaskID == "" && s.SessionID == "" && !s.LegacyTaskDirectory
}
func (s scope) sameOwner(other scope) bool {
	return s.ID == other.ID && s.WorkspaceID == other.WorkspaceID && s.AgentID == other.AgentID && s.EngineID == other.EngineID && s.ConversationID == other.ConversationID && s.TaskSpaceID == other.TaskSpaceID && s.TaskID == other.TaskID && s.SessionID == other.SessionID && s.LegacyTaskDirectory == other.LegacyTaskDirectory
}
func (s scope) directory(root string) (string, error) {
	if !filepath.IsAbs(root) || !validID(s.WorkspaceID) || !validID(s.AgentID) || !s.validOwner() {
		return "", errors.New("invalid sandbox directory owner")
	}
	return environment.ProjectDir(root, s.WorkspaceID, s.ConversationID, s.TaskID, s.SessionID, s.LegacyTaskDirectory), nil
}
func (s scope) validateSessions() error {
	seen := map[string]bool{}
	for _, session := range s.Sessions {
		if !validID(session.SessionID) || seen[session.SessionID] {
			return errors.New("invalid or duplicated sandbox session")
		}
		seen[session.SessionID] = true
		if s.TaskSpaceID != "" && (session.SessionID != s.SessionID || session.TaskID != s.TaskID || session.TaskSpaceID != s.TaskSpaceID || session.ConversationID != "") {
			return errors.New("sandbox task/session owner mismatch")
		}
		if s.TaskSpaceID == "" && (session.TaskSpaceID != "" || session.ConversationID != "" && session.ConversationID != s.ConversationID) {
			return errors.New("sandbox conversation/session owner mismatch")
		}
	}
	return nil
}
