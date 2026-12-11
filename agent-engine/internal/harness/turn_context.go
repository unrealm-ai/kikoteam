package harness

import (
	"strings"
	"unicode"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// TurnContext is kept out of user messages and the harness startup signature.
type TurnContext struct {
	ChatTurnInstruction string
	ChatClock           string
}

// Reminder runs the shared platform renderer. Optional tool availability is
// determined by the adapter before the first provider request.
func (c TurnContext) Reminder(relayUnavailable, assistantUnavailable bool) string {
	return c.reminder(relayUnavailable, assistantUnavailable, unicode.IsSpace)
}

func (c TurnContext) reminder(relayUnavailable, assistantUnavailable bool, trimSpace func(rune) bool) string {
	instruction := strings.TrimFunc(c.ChatTurnInstruction, trimSpace)
	if (relayUnavailable || assistantUnavailable) && instruction != "" {
		// Preserve the original trailing bytes when a notice follows the
		// instruction within the same block.
		instruction = strings.TrimLeftFunc(c.ChatTurnInstruction, trimSpace)
	}
	return prompts.Render("turn/chat-system-reminder", prompts.ChatReminder{
		Clock: strings.TrimFunc(c.ChatClock, trimSpace), Instruction: instruction,
		RelayUnavailable: relayUnavailable, AssistantUnavailable: assistantUnavailable,
	})
}

// PiReminderVariants supplies finished strings for the two states only Pi can
// observe during tool discovery. Index bits: 1 = relay, 2 = assistant.
func (c TurnContext) PiReminderVariants() [4]string {
	// Preserve the Pi extension's former String.trim semantics; the native
	// CX path has always used Go whitespace.
	space := func(r rune) bool { return r == '\uFEFF' || r != '\u0085' && unicode.IsSpace(r) }
	return [4]string{c.reminder(false, false, space), c.reminder(true, false, space), c.reminder(false, true, space), c.reminder(true, true, space)}
}
