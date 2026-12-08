package runtime

import "testing"

func TestIntermediateReplyRequiresNativeContinuation(t *testing.T) {
	text := map[string]any{"type": "text", "text": "我先检查文件"}
	if continuesWithTool(map[string]any{"stopReason": "stop", "content": []any{text}}) {
		t.Fatal("ordinary final text was recognized as intermediate")
	}
	if !continuesWithTool(map[string]any{"stopReason": "toolUse", "content": []any{text}}) {
		t.Fatal("Pi's native continuation was missed")
	}
	if !continuesWithTool(map[string]any{"content": []any{text, map[string]any{"type": "toolCall"}}}) {
		t.Fatal("completed assistant message with a tool block was missed")
	}
	if continuesWithTool(map[string]any{"content": []any{map[string]any{"type": "thinking", "thinking": "toolCall"}}}) {
		t.Fatal("model reasoning was recognized as a typed tool call")
	}
}

func TestIntermediateReplyRemovesOnlyExactRepeatedParagraphs(t *testing.T) {
	sent := map[string]struct{}{"已 回答。": {}}
	if got := uniqueReplyParagraphs("已  回答。\r\n\r\n 视频已生成。\n请查收。\n", sent); got != "视频已生成。\n请查收。" {
		t.Fatalf("got %q", got)
	}
	if got := uniqueReplyParagraphs("已 回答。视频随后会发。", sent); got != "已 回答。视频随后会发。" {
		t.Fatalf("overbroad deduplication: %q", got)
	}
	if got := uniqueReplyParagraphs("已 回答。", sent); got != "" {
		t.Fatalf("exact duplicate persisted: %q", got)
	}
}
