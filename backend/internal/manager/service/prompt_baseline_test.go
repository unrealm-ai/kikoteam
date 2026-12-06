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
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "b5a6b3417d1eeb44e5cd56804737a65cfb56865846ccdbda70ad8827a37da24d"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "3144ca6c3e506d9879996e3585f49dd05b9366b46611a360b2b65a70aa75cccb"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "6201696843286d45bf78ad108de3a894995f4865fed79e19bac5c8631723f4af"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "425a841252acba4f242c97c5686c8d7b1a7272576a03da1369c08533efc3187b"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "9d31ddbab11581a1fa6e4d2375255c8fe0cc277c609a2b51e3f08d375ed04b07"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "0da13218b26e269bba034148c3798d77d7e10a4c0e445f5bebe0923b98e2ac6b"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "98e2fcb382c9161af4d94aae898e14732e6164190dcaf7bedc3d6676d32742b0"},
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
