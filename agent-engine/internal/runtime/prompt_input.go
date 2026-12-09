package runtime

import (
	"encoding/json"
	"strings"
	"time"
	_ "time/tzdata" // Keep platform IANA timezones available in minimal deployment images.

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Report source is already labelled by the platform. Preserve the input
// and any admitted history; the trusted report flag still controls tools.
func renderPromptInput(work repository.Work, cfg integration.HarnessConfig, input repository.Input) string {
	text := input.Text
	// New trigger tasks already put their full event and instruction in the
	// card. Suppress only an exact duplicate after input assembly, so supplements,
	// admitted history, separate attachments and edited requirements survive.
	if work.Mode == "task" && input.PrincipalType == "trigger" && input.Seq == 1 && work.TaskID != "" {
		var card struct {
			TaskID       string `json:"task_id"`
			Requirements string `json:"requirements"`
		}
		if json.Unmarshal([]byte(cfg.CardContext), &card) == nil && card.TaskID == work.TaskID &&
			card.Requirements != "" && text == "[系统消息]"+card.Requirements {
			text = ""
		}
	}
	if work.Mode == "chat" && cfg.ReportOnly {
		return text
	}
	if cfg.CardContext != "" {
		if cardBusinessSpace(cfg.CardContext) != "" {
			guidance := ""
			if cfg.TaskSpaceHistoryToken != "" {
				guidance = prompts.Text("input/task-card-trigger-history")
			}
			return prompts.Fill("input/task-card-trigger-context", map[string]string{"card_json": cfg.CardContext, "history_guidance": guidance, "user_input": text})
		}
		return prompts.Fill("input/task-card-context", map[string]string{"card_json": cfg.CardContext, "user_input": text})
	}
	return text
}

// trustedSceneInstruction selects only fixed, application-owned instructions.
// Root metadata comes from the admitted input; Text may contain a whole batch.
// Receipts, frozen answers, and card snapshots are never developer messages.
func trustedSceneInstruction(input repository.Input) string {
	switch {
	case input.CorrectionOnly:
		// Set only after the repository verifies a revision of the active request.
		return prompts.Text("turn/task-plan-only")
	case input.HumanRequestID != nil:
		return prompts.Text("turn/human-resume-provenance")
	case input.ProcessCompletion:
		return prompts.Text("turn/bash-completion-provenance")
	default:
		return ""
	}
}

// The chat adapters use the same source policy for current turn reminders. Only
// pass the platform clock and authorized configuration/availability messages.
func renderChatSystemReminder(clock, anomaly string) string {
	var blocks []string
	for _, block := range []string{clock, anomaly} {
		if block = strings.TrimSpace(block); block != "" {
			blocks = append(blocks, block)
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	return prompts.Fill("turn/chat-system-reminder", map[string]string{"content": strings.Join(blocks, "\n\n")})
}

// Only Manager's business card projection can advertise a Space. Do not use
// Work.TaskSpaceID: that also identifies internal handoff execution grouping.
func cardBusinessSpace(raw string) string {
	var card struct {
		Space string `json:"task_space_id"`
		Task  string `json:"task_id"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &card) != nil || card.Task == "" {
		return ""
	}
	return card.Space
}

// Snapshot once for this root input. Tool continuations share the same
// relative time anchor, and no user text or native history is modified.
func chatScheduleClock(work repository.Work, cfg integration.HarnessConfig, now time.Time) string {
	if work.Mode != "chat" || cfg.ReportOnly || cfg.ConfirmationOnly {
		return ""
	}
	zone := cfg.ScheduleTimezone
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		zone = "Asia/Shanghai" // Compatibility with a backend that has not been upgraded.
		loc = time.FixedZone(zone, 8*60*60)
	}
	return prompts.Fill("turn/chat-clock", map[string]string{"current_time": now.In(loc).Format("2006-01-02T15:04Z07:00"), "schedule_timezone": zone})
}
