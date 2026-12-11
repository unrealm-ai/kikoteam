package codexlab

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Explicit opt-in: this exercises the user's existing local Codex sign-in.
// Only synthetic prompt data is sent; no tools or project files are attached.
func TestAppServerLocalRenderedPrompt(t *testing.T) {
	if os.Getenv("KIKO_TEST_LOCAL_CODEX_PROMPT") != "1" {
		t.Skip("isolated signed-in host App Server not selected")
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	const marker = "KIKO_PROMPT_PARITY_OK"
	system := prompts.EmployeeIdentity(prompts.Identity{Name: "Synthetic fixture", Role: "Echo verification markers only."}) + "\n\n" + prompts.ChatPolicy(false)
	system += "\n\n" + (harness.TurnContext{ChatClock: prompts.ChatClock("2026-12-11T22:30:00+08:00", "Asia/Shanghai")}).Reminder(false, false)
	client, err := Start(ctx, "gpt-6.2-sol", t.TempDir(), system, "", nil, Provider{Protocol: "codex_local", Ephemeral: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	var text strings.Builder
	_, err = client.RunTurn(ctx, "这是一条合成测试。不要查资料或使用工具，只回复这个校验标记："+marker, nil, func(e harness.Event) {
		if e.Kind == harness.AssistantMessage && !e.Commentary {
			text.WriteString(e.Text)
		}
	})
	if err != nil || strings.TrimSpace(text.String()) != marker {
		t.Fatalf("local rendered prompt: marker=%t, err=%v", strings.TrimSpace(text.String()) == marker, err)
	}
}
