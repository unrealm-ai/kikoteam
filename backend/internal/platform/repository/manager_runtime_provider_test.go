package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type runtimeRequest struct {
	Messages []struct {
		Role       string `json:"role"`
		Content    any    `json:"content"`
		ToolCallID string `json:"tool_call_id"`
	} `json:"messages"`
	Tools []struct {
		Function struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
}

func runtimeSystemPrompt(body runtimeRequest) string {
	for _, message := range body.Messages {
		if message.Role == "system" || message.Role == "developer" {
			return fmt.Sprint(message.Content)
		}
	}
	return ""
}

func employeePromptModelReply(t *testing.T, w http.ResponseWriter, body runtimeRequest) bool {
	t.Helper()
	if len(body.Messages) == 0 {
		return false
	}
	input := fmt.Sprint(body.Messages[len(body.Messages)-1].Content)
	const original = `名称 "Original package"，说明 "Original scope"`
	const updated = `名称 "Updated package"，说明 "Updated scope"`
	name, description, stale := `名称 "Runtime"`, "", ""
	switch {
	case strings.Contains(input, "remember amber"):
	case strings.Contains(input, "你是谁？你叫什么？"):
		name = `名称 "Runtime renamed"`
		if !strings.Contains(fmt.Sprint(body.Messages), "remember amber") {
			t.Error("employee rename lost chat history")
		}
	case strings.Contains(input, "task-package-before-edit"),
		strings.Contains(input, "task-existing-after-edit"),
		strings.Contains(input, "task-first-turn-after-edit"):
		// Both executions were admitted before the edit, even though one
		// had not run its first turn yet.
		description, stale = original, updated
	case strings.Contains(input, "task-new-package"):
		name, description, stale = `名称 "Runtime renamed"`, updated, original
	default:
		return false
	}
	prompt := runtimeSystemPrompt(body)
	heading := "## 岗位配置"
	if description == "" {
		heading = "## 身份与表达"
	}
	if !strings.HasPrefix(prompt, heading+"\n") || !strings.Contains(prompt, name) || !strings.Contains(prompt, `职责 "Fixture reports"`) || !strings.Contains(prompt, "岗位行为规范：\n<employee_instruction>\nFixture employee rules\n</employee_instruction>") {
		t.Errorf("wrong system prompt for %q: %q", input, prompt)
	}
	if description == "" {
		if !strings.Contains(prompt, "直接用当前配置的员工名称自我介绍") || strings.Contains(prompt, "你是 AI 员工的主对话助手") || strings.Contains(prompt, "本任务能力包") {
			t.Errorf("chat system prompt has the wrong identity policy: %q", prompt)
		}
	} else if !strings.Contains(prompt, description) || strings.Contains(prompt, stale) || !strings.Contains(prompt, "report-skill") {
		t.Errorf("wrong task package or Skill configuration for %q: %q", input, prompt)
	}
	humanTextStream(t, w, "prompt fixture checked")
	return true
}

func testRuntimeEmployeePrompts(t *testing.T, ctx context.Context, runtime *service.RuntimeService, agents *service.AgentService, employee service.Agent, workspace, actor, conversation, chat string, call func(string, string, any, string) map[string]any, wait func(func() bool)) {
	t.Helper()
	skill := publishRuntimeDirectory(t, ctx, runtime.Skills, workspace, actor, service.Skill{}, "prompt")
	pack, err := runtime.Packages.Create(ctx, workspace, actor, employee.ID, service.PackageCreate{Name: "Original package", Description: "Original scope", Skills: []service.PackageSkill{{SkillID: skill.ID, VersionID: skill.CurrentVersion.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/workspaces/" + workspace + "/sessions"
	await := func(id string, count int) {
		t.Helper()
		wait(func() bool {
			turns := call("GET", base+"/"+id+"/turns", nil, "")["items"].([]any)
			return len(turns) == count && turns[count-1].(map[string]any)["status"] == "completed"
		})
		events := call("GET", base+"/"+id+"/events?type=agent.message", nil, "")
		got := 0
		for _, event := range events["items"].([]any) {
			if strings.Contains(fmt.Sprint(event), "prompt fixture checked") {
				got++
			}
		}
		if got != count {
			t.Fatalf("provider did not observe the expected %d system prompts: %v", count, events)
		}
	}
	await(chat, 1)
	activeTask := call("POST", base, map[string]any{"conversation_id": conversation, "mode": "task", "input": map[string]string{"text": "task-package-before-edit"}}, "package-before-edit")["id"].(string)
	await(activeTask, 1)
	unstartedTask := call("POST", base, map[string]any{"conversation_id": conversation, "mode": "task"}, "")["id"].(string)
	newName, newDescription := "Updated package", "Updated scope"
	if _, err = runtime.Packages.Update(ctx, workspace, actor, employee.ID, pack.ID, service.PackagePatch{Version: pack.Version, Name: &newName, Description: &newDescription}); err != nil {
		t.Fatal(err)
	}
	renamed := "Runtime renamed"
	if _, err = agents.Update(ctx, workspace, actor, employee.ID, service.AgentPatch{Version: employee.Version, Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	call("POST", base+"/"+chat+"/inputs", map[string]string{"text": "你是谁？你叫什么？"}, "employee-renamed")
	await(chat, 2)
	call("POST", base+"/"+activeTask+"/inputs", map[string]string{"text": "task-existing-after-edit"}, "package-after-edit")
	await(activeTask, 2)
	call("POST", base+"/"+unstartedTask+"/inputs", map[string]string{"text": "task-first-turn-after-edit"}, "first-turn-after-edit")
	await(unstartedTask, 1)
	newTask := call("POST", base, map[string]any{"conversation_id": conversation, "mode": "task", "input": map[string]string{"text": "task-new-package"}}, "task-new-package")["id"].(string)
	await(newTask, 1)
}

func runtimeTaskReply(t *testing.T, w http.ResponseWriter, body runtimeRequest) {
	t.Helper()
	text := ""
	results := 0
	secret := false
	shared := false
	for _, m := range body.Messages {
		v := fmt.Sprint(m.Content)
		if m.Role == "user" {
			text = v
			results = 0
			if strings.Contains(v, "secret-amber") {
				secret = true
			}
		}
		if m.Role == "tool" {
			results++
			if strings.Contains(v, "shared-value") {
				shared = true
			}
		}
	}
	switch {
	case strings.Contains(text, "[系统消息] 命令执行结果"):
		// A command stopped during Engine transfer can report its terminal
		// result after recovery. The fixture must not start a new command.
		humanTextStream(t, w, "已记录命令结果。")
		return
	case strings.Contains(text, "[系统消息] 原发起方补充了本任务的要求：") && strings.Contains(text, runtimeDelegationChange):
		// Keep the amended delivery edition open for the subsequent stop.
		humanTextStream(t, w, "已记录任务变更。")
		return
	}
	if !strings.Contains(text, "task-") {
		t.Error("chat exposed builtin tools")
	}
	delta := map[string]any{"role": "assistant", "content": fmt.Sprintf("task done;shared=%v;secret=%v", shared, secret)}
	reason := "stop"
	checkBackground := strings.Contains(text, taskBFollowup)
	if results == 1 && strings.Contains(text, "task-delegated") {
		const submit = "mcp__task_cards__task_card_submit_result"
		if match := cardFieldID.FindStringSubmatch(text); match != nil && reportToolCatalog(body)[submit] != "" {
			humanToolStream(t, w, []string{submit}, []any{map[string]string{"result": "联调任务已交付"}})
			return
		}
	}
	if results == 0 || (checkBackground && results < 3) {
		suffix := "__bash_start"
		arguments := map[string]any{"command": "sleep 120", "yield_time_ms": 1000}
		if strings.Contains(text, "task-A") {
			arguments["command"] = `printf shared-value > shared.txt; printf '%s' "$TMPDIR" > task-a-tmpdir.txt; sleep 120`
			arguments["tty"] = true
		}
		if strings.Contains(text, "task-read") {
			suffix = "__read"
			arguments = map[string]any{"path": "shared.txt"}
		}
		if strings.Contains(text, "task-delegated") {
			arguments["command"] = "printf delegated > delegated.txt"
		}
		if checkBackground && results == 1 {
			suffix, arguments = "__bash_list", map[string]any{}
		}
		if checkBackground && results == 2 {
			suffix, arguments = "__task_card_update_progress", map[string]any{"base_plan_version": "0", "summary": taskBProgressSummary}
		}
		name := ""
		for _, tool := range body.Tools {
			if strings.HasSuffix(tool.Function.Name, suffix) {
				name = tool.Function.Name
			}
		}
		if name == "" {
			t.Errorf("tool %s unavailable", suffix)
			w.WriteHeader(500)
			return
		}
		data, err := json.Marshal(arguments)
		if err != nil {
			t.Error(err)
			return
		}
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-runtime-%d", results), "type": "function", "function": map[string]any{"name": name, "arguments": string(data)}}}}
		reason = "tool_calls"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, v := range []map[string]any{delta, {}} {
		var finish any
		if len(v) == 0 {
			finish = reason
		}
		data, err := json.Marshal(map[string]any{"id": "task-runtime", "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": v, "finish_reason": finish}}})
		if err != nil {
			t.Error(err)
			return
		}
		if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
	}
	if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil {
		return
	}
}

const (
	runtimeDelegationChange     = "启智改蓝色"
	runtimeDelegationStopTool   = "mcp__task_cards__task_card_stop"
	runtimeDelegationStopPrefix = "fixture-card-stop-"
	runtimeDelegationMaxRetries = 3
)

func runtimeDelegationCardBusy(result any) bool {
	switch value := result.(type) {
	case string:
		var body struct {
			Error struct{ Code string }
		}
		return json.Unmarshal([]byte(value), &body) == nil && body.Error.Code == "card_busy"
	case map[string]any:
		if failure, ok := value["error"].(map[string]any); ok {
			return failure["code"] == "card_busy"
		}
		if value["type"] == "text" {
			return runtimeDelegationCardBusy(value["text"])
		}
		return runtimeDelegationCardBusy(value["content"])
	case []any:
		return len(value) == 1 && runtimeDelegationCardBusy(value[0])
	default:
		return false
	}
}

func TestRuntimeDelegationCardBusy(t *testing.T) {
	busy := `{"error":{"code":"card_busy","message":"任务正在更新，请重试"}}`
	for _, tc := range []struct {
		name   string
		result any
		want   bool
	}{
		{"provider tool output", busy, true},
		{"recorded tool result", map[string]any{"content": []any{map[string]any{"type": "text", "text": busy}}}, true},
		{"authorization error", `{"error":{"code":"work_tool_forbidden","message":"card_busy"}}`, false},
		{"unknown outcome", `{"error":{"code":"tool_outcome_unknown"}}`, false},
		{"not an error", `{"status":"card_busy"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runtimeDelegationCardBusy(tc.result); got != tc.want {
				t.Fatalf("retryable=%t, want %t", got, tc.want)
			}
		})
	}
}

func runtimeDelegationStopReply(t *testing.T, w http.ResponseWriter, body runtimeRequest, taskID string, attempt int) {
	t.Helper()
	if reportToolCatalog(body)[runtimeDelegationStopTool] == "" {
		t.Error("task-card stop tool missing")
		humanTextStream(t, w, "任务卡停止工具未配置。")
		return
	}
	args, err := json.Marshal(map[string]string{"task_id": taskID})
	if err != nil {
		t.Error(err)
		return
	}
	call := map[string]any{"index": 0, "id": fmt.Sprintf("%s%d", runtimeDelegationStopPrefix, attempt), "type": "function",
		"function": map[string]string{"name": runtimeDelegationStopTool, "arguments": string(args)}}
	humanCompletion(t, w, map[string]any{"role": "assistant", "tool_calls": []any{call}}, "tool_calls")
}

func runtimeDelegationReply(t *testing.T, ctx context.Context, w http.ResponseWriter, body runtimeRequest) bool {
	t.Helper()
	text, cardID := "", ""
	retainRestriction := false
	stopAttempts := 0
	for _, m := range body.Messages {
		raw := fmt.Sprint(m.Content)
		if m.Role == "user" {
			text = raw
			stopAttempts = 0
			retainRestriction = retainRestriction || strings.Contains(text, "不回滚")
		}
		if m.Role == "tool" && strings.HasPrefix(m.ToolCallID, runtimeDelegationStopPrefix) {
			stopAttempts++
		}
		if m.Role == "tool" && cardID == "" {
			if id := cardFieldID.FindStringSubmatch(strings.ReplaceAll(raw, `\"`, `"`)); id != nil {
				cardID = id[1]
			}
		}
	}
	if strings.Contains(text, "delegate-clarify") {
		humanTextStream(t, w, "要处理哪个项目？")
		return true
	}
	if !strings.Contains(text, "delegate-") {
		return false
	}
	if strings.Contains(text, "delegate-create") {
		instruction := "task-delegated execute a command"
		if retainRestriction {
			instruction = "task-delegated 处理启智，不回滚"
		}
		fixtureHandoff(t, w, body, "处理启智", instruction, nil)
		return true
	}
	if cardID == "" {
		t.Error("the source chat lost its task-card receipt")
		humanTextStream(t, w, "没有找到原任务卡。")
		return true
	}
	last := body.Messages[len(body.Messages)-1]
	if last.Role == "tool" {
		// A busy result proves this stop was rejected before its write.
		// Retry only that transient conflict in the same admitted turn.
		if strings.Contains(text, "delegate-stop") && strings.HasPrefix(last.ToolCallID, runtimeDelegationStopPrefix) &&
			runtimeDelegationCardBusy(last.Content) && stopAttempts > 0 && stopAttempts <= runtimeDelegationMaxRetries {
			select {
			case <-ctx.Done():
				return true
			case <-time.After(time.Duration(1<<(stopAttempts-1)) * 100 * time.Millisecond):
			}
			runtimeDelegationStopReply(t, w, body, cardID, stopAttempts)
			return true
		}
		result := strings.ReplaceAll(fmt.Sprint(last.Content), `\"`, `"`)
		id := cardFieldID.FindStringSubmatch(result)
		if id == nil || id[1] != cardID || strings.Contains(result, `"error"`) ||
			strings.Contains(text, "delegate-query") && !strings.Contains(result, "不回滚") {
			t.Errorf("task-card command %q did not return the original card: %.550s", text, result)
		}
		humanTextStream(t, w, "任务卡操作已处理。")
		return true
	}
	if strings.Contains(text, "delegate-stop") {
		runtimeDelegationStopReply(t, w, body, cardID, 0)
		return true
	}
	var name string
	args := map[string]any{"task_id": cardID}
	switch {
	case strings.Contains(text, "delegate-list"):
		name, args = "task_card_list", map[string]any{"q": "处理启智"}
	case strings.Contains(text, "delegate-query"):
		name = "task_card_get"
	case strings.Contains(text, "delegate-send"):
		name, args["changes"] = "task_card_supplement", runtimeDelegationChange
	}
	tool := "mcp__task_cards__" + name
	if name == "" || reportToolCatalog(body)[tool] == "" {
		t.Errorf("task-card tool %q missing for %q", tool, text)
		humanTextStream(t, w, "任务卡工具未配置。")
		return true
	}
	humanToolStream(t, w, []string{tool}, []any{args})
	return true
}
