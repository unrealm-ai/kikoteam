package codexlab

import (
	"context"
	"testing"
	"time"
)

func TestLabRejectsWithoutOptInOrNonLocalEndpoint(t *testing.T) {
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "synthetic-capability")
	t.Setenv("KIKO_CODEX_ENGINE_LAB", "")
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://127.0.0.1:1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if c, err := Start(ctx, "gpt-6.2-sol", t.TempDir(), "", "", nil); c != nil || err == nil {
		t.Fatal("lab must not start without opt-in")
	}
	t.Setenv("KIKO_CODEX_ENGINE_LAB", "1")
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://192.0.2.1:1")
	if c, err := Start(ctx, "gpt-6.2-sol", t.TempDir(), "", "", nil); c != nil || err == nil {
		t.Fatal("lab must refuse a non-loopback address")
	}
}
func TestProjectMCPItem(t *testing.T) {
	item := map[string]any{"type": "mcpToolCall", "id": "synthetic", "tool": "read", "server": "kiko_runner", "status": "completed", "result": "synthetic result"}
	got := projectItem("item/completed", item)
	if got["type"] != "tool_execution_end" || got["isError"] != false || got["toolCallId"] != "synthetic" {
		t.Fatalf("bad normalized MCP result: %#v", got)
	}
	item["status"] = "failed"
	if got := projectItem("item/completed", item); got["isError"] != true {
		t.Fatalf("failed native result not visible: %#v", got)
	}
}
