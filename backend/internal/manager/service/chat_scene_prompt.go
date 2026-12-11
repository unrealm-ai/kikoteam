package service

import (
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// ChatScenePrompt is presentation metadata about the conversation itself, not
// the active speaker or a source of routing or permissions.
type ChatScenePrompt struct {
	Kind string
	Name string
}

func (s ChatScenePrompt) instruction() string {
	if s.Kind != "group" && s.Kind != "private" {
		return ""
	}
	return prompts.Render("session/chat-scene", prompts.ChatScene{Group: s.Kind == "group", Name: strings.TrimSpace(s.Name)})
}
