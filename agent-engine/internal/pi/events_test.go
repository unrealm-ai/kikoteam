package pi

import (
	"testing"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
)

func TestProjectTurnEvidenceAndToolReceipts(t *testing.T) {
	f := func(update Update, kind harness.EventKind) harness.Event {
		t.Helper()
		e, ok := ProjectUpdate(update)
		if !ok || e.Kind != kind {
			t.Fatalf("unexpected event: %#v", e)
		}
		return e
	}
	m := f(Update{"type": "message_end", "message": map[string]any{"role": "assistant",
		"content": []any{map[string]any{"type": "text", "text": "working"}, map[string]any{"type": "toolCall"}},
	}}, harness.AssistantMessage)
	if m.Text != "working" || !m.ContinuesWithTool || m.Commentary || m.Interrupted {
		t.Fatalf("native reply lost its continuation: %#v", m)
	}
	mixed := f(Update{"type": "message_end", "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "text", "text": "exact"}, map[string]any{"type": "image"}},
	}}, harness.UserMessage)
	if mixed.UserTextKnown {
		t.Fatal("mixed native user content must not be used as steering proof")
	}
	removed := f(Update{"type": QueueRemovalUpdate, "steering": []string{"unconsumed"}}, harness.SteeringRemoved)
	if len(removed.RemovedSteering) != 1 || removed.RemovedSteering[0] != "unconsumed" {
		t.Fatalf("lost the exact queue removal evidence: %#v", removed)
	}
	result := f(Update{"type": "tool_execution_end", "toolCallId": "id", "toolName": "work_item_handoff",
		"result": map[string]any{"details": map[string]any{"work_boundary_id": "receipt"}},
	}, harness.ToolFinished)
	if !result.Tool.ResultKnown || result.Tool.Failed || result.Tool.ID != "id" ||
		result.Tool.Result.(map[string]any)["details"].(map[string]any)["work_boundary_id"] != "receipt" {
		t.Fatalf("lost the actual handoff receipt: %#v", result)
	}
}
