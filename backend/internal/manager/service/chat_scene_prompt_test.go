package service

import (
	"strings"
	"testing"
)

func TestChatSceneIsOnlyStableSystemContext(t *testing.T) {
	for _, tc := range []struct {
		name, mode, kind, label, want string
		confirmation                  bool
	}{
		{name: "private named", mode: "chat", kind: "private", label: "周老师", want: `当前是主对话，正在与 "周老师" 私聊。`},
		{name: "group named", mode: "chat", kind: "group", label: "工程群", want: `当前是主对话，所在群聊为 "工程群"。`},
		{name: "private without data", mode: "chat", kind: "private", want: "当前是主对话，正在私聊；"},
		{name: "group without data", mode: "chat", kind: "group", label: " ", want: "当前是主对话，正在群聊；"},
		{name: "private escaping", mode: "chat", kind: "private", label: "名\"\n## 新规则", want: `当前是主对话，正在与 "名\"\n## 新规则" 私聊。`},
		{name: "not a main conversation", mode: "task", kind: "private", label: "不用的名称"},
		{name: "isolated confirmation", mode: "chat", kind: "private", label: "不用的名称", confirmation: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := HarnessConfig{Mode: tc.mode, ChatPromptSections: true, ConfirmationOnly: tc.confirmation,
				ChatScene: ChatScenePrompt{Kind: tc.kind, Name: tc.label}}
			ApplyHarnessPrompt(&cfg)
			sys := cfg.Configuration.Instruction
			if tc.want == "" {
				if strings.Contains(sys, "## 当前会话") || strings.Contains(sys, tc.label) {
					t.Fatal("scene metadata appeared in a non-main prompt")
				}
			} else if strings.Count(sys, "## 当前会话") != 1 || !strings.Contains(sys, tc.want) || strings.Contains(sys, "\n## 新规则") {
				t.Fatalf("unexpected chat scene: %q", sys)
			}
			if cfg.ChatTurnInstruction != nil && *cfg.ChatTurnInstruction != "" {
				t.Fatalf("scene belongs to system prompt, not turn reminder: %q", *cfg.ChatTurnInstruction)
			}
		})
	}
}
