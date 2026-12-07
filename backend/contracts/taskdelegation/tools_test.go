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
	const noRecap = "这是给执行者的需求交接，不是对话总结或摘要。"
	full := []string{"不重不漏", "用户明确要求什么、禁止什么", "用户最近确认的决定", "舍弃被替代或拒绝的方案", "保留未改要求", "无固定栏目", "不要编造要求、验收标准或授权", "从会话解析指代", "原文证据", "逐字引用相关用户原话", "无须单独分栏", "助手的话、转述和推断不是原文证据"}
	incremental := []string{"新增、替换、撤销", "受影响的既有要求", "保留未改的要求", "执行者自行", "目标任务或被修改的要求不明确时先澄清", "原文证据", "逐字引用相关用户原话", "无须单独分栏"}
	for _, tc := range []struct {
		name, field string
		required    []string
		style       []string
		phrases     []string
	}{
		{"create_session", "user_requirements", []string{"user_requirements"}, full, []string{noRecap, "执行者自行"}},
		{"task_card_schedule_create", "instruction", []string{"instruction", "schedule"}, full, []string{"时间放在 schedule", "向原会话回传的提醒内容"}},
		{"task_card_todo_create", "instruction", []string{"instruction"}, full, []string{"业务截止时间", "等明确启动"}},
		{"supplement_task", "user_requirements", []string{"task_id"}, incremental, []string{noRecap}},
		{"task_card_todo_update", "instruction", []string{"task_id", "expected_version"}, nil, []string{"更新后的完整说明", "整体替换", "删除已撤回", "保留其他要求", "仅追加附件时省略", "原文证据"}},
		{"task_card_schedule_update", "instruction", []string{"schedule_id"}, full, []string{"保留未变更的要求", "全量替换未来执行的已保存说明", "业务内容不变时省略"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := tc.name
			if !strings.HasPrefix(name, "task_card_") {
				name = "task_delegation_" + name
			}
			s := byName[name]
			if !slices.Equal(s.Required, tc.required) {
				t.Fatalf("required fields = %v, want %v", s.Required, tc.required)
			}
			d := s.Properties[tc.field].Description
			if tc.field == "user_requirements" {
				if _, ok := s.Properties["instruction"]; ok {
					t.Fatal("legacy field must not be listed to the model")
				}
			}
			if tc.field == "user_requirements" && strings.Contains(d, "执行假设") {
				t.Fatal("delegation must leave unagreed execution choices to the task agent")
			}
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
