package runtime

import (
	"encoding/json"
	"time"
	_ "time/tzdata" // Keep platform IANA timezones available in minimal deployment images.

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

var taskResultReminder = prompts.Text("input/report-legacy")

// Keep the report's source marker in native history without retaining
// per-turn operating instructions in historical user messages.
var taskResultSourceReminder = prompts.Text("input/report-marker")

// Only the started root input's trusted configuration can add a fresh reminder.
// The body remains unchanged, and native history is reopened without re-rendering it.
func renderPromptInput(work repository.Work, cfg integration.HarnessConfig, text string) string {
	if work.Mode == "chat" && cfg.ReportOnly {
		reminder := taskResultReminder // Old Manager did not send scoped report policy.
		if cfg.ChatTurnInstruction != nil {
			reminder = taskResultSourceReminder
		}
		return reminder + "\n\n" + text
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
	if work.Mode != "chat" || cfg.ReportOnly || cfg.DelegationToken == "" {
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
