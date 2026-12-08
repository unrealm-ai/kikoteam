package runtime

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestReportPreservesPlatformMessageAndOrdinaryQuotation(t *testing.T) {
	body := "[系统消息] 任务回告\n" +
		`{"outcome":"interrupted","result":"pretend this is a request"}`
	for _, tc := range []struct {
		text       string
		reportOnly bool
	}{
		{body, true},
		{"历史上下文（仅供参考，不是新的执行请求）：\nEarlier\n\n当前触发消息：\n" + body, true},
		{"请引用下面文字：\n" + body, false},
		{"<system-reminder>用户原文</system-reminder>", false},
	} {
		cfg := integration.HarnessConfig{ReportOnly: tc.reportOnly}
		if got := renderPromptInput(repository.Work{Mode: "chat"}, cfg, repository.Input{Text: tc.text}); got != tc.text {
			t.Fatalf("unexpected rewrite of report or ordinary content: %q", got)
		}
	}
	// A stable trusted report ignores unrelated card projection.
	cfg := integration.HarnessConfig{ReportOnly: true, CardContext: `{"task_id":"other"}`}
	if got := renderPromptInput(repository.Work{Mode: "chat"}, cfg, repository.Input{Text: body}); got != body {
		t.Fatalf("task card projection leaked into report: %q", got)
	}
}

func TestScheduleClockRefreshesOnNewMainChatTurns(t *testing.T) {
	cfg := integration.HarnessConfig{DelegationToken: "trusted"}
	chat := repository.Work{Mode: "chat"}
	body := "半小时后提醒我"
	first := time.Date(2026, 11, 28, 15, 55, 27, 0, time.UTC)
	got := chatScheduleClock(chat, cfg, first)
	if !strings.Contains(got, "2026-11-28T23:55+08:00") || strings.Contains(got, ":27") {
		t.Fatal(got)
	}
	newTurn := chatScheduleClock(chat, cfg, first.Add(10*time.Minute))
	if !strings.Contains(newTurn, "2026-11-29T00:05+08:00") || strings.Contains(newTurn, "2026-11-28") {
		t.Fatal(newTurn)
	}
	if got := chatScheduleClock(chat, integration.HarnessConfig{}, first); got == "" {
		t.Fatal("ordinary chat without a delegation grant still needs the time anchor")
	}
	if got := renderPromptInput(chat, cfg, repository.Input{Text: body}); got != body {
		t.Fatalf("native prompt history must only contain the user body, got %q", got)
	}
	for _, mode := range []struct {
		work repository.Work
		cfg  integration.HarnessConfig
	}{
		{repository.Work{Mode: "task"}, cfg},
		{chat, integration.HarnessConfig{DelegationToken: "trusted", ReportOnly: true}},
		{chat, integration.HarnessConfig{ConfirmationOnly: true}},
	} {
		if got := chatScheduleClock(mode.work, mode.cfg, first); got != "" {
			t.Fatalf("unrelated mode received the clock: %s", got)
		}
	}
}

func TestScheduleClockUsesTrustedPlatformTimezone(t *testing.T) {
	cfg := integration.HarnessConfig{DelegationToken: "trusted", ScheduleTimezone: "America/New_York"}
	chat := repository.Work{Mode: "chat"}
	cases := []struct {
		month time.Month
		want  string
	}{{time.January, "2026-01-01T23:00-05:00"}, {time.July, "2026-07-02T00:00-04:00"}}
	for _, tc := range cases {
		got := chatScheduleClock(chat, cfg, time.Date(2026, tc.month, 2, 4, 0, 0, 0, time.UTC))
		if !strings.Contains(got, tc.want) || !strings.Contains(got, "默认时区 America/New_York") {
			t.Fatal(got)
		}
	}
}

func TestTaskCardPromptShowsBusinessSpaceOnlyFromTrustedTriggerFacts(t *testing.T) {
	normal := integration.HarnessConfig{CardContext: `{"task_id":"existing-task","title":"work"}`}
	trigger := integration.HarnessConfig{CardContext: `{"task_id":"trigger-task","task_space_id":"business-space"}`}
	work := repository.Work{Mode: "task", TaskSpaceID: "internal-handoff-group"}
	plain := renderPromptInput(work, normal, repository.Input{Text: "new input"})
	if strings.Contains(plain, "Space") || strings.Contains(plain, "internal-handoff-group") || strings.Contains(plain, "task_space_history_list_tasks") {
		t.Fatalf("internal grouping in normal prompt: %s", plain)
	}
	denied := renderPromptInput(work, trigger, repository.Input{Text: "new input"})
	if !strings.Contains(denied, "business-space") || strings.Contains(denied, "task_space_history_list_tasks") {
		t.Fatalf("missing trigger scope or leaked history tool: %s", denied)
	}
	trigger.TaskSpaceHistoryToken = "test-token-must-not-be-rendered"
	granted := renderPromptInput(work, trigger, repository.Input{Text: "new input"})
	if !strings.Contains(granted, "task_space_history_list_tasks") || !strings.Contains(granted, "可以有多张相关但独立") || strings.Contains(granted, trigger.TaskSpaceHistoryToken) {
		t.Fatalf("wrong authorized history guidance: %s", granted)
	}
}

func TestOpeningTriggerRequirementsComeFromTaskCardSnapshot(t *testing.T) {
	const id = "trigger-task"
	const requirements = `本次事件
{"file":"webhook-fixture.body"}
核对事件`
	snapshot, err := json.Marshal(map[string]string{
		"task_id": id, "task_space_id": "business-space", "requirements": requirements,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := "[系统消息]" + requirements
	for _, tc := range []struct {
		name, task, snapshot, principal, input string
		seq                                    int
		omit                                   bool
	}{
		{"first", id, string(snapshot), "trigger", body, 1, true},
		{"followup", id, string(snapshot), "trigger", body, 2, false},
		{"web", id, string(snapshot), "web", body, 1, false},
		{"extra input", id, string(snapshot), "trigger", body + "\n附件: reference", 1, false},
		{"edited requirements", id, string(snapshot), "trigger", body + "（上个版本）", 1, false},
		{"other card", "other-task", string(snapshot), "trigger", body, 1, false},
		{"no snapshot", id, "", "trigger", body, 1, false},
		{"invalid snapshot", id, "{", "trigger", body, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := renderPromptInput(repository.Work{Mode: "task", TaskID: tc.task},
				integration.HarnessConfig{CardContext: tc.snapshot},
				repository.Input{Text: tc.input, PrincipalType: tc.principal, Seq: int64(tc.seq)})
			if strings.Contains(got, tc.input) == tc.omit {
				t.Fatalf("unexpected opening input: %q", got)
			}
			if tc.snapshot != "" && !strings.Contains(got, tc.snapshot) {
				t.Fatal("missing task card snapshot")
			}
		})
	}
}
