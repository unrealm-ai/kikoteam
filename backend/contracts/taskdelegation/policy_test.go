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
		"reply_now":                     {"当前消息所在对话", "不结束执行", "最终回复仍会发送", "不表示已送达"},
		"task_card_start_sub_session":   {"已有任务", "sub_session_id", "仅表示已受理", "同一请求不会重复下发", "结果不明先查原卡"},
		"task_card_inspect_sub_session": {"执行事实", "无需子会话上报", "after_cursor"},
		"task_card_send_to_sub_session": {"新增要求", "输入回执"},
		"task_card_stop_sub_session":    {"请求停止", "保留原任务及产物"},
		"task_card_schedule_create":     {"当前会话沙箱", "不立即启动任务", "每次运行重新核验权限"},
		"task_card_schedule_list":       {"当前发起人在本会话", "最近运行回执"},
		"task_card_schedule_update":     {"准确的 schedule_id", "读取当前计划", "取消用 task_card_schedule_cancel", "不停止已生成的任务", "结果不明先查计划"},
		"task_card_schedule_cancel":     {"只影响未来触发", "不停止已生成的任务卡"},
		"send_task_detail_link":         {"当前获准的渠道会话", "用户明确要链接", "不返回网址", "别自行拼接", "成功后不重复", "明确失败时照常文字回告", "结果不明不要重发"},
		"reply_attach_files":            {"不发送任务卡链接", "无需先发布", "仅表示待投递", "回报轮只能选已发布产物"},
		"task_card_todo_update":         {"未启动待办", "planning_version"},
		"work_item_get_current":         {"只读", "当前经办员工"},
		"get_trigger_run_result":        {"只读", "当前目标群", "指代不明则问是哪一次", "确切执行"},
		"work_item_amend_requirements":  {"先调用 work_item_get_current", "入队不表示已收到或已生效", "本次变更未生效", "最多重试一次", "且尚未包含"},
		"task_card_todo_create":         {"未启动待办", "不运行模型", "同一授权用户输入内参数完全一致"},
		"task_card_todo_list":           {"本会话有权查看", "未启动待办", "只读", "不列已启动、取消或归档", "不列定时计划"},
		"task_card_todo_start":          {"重新核验当前权限", "planning_version", "非重放补充成功回执", "不必再次查询", "回执是重放", "已启动或已取消不再启动", "受理不等于完成"},
		"task_card_todo_cancel":         {"仅取消未启动的待办", "不停止", "already_started"},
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
		if name == "reply_now" && (len(tool.Schema.Properties) != 1 || !slices.Equal(tool.Schema.Required, []string{"text"})) {
			t.Errorf("reply_now must only accept text, never a recipient: %v", tool.Schema)
		}
		switch name {
		case "task_card_schedule_update":
			if strings.Contains(tool.Description, "恢复或取消") || strings.Contains(tool.Description, "全量替换") ||
				!strings.Contains(string(tool.Schema.Properties["schedule"]), "完整的新规则") ||
				!strings.Contains(string(tool.Schema.Properties["enabled"]), "恢复且不补跑") {
				t.Error("schedule update explains the operation once and puts replacement and pause/resume rules in fields")
			}
		case "task_card_todo_update":
			version := string(tool.Schema.Properties["expected_version"])
			if strings.Contains(version, "task_delegation_") || !strings.Contains(version, "重新读取最新版本和完整正文") {
				t.Error("todo conflict must reread the current card, not a hidden legacy tool")
			}
		case "send_task_detail_link":
			if !strings.Contains(string(tool.Schema.Properties["task_id"]), "回告只能选当前回告的卡") ||
				!strings.Contains(string(tool.Schema.Properties["text"]), "随链接发送") ||
				strings.Contains(tool.Description, "送达或已读") {
				t.Error("task detail tool must identify the current report, avoid duplicate text and delegate delivery")
			}
		}
		if name == "reply_attach_files" {
			file := string(tool.Schema.Properties["files"])
			for _, required := range []string{"project_file", "artifact", "项目内相对路径", "获准产物回执中的完整 ID"} {
				if !strings.Contains(file, required) {
					t.Errorf("attachment field guidance missing %q", required)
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
		if name == "task_card_todo_list" && (len(tool.Schema.Required) != 0 || len(tool.Schema.Properties) != 2 ||
			tool.Schema.Properties["limit"] == nil || tool.Schema.Properties["cursor"] == nil) {
			t.Error("todo list must only accept cursor and limit")
		}
		if name == "task_card_todo_create" {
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
	count, typed := 0, 0
	for _, tool := range tools {
		fields := tool.Schema.Properties
		if file, ok := fields["files"]; ok && strings.Contains(file.Description, "input_attachment") {
			typed++
			if !strings.Contains(file.Description, "结构化引用") || !strings.Contains(file.Description, "不猜") {
				t.Errorf("%s: typed source lost the authority boundary", tool.Name)
			}
		}
		if paths, ok := fields["attachment_paths"]; ok {
			count++
			bodyField := "instruction"
			if tool.Name == "task_delegation_create_session" || tool.Name == "task_delegation_supplement_task" {
				bodyField = "user_requirements"
			}
			if tool.Name == "task_card_start_sub_session" {
				bodyField = "instructions"
			}
			if tool.Name == "task_card_send_to_sub_session" {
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
		case "task_card_schedule_create", "task_card_schedule_update":
			if !strings.Contains(fields["schedule"].Description, "何时执行，不写在执行说明里") {
				t.Errorf("%s: timing must be described in schedule", tool.Name)
			}
		}
	}
	if count != 3 || typed != 4 {
		t.Fatalf("attachment selection contracts: legacy=%d typed=%d", count, typed)
	}
}
