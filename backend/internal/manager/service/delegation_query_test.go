package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestModelTaskMessagePaginationPreservesOversizedContent(t *testing.T) {
	const prefix = "原文："
	text := strings.Repeat(prefix+"<>&\n💬", 2500)
	event := func(seq, text string) json.RawMessage {
		t.Helper()
		body, err := json.Marshal(map[string]any{"type": "agent.message", "seq": seq, "message_id": NewID(), "status": "completed", "stop_revision": "private", "content": []any{map[string]string{"type": "text", "text": text}}})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	events := []json.RawMessage{event("4", text), event("7", "第二条")}
	var got strings.Builder
	var offset, after int64
	for i := 0; i < 12; i++ {
		if after == 4 {
			events = events[len(events)-1:]
		}
		msgs, nextOffset, nextAfter, more, err := projectModelMessages(events, 1, offset, after)
		if err != nil || len(msgs) != 1 {
			t.Fatalf("page %d: %v %v", i, msgs, err)
		}
		msg := msgs[0]
		raw, err := json.Marshal(msgs)
		if err != nil || len(raw) > modelTaskMessageBytes || strings.Contains(string(raw), "stop_revision") {
			t.Fatalf("page %d invalid budget/projection: %d %v", i, len(raw), err)
		}
		if msg.Continued != (offset > 0) || msg.Continues != (nextOffset > 0) {
			t.Fatalf("page %d incorrect continuation flags: %v", i, msg)
		}
		got.WriteString(msg.Text)
		if !more {
			if got.String() != text+"第二条" || nextAfter != 7 {
				t.Fatal("paginated stream was lost, duplicated, or out of order")
			}
			return
		}
		offset, after = nextOffset, nextAfter
	}
	t.Fatal("pagination did not finish")
}

func TestModelTaskResultProjectsNoPrivateActionOrConfiguration(t *testing.T) {
	title := strings.Repeat("<", 2000)
	task := Session{Title: &title, ID: "private session", WorkspaceID: "private workspace", CreatedBy: "private creator", Configuration: Configuration{Instruction: "private instruction"}, Execution: Execution{State: "running", RequiredActions: []RequiredAction{{Type: "human_confirmation", RequestID: "request", Title: "private title", Message: "private question"}}}}
	got := newModelTaskResult(task)
	body, err := json.Marshal(got)
	if err != nil || strings.Contains(string(body), "private ") {
		t.Fatalf("invalid projection %s %v", body, err)
	}
	if got.Execution.RequiredActions[0].RequestID != "request" || len(got.Title) == len(title) || len(body) > 1024 {
		t.Fatal("projection lost action identity or failed to bound title")
	}
}
