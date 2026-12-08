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
// non-blocking billing guidance in chat-base, chat-delegation, and task-base.
// Chat baselines also keep todo and schedule requirements separate from model plans and progress.
// The chat catalogue now exposes tools directly; its old tool-search line was removed.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "9d725cffac6c8d7189a0ec94fee43a32d7f6438415622e346a4c454a7737638c"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "1d82d424d83da3018675d0505333a2d373ef5b31075a0b87069ac975b683928b"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "773f62f59fd1f75c4b800a57c04a147267b98725f865ca58ef3e2ec67c4a0802"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "d4d0da74694ae39884d3a79f6f98432822e20da93116454373e778365ddc660f"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "4087258284cabd4c32c0dd98dd96cf5bd603eb9c8eb27de047f9aab4acaeffc5"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "0da13218b26e269bba034148c3798d77d7e10a4c0e445f5bebe0923b98e2ac6b"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "c16390e80668c7554d2c26332a40e4b828e1e10e0e4927a0c6641b4540784658"},
		{"task", func(c *HarnessConfig) { c.Mode = "task" }, "9a8ae0ef26069c7597dc7eccf5646071489ec821a57caf0d3237820b9233dce0"},
		{"task todo", func(c *HarnessConfig) { c.Mode = "task"; c.TodoStarted = true }, "b035d89974874a1aa32d7be884c311bff537d00f84b38d0f16b0fefa06959ebc"},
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

func TestCurrentTaskCardPromptsUsePublishedToolsOnly(t *testing.T) {
	for _, mode := range []string{"chat", "task"} {
		cfg := HarnessConfig{Mode: mode, CardToken: "fixture", SubSessions: true, ChatCatalogTaskCards: true,
			ChatPromptSections: true, DelegationToken: "fixture", ChatExecution: true}
		ApplyHarnessPrompt(&cfg)
		prompt := cfg.Configuration.Instruction
		if cfg.ChatTurnInstruction != nil {
			prompt += *cfg.ChatTurnInstruction
		}
		if !strings.Contains(prompt, "task_card_submit_result(task_id, result)") {
			t.Errorf("%s does not guide the model to the registered result tool", mode)
		}
		for _, old := range []string{"submit_task_result", "finish_task(", "work_item_get_current", "work_item_amend_requirements", "task_delegation_get_session"} {
			if strings.Contains(prompt, old) {
				t.Errorf("%s still advertises %s", mode, old)
			}
		}
	}
}
