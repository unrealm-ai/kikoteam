package service

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// These fingerprints were captured before moving the copy out of Go (241686e).
// Review fixture changes explicitly when future edits intentionally change the text.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "3935c878eceb68b0baf99e7b68ab26de67186c44758956b5b3c232f7c431c331"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "7f34c630c4a8df4e7804af2f8831be61b75ce0e3a544476d36b14e52f8f02cf3"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "8441b818e515e34ed04963f232aa0c6ac28c4f89406b7786a1349a6c08806d40"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "a460fd9718a986ea13144bda7332da585bbb111ef50c24396829550d6eb30f91"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "9f4aaf59d5aae5568f628d94975aa475a15eb47cd342b3424e02c661fb1483cd"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "2d79d99b2b0b9c72ce1aa4cf945b519a58f2e20a80f808791578fc71dacf4ee2"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "e392ee1a8dd9a56a839695652bb7883b83dd75951058888a941d646c87a2b18d"},
		{"task", func(c *HarnessConfig) { c.Mode = "task" }, "126c498c0ea2fe0bde562002e5a1ee2edbdeb8b6d3d5182673ad032d04e83878"},
		{"task todo", func(c *HarnessConfig) { c.Mode = "task"; c.TodoStarted = true }, "c5eb0c1453ae1780e92d1ad133e2ef2300da780e28cef9beb92dcafe68015224"},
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
