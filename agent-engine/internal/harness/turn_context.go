package harness

import "github.com/unrealm-ai/kikoteam/contracts/prompts"

// TurnContext is rendered platform guidance, kept out of user messages and the
// harness's startup signature. Adapters select a notice only on its event.
type TurnContext struct {
	ChatReminderTemplate string `json:"chat_reminder_template,omitempty"`
	ChatTurnInstruction  string `json:"chat_turn_instruction,omitempty"`
	ChatClock            string `json:"chat_clock,omitempty"`
	RelayUnavailable     string `json:"relay_unavailable_notice,omitempty"`
	AssistantUnavailable string `json:"assistant_unavailable_notice,omitempty"`
}

func ChatContext(instruction string) TurnContext {
	return TurnContext{
		ChatReminderTemplate: prompts.Fill("turn/chat-system-reminder", map[string]string{"content": "{{content}}"}),
		ChatTurnInstruction:  instruction,
		RelayUnavailable:     prompts.Text("turn/chat-relay-unavailable"),
		AssistantUnavailable: prompts.Text("turn/chat-assistant-unavailable"),
	}
}
