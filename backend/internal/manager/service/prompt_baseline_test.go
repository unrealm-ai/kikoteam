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
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "7fdad3f856fded1f9c3be819adfe1a2fb43a45299a6b1b07f6f325c82db1b631"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "e9b4f013fedb10fdace1380c9f7209ef574da52b9f04949c3c1dda17a138e864"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "549bb830ab9ab6a964c9b4d9f39da5b44ea846d44ff370bace31b17f36380212"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "d4d0da74694ae39884d3a79f6f98432822e20da93116454373e778365ddc660f"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "4087258284cabd4c32c0dd98dd96cf5bd603eb9c8eb27de047f9aab4acaeffc5"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "0da13218b26e269bba034148c3798d77d7e10a4c0e445f5bebe0923b98e2ac6b"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "6617759860c78b4f8f1c63d0351c339c4a316e62394f1c8217f132f56e4365aa"},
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
