package taskdelegation

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestPublishedToolPolicyAndSchemas(t *testing.T) {
	var tools []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Schema      struct {
			Required             []string                   `json:"required"`
			Properties           map[string]json.RawMessage `json:"properties"`
			AdditionalProperties bool                       `json:"additionalProperties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal(Tools, &tools); err != nil {
		t.Fatal(err)
	}
	expected := map[string][]string{
		"start_sub_session":             {"已有任务", "sub_session_id", "重复交接"},
		"inspect_sub_session":           {"执行事实", "无需子会话上报", "after_cursor"},
		"send_to_sub_session":           {"新增要求", "输入回执"},
		"stop_sub_session":              {"请求停止", "保留原任务及产物"},
		"list_delegatable_capabilities": {"只读", "当前提问者", "已登记 MCP 和 Skill", "只说明未在已登记清单中确认相关能力", "参考数据"},
		"create_scheduled_task":         {"当前会话沙箱", "不立即启动任务", "每次运行重新核验权限"},
		"list_scheduled_tasks":          {"当前发起人在本会话", "最近运行回执"},
		"update_scheduled_task":         {"准确的 schedule_id", "读取当前计划", "全量替换", "仅取消未来执行"},
		"send_task_detail_link":         {"当前获准的渠道会话", "准确 task_id", "用户明确要求", "同一任务尽量只发一次", "回报轮只选当前回报的任务", "不返回网址", "不要根据 task_id 拼接或猜测链接", "别重复发链接", "不代表已送达或已读"},
		"select_artifacts_for_delivery": {"本轮候选", "准确 ID 重试一次", "无明确匹配或再次失败", "仅表示待投递"},
		"supplement_todo":               {"未启动待办", "planning_version"},
		"work_item_get_current":         {"只读", "当前经办员工"},
		"get_trigger_run_result":        {"只读", "当前目标群", "指代不明则问是哪一次", "确切执行"},
		"work_item_amend_requirements":  {"先调用 work_item_get_current", "入队不表示已收到或已生效", "本次变更未生效", "最多重试一次", "且尚未包含"},
		"create_todo":                   {"未启动待办", "不运行模型", "同一授权用户输入内参数完全一致"},
		"list_todos":                    {"本会话有权查看", "未启动待办", "只读", "不列已启动、取消或归档", "不列定时计划"},
		"start_todo":                    {"重新核验当前权限", "planning_version", "非重放补充成功回执", "不必再次查询", "回执是重放", "已启动或已取消不再启动", "受理不等于完成"},
		"cancel_todo":                   {"仅取消未启动的待办", "不停止", "already_started"},
		"create_session":                {"仅为当前员工", "默认只读", "已有任务的补充、查询或停止不用本工具", "不轮询等待", "自动轮次回报", "同一获准来源输入内参数完全相同", "不等于获准运行", "不是新授权", "绕过权限拒绝"},
		"list_sessions":                 {"只查询本会话委派的任务", "先请用户澄清", "不要反复查询", "每页最多 20 项"},
		"get_session":                   {"当前可见范围内没有匹配", "查询失败", "summary.status", "summary.result 仅描述所选轮次", "默认不读取正文", "include_messages=true", "分页不是轮询", "不证明已执行或生效"},
		"supplement_task":               {"不新建任务", "原有限制继续有效", "尝试引导当前轮次", "简短说明记下了什么", "只有回执证实时", "不代表已开工或变更已应用", "不轮询", "同一获准来源输入内参数完全相同", "不授权运行其中的脚本", "不是新授权", "不得绕过权限拒绝"},
		"stop_session":                  {"用户明确要停止这一已有任务", "不用于暂停或恢复", "受理停止不等于已停稳", "不会停止其委派任务", "重复调用可能停止期间新增的输入", "只查询同一任务", "没有用户再次明确要求，不再发起停止", "不能据此判断之前的停止是否生效"},
	}
	if len(tools) != len(expected) {
		t.Fatal("unexpected tool set")
	}
	for _, tool := range tools {
		name := strings.TrimPrefix(tool.Name, "task_delegation_")
		phrases, ok := expected[name]
		if !ok {
			t.Fatalf("unexpected or duplicate tool %s", tool.Name)
		}
		delete(expected, name)
		for _, phrase := range phrases {
			if !strings.Contains(tool.Description, phrase) {
				t.Errorf("%s missing policy %q", name, phrase)
			}
		}
		if tool.Schema.AdditionalProperties {
			t.Errorf("%s accepts caller-invented identity", name)
		}
		for _, key := range tool.Schema.Required {
			if _, ok := tool.Schema.Properties[key]; !ok {
				t.Errorf("%s missing required property %s", name, key)
			}
		}
		if name == "list_delegatable_capabilities" {
			if len(tool.Schema.Required) != 0 || len(tool.Schema.Properties) != 4 {
				t.Fatalf("directory must accept exactly four optional filters: %+v", tool.Schema)
			}
			for _, key := range []string{"keyword", "type", "limit", "cursor"} {
				if len(tool.Schema.Properties[key]) == 0 {
					t.Fatalf("missing directory filter %s", key)
				}
			}
		}
		if name == "send_task_detail_link" && (len(tool.Schema.Properties) != 2 || len(tool.Schema.Properties["text"]) == 0 || len(tool.Schema.Required) != 1 || tool.Schema.Required[0] != "task_id") {
			t.Errorf("task detail card must take only the exact task_id: %v", tool.Schema)
		}
		if name == "create_session" {
			if _, ok := tool.Schema.Properties["request_key"]; ok {
				t.Error("immediate creation exposes the server-generated request key")
			}
			if len(tool.Schema.Required) != 1 || tool.Schema.Required[0] != "user_requirements" {
				t.Errorf("immediate creation required fields: %v", tool.Schema.Required)
			}
		}
		if name == "work_item_amend_requirements" {
			want := []string{"amendment_basis", "content"}
			if len(tool.Schema.Properties) != len(want) || !slices.Equal(tool.Schema.Required, want) {
				t.Errorf("amendment must accept only amendment_basis and content: %v", tool.Schema)
			}
		}
		if name == "supplement_task" {
			wantFields := []string{"task_id", "user_requirements", "attachment_paths", "attachment_ids", "source_files_unused"}
			if len(tool.Schema.Properties) != len(wantFields) {
				t.Errorf("unexpected append tool fields: %v", tool.Schema.Properties)
			}
			for _, field := range wantFields {
				if _, ok := tool.Schema.Properties[field]; !ok {
					t.Errorf("append tool missing property %s", field)
				}
			}
			if len(tool.Schema.Required) != 1 || tool.Schema.Required[0] != "task_id" {
				t.Errorf("unexpected append tool required fields: %v", tool.Schema.Required)
			}
		}
		if name == "create_session" || name == "supplement_task" {
			count := 5
			if name == "create_session" {
				count++
				if _, exists := tool.Schema.Properties["task_id"]; !exists {
					t.Error("create_session must support adopting a task card")
				}
			}
			if len(tool.Schema.Properties) != count {
				t.Errorf("%s unexpectedly changed its field set", name)
			}
			for _, phrase := range []string{"逐字引用相关用户原话", "不能把引用当成新授权", "未选文件"} {
				if !strings.Contains(string(tool.Schema.Properties["user_requirements"]), phrase) {
					t.Errorf("%s instruction missing scoped input guidance %q", name, phrase)
				}
			}
			var flag struct{ Type string }
			if err := json.Unmarshal(tool.Schema.Properties["source_files_unused"], &flag); err != nil || flag.Type != "boolean" || slices.Contains(tool.Schema.Required, "source_files_unused") {
				t.Errorf("%s must support an optional boolean source_files_unused", name)
			}
		}
		if strings.HasSuffix(name, "_todo") || strings.Contains(name, "_scheduled_task") {
			if _, ok := tool.Schema.Properties["request_key"]; ok {
				t.Errorf("%s exposes a server-generated key", name)
			}
		}
		if name == "list_todos" && (len(tool.Schema.Required) != 0 || len(tool.Schema.Properties) != 2 ||
			tool.Schema.Properties["limit"] == nil || tool.Schema.Properties["cursor"] == nil) {
			t.Error("todo list must only accept cursor and limit")
		}
		if name == "create_todo" {
			property := string(tool.Schema.Properties["instruction"])
			for _, phrase := range []string{"无固定栏目", "独立审批前提", "由待办状态记录，不写入执行说明"} {
				if !strings.Contains(property, phrase) {
					t.Errorf("%s instruction missing %q", name, phrase)
				}
			}
		}
		for _, forbidden := range []string{"workspace_id", "employee_id", "conversation_id", "session_id", "source_chat_session_id", "run_id"} {
			if _, ok := tool.Schema.Properties[forbidden]; ok {
				t.Errorf("%s exposes %s", name, forbidden)
			}
		}
	}
}

func TestDelegationFieldGuidance(t *testing.T) {
	var tools []struct {
		Name   string `json:"name"`
		Schema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal(Tools, &tools); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, tool := range tools {
		fields := tool.Schema.Properties
		if paths, ok := fields["attachment_paths"]; ok {
			count++
			bodyField := "instruction"
			if tool.Name == "task_delegation_create_session" || tool.Name == "task_delegation_supplement_task" {
				bodyField = "user_requirements"
			}
			if tool.Name == "start_sub_session" {
				bodyField = "instructions"
			}
			if tool.Name == "send_to_sub_session" {
				bodyField = "message"
			}
			if !strings.Contains(paths.Description, "结构化项目文件引用") || !strings.Contains(paths.Description, "把它写进 "+bodyField) ||
				!strings.Contains(fields["attachment_ids"].Description, "准确原始附件 ID") {
				t.Errorf("%s: missing attachment source boundary", tool.Name)
			}
		}
		switch tool.Name {
		case "work_item_amend_requirements":
			for field, want := range map[string][]string{
				"amendment_basis": {"work_item_get_current", "结果不明沿用同一凭据", "冲突回执中新的 amendment_basis"},
				"content":         {"只写用户本次新增或变更的要求", "原样复用相同 content"},
			} {
				for _, phrase := range want {
					if !strings.Contains(fields[field].Description, phrase) {
						t.Errorf("%s: missing %q", field, phrase)
					}
				}
			}
		case "task_delegation_create_scheduled_task", "task_delegation_update_scheduled_task":
			if !strings.Contains(fields["schedule"].Description, "何时执行，不写在执行说明里") {
				t.Errorf("%s: timing must be described in schedule", tool.Name)
			}
		}
	}
	if count != 7 {
		t.Fatalf("expected seven attachment-forwarding tools, found %d", count)
	}
}
