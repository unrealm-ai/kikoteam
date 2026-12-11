package harness

import (
	"strings"
	"testing"
)

func TestReminderVariantsMatchPriorPiAssembly(t *testing.T) {
	for _, clock := range []string{"", "  固定时间  "} {
		for _, instruction := range []string{"", " \n ", "  平台异常 {{content}} \n"} {
			ctx := TurnContext{ChatClock: clock, ChatTurnInstruction: instruction}
			for variant, got := range ctx.PiReminderVariants() {
				body := instruction
				for _, notice := range []struct {
					bit  int
					text string
				}{{1, "部分员工业务工具本轮连接不可用。"}, {2, "本轮助手业务工具连接不可用。"}} {
					if variant&notice.bit == 0 {
						continue
					}
					if body != "" {
						body += "\n"
					}
					body += notice.text
				}
				parts := []string{}
				for _, text := range []string{clock, body} {
					if text = strings.TrimSpace(text); text != "" {
						parts = append(parts, text)
					}
				}
				want := ""
				if len(parts) > 0 {
					want = "<system-reminder>\n" + strings.Join(parts, "\n\n") + "\n</system-reminder>"
				}
				if got != want {
					t.Errorf("variant %d clock=%q instruction=%q:\n got %q\nwant %q", variant, clock, instruction, got, want)
				}
			}
		}
	}
}

func TestPiAndCXRetainTheirExistingWhitespaceRules(t *testing.T) {
	ctx := TurnContext{ChatTurnInstruction: "\ufeffnotice\u0085"}
	if got := ctx.PiReminderVariants()[0]; got != "<system-reminder>\nnotice\u0085\n</system-reminder>" {
		t.Errorf("Pi reminder = %q", got)
	}
	if got := ctx.Reminder(false, false); got != "<system-reminder>\n\ufeffnotice\n</system-reminder>" {
		t.Errorf("CX reminder = %q", got)
	}
}
