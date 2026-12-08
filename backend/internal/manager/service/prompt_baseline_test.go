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
// Ordinary chat consolidates overlapping file, task and planning guidance without changing scene gates.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "43e035909401ff86a376751c18e28db6f6a60c81e449615c5e2041060316f2f6"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "c72a694b170ee95f534c8c4c650afed3787c2ca083450abadd50de54974c686c"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "b5f2b4f2bfb0cdd396710a40c6065e41263603718f67ceb375d270ce23841113"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "d4d0da74694ae39884d3a79f6f98432822e20da93116454373e778365ddc660f"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "3ba3403e3ae24ef5f47ae19fb1cbcd9fabd69222e7c92ed5e68dd38fc87eb99c"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "0da13218b26e269bba034148c3798d77d7e10a4c0e445f5bebe0923b98e2ac6b"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "87fc8afc666d34518a958368810c9b763cfe15b1add7983daad01c363f8c52eb"},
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
