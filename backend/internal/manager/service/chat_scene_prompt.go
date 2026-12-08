package service

import (
	"strconv"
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
	var template string
	switch s.Kind {
	case "private":
		template = "session/chat-scene-private"
	case "group":
		template = "session/chat-scene-group"
	default:
		return ""
	}
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return prompts.Text(template + "-unnamed")
	}
	return prompts.Fill(template, map[string]string{"chat_name": strconv.Quote(name)})
}
