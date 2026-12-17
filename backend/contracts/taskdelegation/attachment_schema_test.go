package taskdelegation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func TestAttachmentSelectionSchema(t *testing.T) {
	var tools []struct {
		Name   string            `json:"name"`
		Schema jsonschema.Schema `json:"inputSchema"`
	}
	if err := json.Unmarshal(Tools, &tools); err != nil {
		t.Fatal(err)
	}
	resolved := make(map[string]*jsonschema.Resolved)
	for i := range tools {
		tool := &tools[i]
		if tool.Name == "task_delegation_supplement_task" {
			for _, branch := range tool.Schema.AnyOf {
				if len(branch.Required) != 1 || len(branch.Properties) != 1 || branch.Properties[branch.Required[0]] == nil {
					t.Fatal("each supplement alternative must constrain only the field it requires")
				}
			}
		}
		schema, err := tool.Schema.Resolve(nil)
		if err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		resolved[tool.Name] = schema
	}
	const taskID = "12a623f1-b371-4d97-98e0-38ae9eda557b"
	const attachmentID = "27c714b0-fdb4-4ce4-89c8-e63058868e5e"
	for _, tc := range []struct {
		name, tool, fields string
		valid              bool
	}{
		{"ordinary with path only", "supplement_task", `,"attachment_paths":["报表.csv"]`, true},
		{"ordinary with ID only", "supplement_task", `,"attachment_ids":["` + attachmentID + `"]`, true},
		{"ordinary with path and empty IDs", "supplement_task", `,"attachment_paths":["报表.csv"],"attachment_ids":[]`, true},
		{"ordinary with empty path only", "supplement_task", `,"attachment_paths":[]`, false},
		{"ordinary with both lists empty", "supplement_task", `,"attachment_ids":[],"attachment_paths":[]`, false},
		{"ordinary with text and empty lists", "supplement_task", `,"user_requirements":"补充要求","attachment_ids":[],"attachment_paths":[]`, true},
		{"ordinary with opt-out only", "supplement_task", `,"source_files_unused":true`, false},
		{"todo with text and empty lists", "task_card_todo_update", `,"instruction":"补充要求","expected_version":"1","files":[]`, true},
		{"todo can add only attachments", "task_card_todo_update", `,"expected_version":"1","files":[{"kind":"project_file","path":"报表.csv"}]`, true},
		{"todo cannot submit no change", "task_card_todo_update", `,"expected_version":"1","files":[]`, false},
		{"todo does not expose ordinary task field", "task_card_todo_update", `,"expected_version":"1","user_requirements":"补充要求"`, false},
		{"ordinary published schema hides old text field", "supplement_task", `,"instruction":"补充要求"`, false},
		{"todo file kind requires matching field", "task_card_todo_update", `,"expected_version":"1","files":[{"kind":"input_attachment","path":"报表.csv"}]`, false},
		{"todo rejects id together with path", "task_card_todo_update", `,"expected_version":"1","files":[{"kind":"project_file","path":"报表.csv","id":"` + attachmentID + `"}]`, false},
		{"todo still requires version", "task_card_todo_update", `,"instruction":"补充要求","files":[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var args map[string]any
			if err := json.Unmarshal([]byte(`{"task_id":"`+taskID+`"`+tc.fields+`}`), &args); err != nil {
				t.Fatal(err)
			}
			name := tc.tool
			if !strings.HasPrefix(name, "task_card_") {
				name = "task_delegation_" + name
			}
			schema := resolved[name]
			if schema == nil {
				t.Fatalf("missing schema %s", name)
			}
			err := schema.Validate(args)
			if (err == nil) != tc.valid {
				t.Fatalf("want valid=%v, got %v", tc.valid, err)
			}
		})
	}
	subSchema := resolved["task_card_send_to_sub_session"]
	if subSchema == nil {
		t.Fatal("missing schema task_card_send_to_sub_session")
	}
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"sub session with message only", `,"message":"补充要求"`, true},
		{"sub session with message and empty files", `,"message":"补充要求","files":[]`, true},
		{"sub session with project file only", `,"files":[{"kind":"project_file","path":"报表.csv"}]`, true},
		{"sub session with input attachment only", `,"files":[{"kind":"input_attachment","id":"` + attachmentID + `"}]`, true},
		{"sub session cannot submit empty files only", `,"files":[]`, false},
		{"sub session cannot submit opt-out only", `,"source_files_unused":true`, false},
		{"sub session rejects mixed id and path", `,"files":[{"kind":"project_file","path":"报表.csv","id":"` + attachmentID + `"}]`, false},
		{"sub session rejects legacy attachment_paths", `,"attachment_paths":["报表.csv"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var args map[string]any
			if err := json.Unmarshal([]byte(`{"sub_session_id":"`+taskID+`"`+tc.fields+`}`), &args); err != nil {
				t.Fatal(err)
			}
			err := subSchema.Validate(args)
			if (err == nil) != tc.valid {
				t.Fatalf("want valid=%v, got %v", tc.valid, err)
			}
		})
	}
}
