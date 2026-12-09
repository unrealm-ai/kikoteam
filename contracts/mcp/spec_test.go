package mcp

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestFixedTaskProjection(t *testing.T) {
	for _, name := range []string{"task_card_confirmation_request", "generate_video", "file_materialize",
		"task_card_get", "task_card_submit_result", "task_card_update_progress", "save_artifact_to_task_card",
		"task_card_handoff", "task_card_list_eligible_employees", "task_card_confirmation_replace"} {
		t.Run(name, func(t *testing.T) {
			read := func(task bool) (Definition, map[string]any) {
				t.Helper()
				spec, err := Load(name, task)
				if err != nil {
					t.Fatal(err)
				}
				var shape map[string]any
				if err = json.Unmarshal(spec.InputSchema, &shape); err != nil {
					t.Fatal(err)
				}
				return spec, shape
			}
			chat, base := read(false)
			task, projected := read(true)
			if chat.Name != name || chat.Description != task.Description || bytes.Contains(task.InputSchema, []byte(`"task_id"`)) || bytes.Contains(chat.InputSchema, []byte(`"taskBinding"`)) {
				t.Fatal("runtime metadata leaked or task contract diverged")
			}
			props := base["properties"].(map[string]any)
			if props["task_id"] == nil {
				t.Fatal("chat contract lost task_id")
			}
			delete(props, "task_id")
			req := base["required"].([]any)
			base["required"] = slices.DeleteFunc(req, func(x any) bool { return x == "task_id" })
			if !reflect.DeepEqual(base, projected) {
				t.Fatal("task projection changed more than task_id")
			}
		})
	}
}
