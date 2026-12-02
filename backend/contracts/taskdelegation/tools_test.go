package taskdelegation

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestTaskBriefDescriptionsPreserveFullAndIncrementalContracts(t *testing.T) {
	type schema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	var catalog []struct {
		Name        string `json:"name"`
		InputSchema schema `json:"inputSchema"`
	}
	if err := json.Unmarshal(Tools, &catalog); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]schema, len(catalog))
	for _, tool := range catalog {
		byName[tool.Name] = tool.InputSchema
	}
	full := []string{"不重不漏", "用户明确要求什么、禁止什么", "用户最近确认的决定", "舍弃被替代或拒绝的方案", "保留未改要求", "无固定栏目", "不要编造要求、验收标准或授权", "从会话解析指代", "执行假设", "原文证据", "逐字引用相关用户原话", "无须单独分栏", "助手的话、转述和推断不是原文证据"}
	incremental := []string{"新增、替换、撤销", "受影响的既有要求", "保留未改的要求", "执行假设", "目标任务或被修改的要求不明确时先澄清", "原文证据", "逐字引用相关用户原话", "无须单独分栏"}
	for _, name := range []string{"create_todo", "create_scheduled_task", "update_scheduled_task"} {
		if !strings.HasPrefix(byName["task_delegation_"+name].Properties["instruction"].Description, byName["task_delegation_create_session"].Properties["instruction"].Description) {
			t.Errorf("%s must share the ordinary full-brief guidance", name)
		}
	}
	if !strings.HasPrefix(byName["task_delegation_supplement_todo"].Properties["instruction"].Description, byName["task_delegation_supplement_task"].Properties["instruction"].Description) {
		t.Error("todo supplements must share the ordinary incremental guidance")
	}
	for _, tc := range []struct {
		name, field string
		required    []string
		style       []string
		phrases     []string
	}{
		{"create_session", "instruction", []string{"instruction"}, full, nil},
		{"create_scheduled_task", "instruction", []string{"instruction", "schedule"}, full, []string{"时间放在 schedule", "向原会话回传的提醒内容"}},
		{"create_todo", "instruction", []string{"instruction"}, full, []string{"业务截止时间", "等明确启动"}},
		{"supplement_task", "instruction", []string{"task_id"}, incremental, nil},
		{"supplement_todo", "instruction", []string{"task_id", "instruction", "expected_version"}, incremental, []string{"把本次变更追加", "不要重发或改写", "不会启动待办", "原文证据"}},
		{"update_scheduled_task", "instruction", []string{"schedule_id"}, full, []string{"保留未变更的要求", "全量替换未来执行的已保存说明", "业务内容不变时省略"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := byName["task_delegation_"+tc.name]
			if !slices.Equal(s.Required, tc.required) {
				t.Fatalf("required fields = %v, want %v", s.Required, tc.required)
			}
			d := s.Properties[tc.field].Description
			if strings.Contains(d, "必须包含目标、准确对象和范围") || strings.Contains(d, "必须包含交付物和完成标准") {
				t.Fatal("task descriptions must not require a checklist of sections")
			}
			if _, ok := s.Properties["text"]; tc.name == "supplement_task" && ok {
				t.Fatal("ordinary supplement must not expose the old text field")
			}
			for _, phrase := range slices.Concat(tc.style, tc.phrases) {
				if !strings.Contains(d, phrase) {
					t.Errorf("missing guidance %q in %q", phrase, d)
				}
			}
		})
	}
}
