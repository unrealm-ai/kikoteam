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
// Employee fields share the chat identity heading; tasks have a separate heading.
// Chat defaults to creating a card before work and keeps simple answers and one lookup direct.
func TestHarnessPromptMigrationBaseline(t *testing.T) {
	cases := []struct {
		name string
		set  func(*HarnessConfig)
		want string
	}{
		{"chat private", func(c *HarnessConfig) { c.ChatCatalogPrivate = true }, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"chat channel group", func(c *HarnessConfig) { c.ChatCatalogGroup = true }, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"chat web group", func(c *HarnessConfig) { c.WebGroup = true }, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"chat report web", func(c *HarnessConfig) { c.ReportOnly = true }, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"chat report channel", func(c *HarnessConfig) {
			c.ReportOnly = true
			c.ChatCatalogChannel = true
			c.TaskDetailCardEnabled = true
		}, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"chat confirmation only", func(c *HarnessConfig) { c.ConfirmationOnly = true }, "d4b810580203ac0bd4a03dbdb3ac646c8f9ee126cd7117ae650c78cf55928d85"},
		{"chat legacy", func(c *HarnessConfig) { c.ChatPromptSections = false }, "5ac681ed70b1425771eef70b304282499f9bcb8851cb21fa7199ff2cfd0eae35"},
		{"task", func(c *HarnessConfig) { c.Mode = "task" }, "f4a91a89c4a4beaace343581c00f6b014e3be73faf5cfa3ee245b8d0345e3546"},
		{"task todo", func(c *HarnessConfig) { c.Mode = "task"; c.TodoStarted = true }, "c0e2381a1a9d89c9abcf3d85cfacf7109d197c8924b2bb631a0f8673693694b4"},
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
