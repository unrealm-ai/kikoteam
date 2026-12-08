package repository

import (
	"context"
	"database/sql"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const reportLabel = "[系统消息] 任务回告"
const quoteReportPrefix = "quote this report as user text:\n"

type reportReminderCalls struct {
	mu                       sync.Mutex
	ordinary, report, quoted []runtimeRequest
	calledSchedule           bool
}

// Pi serializes model-bound user content as OpenAI text blocks, not a single string.
func reminderText(content any) string {
	if raw, ok := content.(string); ok {
		return raw
	}
	blocks, _ := content.([]any)
	var out strings.Builder
	for _, item := range blocks {
		b, _ := item.(map[string]any)
		if b["type"] == "text" {
			t, _ := b["text"].(string)
			out.WriteString(t)
		}
	}
	return out.String()
}

func runtimeHasCurrentChatClock(system string) bool {
	_, tail, ok := strings.Cut(system, "本轮平台时间：")
	stamp, _, complete := strings.Cut(tail, "（")
	_, err := time.Parse("2006-01-02T15:04Z07:00", stamp)
	return ok && complete && err == nil && strings.HasSuffix(stamp, "+08:00") && strings.Count(system, "本轮平台时间：") == 1
}

func (c *reportReminderCalls) capture(req runtimeRequest) {
	if len(req.Messages) == 0 {
		return
	}
	last := req.Messages[len(req.Messages)-1]
	if last.Role != "user" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch content := reminderText(last.Content); {
	case content == "remember amber":
		c.ordinary = append(c.ordinary, req)
	case strings.HasPrefix(content, quoteReportPrefix):
		c.quoted = append(c.quoted, req)
	case strings.HasPrefix(content, reportLabel):
		c.report = append(c.report, req)
	}
}

func verifyRuntimeReportReminder(t *testing.T, ctx context.Context, db *sql.DB, session, path string, call func(string, string, any, string) map[string]any, wait func(func() bool), calls *reportReminderCalls, launchAudit, nativeHistoryDir string, reconfigure func()) {
	t.Helper()
	call("POST", path+"/inputs", map[string]string{"text": "明天定时提醒我做联调回顾", "delivery_mode": "queue"}, "deferred-schedule")
	wait(func() bool {
		var n int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM manager_chat_schedules WHERE source_session_id=$1 AND title='deferred fixture'`, session).Scan(&n)
		return err == nil && n == 1
	})
	call("POST", path+"/inputs", map[string]string{"text": "启动联调并报告结果", "delivery_mode": "queue"}, "reminder-delegation")
	var reportID, persisted string
	wait(func() bool {
		return db.QueryRowContext(ctx, `SELECT i.id,i.text FROM manager_task_reports r JOIN manager_inputs i ON i.id=r.target_input_id
 WHERE r.target_session_id=$1 AND i.status='processed' AND i.context_state='committed' AND i.source_kind='task_report'`, session).Scan(&reportID, &persisted) == nil
	})
	if !strings.HasPrefix(persisted, reportLabel+"\n") || strings.Contains(persisted, "<system-reminder>") || !strings.Contains(persisted, "联调任务已交付") {
		t.Fatalf("persisted report was changed: %q", persisted)
	}

	quote := quoteReportPrefix + persisted
	input := call("POST", path+"/inputs", map[string]string{"text": quote, "delivery_mode": "queue"}, "reminder-quote")["id"].(string)
	wait(func() bool {
		var status string
		return db.QueryRowContext(ctx, `SELECT t.status FROM manager_inputs i JOIN manager_turns t ON t.id=i.turn_id WHERE i.id=$1`, input).Scan(&status) == nil && status == "completed"
	})
	var inputs, turns, leaks int
	err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM manager_inputs WHERE session_id=$1 AND source_kind='task_report'),
 (SELECT count(*) FROM manager_turns WHERE session_id=$1 AND input_id=$2 AND status='completed'),
 (SELECT count(*) FROM manager_session_events WHERE session_id=$1 AND event::text LIKE '%<system-reminder>%')`,
		session, reportID).Scan(&inputs, &turns, &leaks)
	if err != nil || inputs != 1 || turns != 1 || leaks != 0 {
		t.Fatalf("report must be one persisted input, one completed loop, and no public event reminder; inputs=%d turns=%d leaks=%d: %v", inputs, turns, leaks, err)
	}
	calls.assertProviderRequests(t, persisted, quote)
	assertClockAbsentFromNativeHistory(t, nativeHistoryDir)
	readPIDs := func() []string {
		t.Helper()
		raw, err := os.ReadFile(launchAudit)
		if err != nil {
			t.Fatal(err)
		}
		var launches []string
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "/"+session+"/pi/") {
				pid, _, _ := strings.Cut(line, " ")
				launches = append(launches, pid)
			}
		}
		return launches
	}
	launches := readPIDs()
	if len(launches) != 1 {
		t.Fatalf("ordinary, delegation, report and next user turn must reuse one Pi; launches=%v", launches)
	}
	t.Logf("five main-chat Turns used one Pi process (PID %s)", launches[0])

	reconfigure()
	input = call("POST", path+"/inputs", map[string]string{"text": "check reconfigured employee", "delivery_mode": "queue"}, "restart-on-config-change")["id"].(string)
	wait(func() bool {
		var status string
		return db.QueryRowContext(ctx, `SELECT t.status FROM manager_inputs i JOIN manager_turns t ON t.id=i.turn_id WHERE i.id=$1`, input).Scan(&status) == nil && status == "completed"
	})
	after := readPIDs()
	if len(after) != 2 || after[0] != launches[0] || after[1] == launches[0] {
		t.Fatalf("changing the employee system prompt must start one new Pi: %v", after)
	}
	t.Logf("changed system prompt replaced Pi (PID %s)", after[1])
}

