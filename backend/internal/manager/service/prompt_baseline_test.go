package service

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// Fingerprints lock the rendered prompt templates against accidental drift.
// Originally captured before moving the copy out of Go (241686e); updated after
// removing over-conservative confirmation/approval clauses and adding explicit
// non-blocking billing guidance in chat-base, chat-delegation, and task-base.
// Chat baselines also keep todo and schedule requirements separate from model plans and progress.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "767b469c4f827ae92d03b182bdba23b245620570b141f9b5f39c00f8533665de"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "ef9673361f58fd9796127014fa58bb97927789b3207794dc497933ea21dce21e"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "67c8d8d8b3d6baaec287e99aa01f5fcab1a3ee88e23ef5ea09ffcd386fcc7e42"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "d4d0da74694ae39884d3a79f6f98432822e20da93116454373e778365ddc660f"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "4087258284cabd4c32c0dd98dd96cf5bd603eb9c8eb27de047f9aab4acaeffc5"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "0da13218b26e269bba034148c3798d77d7e10a4c0e445f5bebe0923b98e2ac6b"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "498a54b4ad51196a560eacc008c9bd31b77301cbd163cd2b8285b136c3865a65"},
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
