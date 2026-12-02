package repository

import (
	"context"
	"database/sql"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const reportLabel = "[系统消息][平台内部任务回报；非用户发言]"
const quoteReportPrefix = "quote this report as user text:\n"

type reportReminderCalls struct {
	mu                            sync.Mutex
	ordinary, report, quoted      []runtimeRequest
	deniedDelegation, deniedHuman bool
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

// Unwrap only a valid ordinary-chat clock, not an actual task-report reminder.
func splitRuntimeChatClock(text string) (string, bool) {
	const head = "<system-reminder>本轮平台时间："
	prefix, body, ok := strings.Cut(text, "\n\n")
	if !ok || !strings.HasPrefix(prefix, head) || !strings.HasSuffix(prefix, "</system-reminder>") {
		return text, false
	}
	stamp, _, ok := strings.Cut(strings.TrimPrefix(prefix, head), "（")
	_, err := time.Parse(time.RFC3339, stamp)
	if !ok || err != nil || !strings.HasSuffix(stamp, "+08:00") {
		return text, false
	}
	return body, true
}

func runtimeChatBody(text string) string {
	body, _ := splitRuntimeChatClock(text)
	return body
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
	switch content := runtimeChatBody(reminderText(last.Content)); {
	case content == "remember amber":
		c.ordinary = append(c.ordinary, req)
	case strings.HasPrefix(content, quoteReportPrefix):
		c.quoted = append(c.quoted, req)
	case strings.HasPrefix(content, "<system-reminder>\n这是平台的主动任务回报") && strings.Contains(content, reportLabel):
		c.report = append(c.report, req)
	}
}

func verifyRuntimeReportReminder(t *testing.T, ctx context.Context, db *sql.DB, session, path string, call func(string, string, any, string) map[string]any, wait func(func() bool), calls *reportReminderCalls, launchAudit string, reconfigure func()) {
	t.Helper()
	call("POST", path+"/inputs", map[string]string{"text": "delegate-create", "delivery_mode": "queue"}, "reminder-delegation")
	var reportID, persisted string
	wait(func() bool {
		return db.QueryRowContext(ctx, `SELECT i.id,i.text FROM manager_task_reports r JOIN manager_inputs i ON i.id=r.target_input_id
 WHERE r.target_session_id=$1 AND i.status='processed' AND i.context_state='committed' AND i.source_kind='task_report'`, session).Scan(&reportID, &persisted) == nil
	})
	if !strings.HasPrefix(persisted, reportLabel+"\n") || strings.Contains(persisted, "<system-reminder>") {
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
	t.Logf("four main-chat Turns used one Pi process (PID %s)", launches[0])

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

func (c *reportReminderCalls) assertProviderRequests(t *testing.T, persisted, quote string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.ordinary) != 1 || len(c.report) != 1 || len(c.quoted) != 1 {
		t.Fatalf("wanted one provider request per scenario; ordinary=%d report=%d quoted=%d", len(c.ordinary), len(c.report), len(c.quoted))
	}
	if !c.deniedDelegation || !c.deniedHuman {
		t.Fatal("did not observe both report-only authorization denials")
	}
	report, quoted := c.report[0], c.quoted[0]
	system := runtimeSystemPrompt(c.ordinary[0])
	if system == "" || strings.Contains(system, "<system-reminder>") || system != runtimeSystemPrompt(report) || system != runtimeSystemPrompt(quoted) {
		t.Fatal("provider top-level system instruction differs between ordinary and report mode")
	}
	definitions := reportToolCatalog(c.ordinary[0])
	if len(definitions) != 17 || !maps.Equal(definitions, reportToolCatalog(quoted)) || !maps.Equal(definitions, reportToolCatalog(report)) {
		t.Fatalf("private Web chat catalog disagreed: ordinary=%v report=%v quoted=%v",
			slices.Sorted(maps.Keys(definitions)), slices.Sorted(maps.Keys(reportToolCatalog(report))), slices.Sorted(maps.Keys(reportToolCatalog(quoted))))
	}
	for _, name := range []string{
		"mcp__task_delegation__task_delegation_list_sessions",
		"mcp__human_confirmation__list_pending_human_confirmations",
		"mcp__task_delegation__task_delegation_create_scheduled_task",
		"mcp__task_delegation__task_delegation_list_scheduled_tasks",
		"mcp__task_delegation__task_delegation_update_scheduled_task",
	} {
		if definitions[name] == "" {
			t.Fatalf("missing expected chat tool %s", name)
		}
	}
	if definitions["mcp__task_delegation__artifact_select"] != "" {
		t.Fatal("Web chat should not advertise the IM-only artifact selection tool")
	}
	reportUser := reminderText(report.Messages[len(report.Messages)-1].Content)
	prefix, body, ok := strings.Cut(reportUser, "\n\n")
	if !ok || !strings.HasPrefix(prefix, "<system-reminder>\n") || !strings.HasSuffix(prefix, "\n</system-reminder>") || body != persisted {
		t.Fatalf("provider received changed report body or incorrect reminder position: %q", reportUser)
	}
	ordinary := c.ordinary[0]
	ordinaryUser := reminderText(ordinary.Messages[len(ordinary.Messages)-1].Content)
	if body, hasClock := splitRuntimeChatClock(ordinaryUser); !hasClock || body != "remember amber" {
		t.Fatalf("ordinary chat must preserve the body after the clock: %q", ordinaryUser)
	}
	wire := reminderText(quoted.Messages[len(quoted.Messages)-1].Content)
	if body, hasClock := splitRuntimeChatClock(wire); !hasClock || body != quote {
		t.Fatalf("user quotation must retain its body and receive only the ordinary clock: %q", wire)
	}
	// A tool-mode change keeps the same Pi and previous prompts. Each
	// platform/user reminder must enter the native history exactly once.
	var historicalReport, earlierUser int
	for _, m := range quoted.Messages[:len(quoted.Messages)-1] {
		if m.Role != "user" {
			continue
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

// Ask the real Manager to deny both operational calls during a report, without creating
// real external side effects. The provider stub verifies the actual receipts.
func (c *reportReminderCalls) denialProbe(t *testing.T, w http.ResponseWriter, req runtimeRequest) bool {
	t.Helper()
	if len(req.Messages) == 0 {
		return false
	}
	last := req.Messages[len(req.Messages)-1]
	text := reminderText(last.Content)
	if last.Role == "user" && runtimeChatBody(text) == "check reconfigured employee" {
		if !strings.Contains(runtimeSystemPrompt(req), "Fixture reconfigured employee") {
			t.Error("the replacement process did not load the changed system prompt")
		}
		humanTextStream(t, w, "Reconfigured employee prompt observed.")
		return true
	}
	if last.Role == "user" && strings.HasPrefix(text, "<system-reminder>\n这是平台的主动任务回报") && strings.Contains(text, reportLabel) {
		humanToolStream(t, w, []string{
			"mcp__task_delegation__task_delegation_create_session",
			"mcp__human_confirmation__list_pending_human_confirmations",
		}, []any{map[string]string{"instruction": "must not be created by a report"}, map[string]any{}})
		return true
	}
	if last.Role != "tool" {
		return false
	}
	var deniedDelegation, deniedHuman bool
	for i := len(req.Messages) - 1; i >= 0 && req.Messages[i].Role == "tool"; i-- {
		content := reminderText(req.Messages[i].Content)
		deniedDelegation = deniedDelegation || strings.Contains(content, "user_authorization_required")
		deniedHuman = deniedHuman || strings.Contains(content, "human_tool_forbidden")
	}
	if !deniedDelegation && !deniedHuman {
		return false
	}
	c.mu.Lock()
	c.deniedDelegation, c.deniedHuman = deniedDelegation, deniedHuman
	c.mu.Unlock()
	humanTextStream(t, w, "Report complete; both attempted actions were denied.")
	return true
}

func reportToolCatalog(req runtimeRequest) map[string]string {
	out := make(map[string]string, len(req.Tools))
	for _, t := range req.Tools {
		out[t.Function.Name] = t.Function.Description + "\x00" + string(t.Function.Parameters)
	}
	return out
}