func assertClockAbsentFromNativeHistory(t *testing.T, dir string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no native chat history to verify: %v", err)
	}
	seen := false
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "本轮平台时间：") {
			t.Fatal("per-turn clock was persisted")
		}
		seen = seen || strings.Contains(string(data), "remember amber")
	}
	if !seen {
		t.Fatal("native history did not contain the tested user message")
	}
}

func (c *reportReminderCalls) assertProviderRequests(t *testing.T, persisted, quote string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.ordinary) != 1 || len(c.report) != 1 || len(c.quoted) != 1 {
		t.Fatalf("wanted one provider request per scenario; ordinary=%d report=%d quoted=%d", len(c.ordinary), len(c.report), len(c.quoted))
	}
	if !c.calledSchedule {
		t.Fatal("did not observe the first request using the directly exposed schedule schema")
	}
	report, quoted := c.report[0], c.quoted[0]
	ordinarySystem, reportSystem, quotedSystem := runtimeSystemPrompt(c.ordinary[0]), runtimeSystemPrompt(report), runtimeSystemPrompt(quoted)
	for _, system := range []string{ordinarySystem, reportSystem, quotedSystem} {
		if !strings.Contains(system, manager.PlatformChatInstruction) ||
			strings.Count(system, "## 任务记录与回执") != 1 ||
			strings.Contains(system, "## 人工确认") || strings.Contains(system, "## 主动任务回报") ||
			strings.Contains(system, "原通知群用户追问") || strings.Contains(system, "本轮获准能力包") {
			t.Fatal("the stable platform instructions were missing or a scene overlay leaked in")
		}
	}
	for _, system := range []string{ordinarySystem, quotedSystem} {
		if strings.Count(system, "<system-reminder>") != 1 ||
			!strings.Contains(system, "<system-reminder>\n本轮平台时间：") ||
			!strings.Contains(system, "</system-reminder>") {
			t.Fatal("expected exactly one system reminder with the current clock")
		}
	}
	if strings.Contains(reportSystem, "<system-reminder>") {
		t.Fatal("pure report with no clock or exception must omit the reminder")
	}
	definitions := reportToolCatalog(c.ordinary[0])
	if !maps.Equal(definitions, reportToolCatalog(quoted)) {
		t.Fatalf("ordinary tools changed after receiving a report: %v", slices.Sorted(maps.Keys(definitions)))
	}
	for _, name := range []string{scheduleFixtureTool, "mcp__task_cards__task_card_list", "mcp__task_delegation__task_card_start_sub_session", "mcp__human_confirmation__task_card_confirmation_list"} {
		if definitions[name] == "" {
			t.Fatalf("missing upfront chat tool %s", name)
		}
	}
	for _, name := range []string{"tool_search", "mcp__task_delegation__task_delegation_create_session", "mcp__task_delegation__work_item_amend_requirements"} {
		if definitions[name] != "" {
			t.Fatalf("unexpected legacy chat tool %s", name)
		}
	}
	for name, instructions := range map[string][]string{
		"mcp__task_delegation__task_card_schedule_update":        {"取消用 task_card_schedule_cancel", "全量替换未来执行的已保存说明", "恢复且不补跑", "结果不明先查计划"},
		"mcp__task_delegation__task_card_todo_update":            {"整体替换已保存正文", "不只换版本号重发"},
		"mcp__human_confirmation__task_card_confirmation_answer": {"不填 H- 短码或任务卡 ID", "不只换版本再提交旧答复"},
	} {
		for _, instruction := range instructions {
			if !strings.Contains(definitions[name], instruction) {
				t.Errorf("model-bound %s tool is missing %q", name, instruction)
			}
		}
	}
	reportUser := reminderText(report.Messages[len(report.Messages)-1].Content)
	if reportUser != persisted || strings.Contains(reportUser, "<system-reminder>") || strings.Count(reportUser, "[系统消息]") != 1 {
		t.Fatalf("provider received a changed or double-labelled report: %q", reportUser)
	}
	ordinary := c.ordinary[0]
	ordinaryUser := reminderText(ordinary.Messages[len(ordinary.Messages)-1].Content)
	if ordinaryUser != "remember amber" || !runtimeHasCurrentChatClock(ordinarySystem) {
		t.Fatalf("ordinary chat must preserve the body and project the clock: %q", ordinaryUser)
	}
	wire := reminderText(quoted.Messages[len(quoted.Messages)-1].Content)
	if wire != quote || !runtimeHasCurrentChatClock(quotedSystem) || strings.Contains(reportSystem, "本轮平台时间：") {
		t.Fatalf("user quotation must retain its body; only ordinary turns have a projected clock: %q", wire)
	}
	// Previous prompts replay intact, but the current clock is not in native history.
	var historicalReport, earlierUser int
	for _, m := range quoted.Messages[:len(quoted.Messages)-1] {
		if m.Role != "user" {
			continue
		}
		if strings.Contains(reminderText(m.Content), "本轮平台时间：") {
			t.Fatal("historical user content must not contain a clock")
		}
		switch reminderText(m.Content) {
		case reportUser:
			historicalReport++
		case ordinaryUser:
			earlierUser++
		}
	}
	if historicalReport != 1 || earlierUser != 1 {
		t.Fatalf("native history was not replayed intact: report=%d earlier=%d", historicalReport, earlierUser)
	}
}

