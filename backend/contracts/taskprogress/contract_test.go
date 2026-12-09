package taskprogress

import (
	"encoding/json"
	"strings"
	"testing"

	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

func TestProgressToolDocumentsVersionAndPendingConfirmation(t *testing.T) {
	var tool struct {
		Description string `json:"description"`
		InputSchema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		} `json:"inputSchema"`
	}
	spec, err := toolcontract.Load("task_card_update_progress", false)
	if err != nil {
		t.Fatal(err)
	}
	tool.Description = spec.Description
	if err := json.Unmarshal(spec.InputSchema, &tool.InputSchema); err != nil {
		t.Fatal(err)
	}
	check := func(got string, phrases ...string) {
		t.Helper()
		for _, phrase := range phrases {
			if !strings.Contains(got, phrase) {
				t.Errorf("missing %q in %q", phrase, got)
			}
		}
	}
	check(tool.Description, "待确认时只能追加事实进展", "不阻塞其他有权限的工作")
	check(tool.InputSchema.Properties["task_id"].Description, "主对话办任务时明确填")
	check(tool.InputSchema.Properties["base_plan_version"].Description, "最近成功的更新回执里的 plan_version", "没有计划时才填字符串 0")
	check(tool.InputSchema.Properties["steps"].Description, "调整后的完整步骤", "待确认时必须省略", "省略保留已有步骤")
}
