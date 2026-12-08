package service

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// Fingerprints lock the rendered prompt templates against accidental drift.
// Originally captured before moving the copy out of Go (241686e); updated after
// removing over-conservative confirmation/approval clauses and adding explicit
// non-blocking billing guidance in the chat and task policies.
// Chat baselines also keep todo and schedule requirements separate from model plans and progress.
// The chat catalogue now exposes tools directly; its old tool-search line was removed.
// Ordinary chat consolidates overlapping file, task and planning guidance without changing scene gates.
// Chat and report share stable guidance; the ordinary per-turn overlay is empty.
// Native intermediate chat replies add one instruction not to repeat already sent text.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "a690db94b9f7953c06bf1a02b65be5662c06568670d627fad4651d2aa9c15547"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "fd68e1a89e046e185b2b0f5c5ded7945b015caf13a54b5d2ad2e5a34ddefce15"},
		{"task", func(c *HarnessConfig) { c.Mode = "task" }, "d5dddcb2f40476d56db8b003569fedc398eaefc29cdf471d81b46e712461ef33"},
		{"task todo", func(c *HarnessConfig) { c.Mode = "task"; c.TodoStarted = true }, "9a75184ed1b101f7dba9cabfef61eec16babaee92dc4212a35a1150ac2f554b4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := HarnessConfig{Mode: "chat", ChatPromptSections: true, DelegationToken: "fixture", HumanMCPToken: "fixture", ChatExecution: true,
				Employee: EmployeePrompt{Name: "测试员工", Role: "整理材料\n复核", Instruction: "保持原文 {{.Role}}"},
			}
			cfg.Configuration.Instruction = "任务岗位规范\n不外发"
			tc.set(&cfg)
			ApplyHarnessPrompt(&cfg)
			data := cfg.Configuration.Instruction + "\x00"
			if cfg.ChatTurnInstruction != nil {
				data += *cfg.ChatTurnInstruction
			}
			got := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
			if got != tc.want {
				t.Errorf("baseline = %s", got)
			}
		})
	}
}

func TestChatKeepsToolOperationsInCatalogAndTaskDeliveryUsesPublishedTool(t *testing.T) {
	for _, mode := range []string{"chat", "task"} {
		cfg := HarnessConfig{Mode: mode, CardToken: "fixture", SubSessions: true, ChatCatalogTaskCards: true,
			ChatPromptSections: true, DelegationToken: "fixture", ChatExecution: true}
		ApplyHarnessPrompt(&cfg)
		prompt := cfg.Configuration.Instruction
		if cfg.ChatTurnInstruction != nil {
			prompt += *cfg.ChatTurnInstruction
		}
		if mode == "task" && !strings.Contains(prompt, "task_card_submit_result") {
			t.Errorf("%s does not guide the model to the registered result tool", mode)
		}
		if mode == "task" {
			if !strings.Contains(prompt, "以注入的当前任务卡快照为准") {
				t.Fatal("task must use the injected card snapshot as the requirements source")
			}
			for _, detail := range []string{"plan_version", "file_materialize", "request_key", "generate_video"} {
				if strings.Contains(prompt, detail) {
					t.Errorf("task prompt repeats tool-level guidance %s", detail)
				}
			}
		}
		if mode == "chat" && (strings.Contains(prompt, "task_card_submit_result") || strings.Contains(prompt, "task_card_start_sub_session")) {
			t.Fatal("tool call details must be in the catalog")
		}
		for _, old := range []string{"submit_task_result", "finish_task(", "work_item_get_current", "work_item_amend_requirements", "task_delegation_get_session"} {
			if strings.Contains(prompt, old) {
				t.Errorf("%s still advertises %s", mode, old)
			}
		}
	}
}