const scheduleFixtureTool = "mcp__task_delegation__task_card_schedule_create"

func (c *reportReminderCalls) deferredProbe(t *testing.T, w http.ResponseWriter, req runtimeRequest) bool {
	t.Helper()
	if len(req.Messages) == 0 {
		return false
	}
	last := req.Messages[len(req.Messages)-1]
	text := reminderText(last.Content)
	if reportToolCatalog(req)["mcp__task_delegation__task_card_start_sub_session"] != "" {
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role != "user" {
				continue
			}
			if reminderText(req.Messages[i].Content) == "启动联调并报告结果" {
				fixtureHandoff(t, w, req, "处理联调任务", "task-delegated execute a command", nil)
				return true
			}
			break
		}
	}
	if last.Role == "user" && text == "check reconfigured employee" {
		if !strings.Contains(runtimeSystemPrompt(req), "Fixture reconfigured employee") {
			t.Error("the replacement process did not load the changed system prompt")
		}
		humanTextStream(t, w, "Reconfigured employee prompt observed.")
		return true
	}
	switch {
	case last.Role == "user" && text == "明天定时提醒我做联调回顾":
		tools := reportToolCatalog(req)
		if tools[scheduleFixtureTool] == "" || tools["tool_search"] != "" {
			t.Error("ordinary chat should expose the schedule without tool search")
		}
		c.mu.Lock()
		c.calledSchedule = true
		c.mu.Unlock()
		at := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute)
		humanToolStream(t, w, []string{scheduleFixtureTool}, []any{map[string]any{
			"title": "deferred fixture", "instruction": "回报提醒：做联调回顾",
			"schedule": map[string]string{"frequency": "once", "at": at.Format(time.RFC3339)},
		}})
	case last.Role == "tool" && strings.Contains(text, "deferred fixture"):
		humanTextStream(t, w, "Schedule fixture completed.")
	default:
		return false
	}
	return true
}

func reportToolCatalog(req runtimeRequest) map[string]string {
	out := make(map[string]string, len(req.Tools))
	for _, t := range req.Tools {
		out[t.Function.Name] = t.Function.Description + "\x00" + string(t.Function.Parameters)
	}
	return out
}
