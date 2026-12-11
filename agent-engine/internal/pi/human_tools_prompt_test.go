package pi

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
)

func TestPiHumanToolsPassesFinishedRemindersWithoutTemplateOrScopeChanges(t *testing.T) {
	for _, mode := range []string{"chat", "task"} {
		t.Run(mode, func(t *testing.T) {
			context := harness.TurnContext{ChatClock: "root-clock", ChatTurnInstruction: "known exception"}
			cfg := Config{RuntimeDirectory: t.TempDir(), HumanToolsExtension: "fixture", HumanTools: HumanToolsConfig{
				Mode: mode, Input: "original-input", TurnContext: context, FixedChatCatalog: true,
			}}
			if err := cfg.PrepareHumanTools(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(cfg.humanToolsPath())
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Input       string     `json:"input"`
				Fixed       bool       `json:"fixed_chat_catalog"`
				Variants    *[4]string `json:"chat_reminder_variants"`
				OldTemplate string     `json:"chat_reminder_template"`
			}
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Input != "original-input" || !wire.Fixed || wire.OldTemplate != "" {
				t.Fatal("scope or template was projected incorrectly")
			}
			if mode == "chat" && (wire.Variants == nil || *wire.Variants != context.PiReminderVariants()) {
				t.Fatalf("chat variants missing or changed: %#v", wire.Variants)
			}
			if mode == "task" && wire.Variants != nil {
				t.Fatal("a task received chat-only reminder variants")
			}
		})
	}
}
