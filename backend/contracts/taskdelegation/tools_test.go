package taskdelegation

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestTaskBriefDescriptionsPreserveFullAndIncrementalContracts(t *testing.T) {
	type schema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	var catalog []struct {
		Name        string `json:"name"`
		InputSchema schema `json:"inputSchema"`
	}
	if err := json.Unmarshal(Tools, &catalog); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]schema, len(catalog))
	for _, tool := range catalog {
		byName[tool.Name] = tool.InputSchema
	}
	full := []string{"without omissions or repetition", "what the user explicitly requires or rules out", "latest user-confirmed decisions", "omit superseded or rejected proposals", "keep unchanged requirements", "no fixed sections", "Do not invent requirements, acceptance criteria, or authorization", "Resolve references", "execution assumptions", "原文证据", "relevant user words verbatim", "No separate section is required", "Do not present the assistant's words"}
	incremental := []string{"add, replace, withdraw", "affected prior requirement", "Preserve unchanged requirements", "execution assumptions", "Clarify if the target task", "原文证据", "relevant user words verbatim", "No separate section is required"}
	for _, name := range []string{"create_todo", "create_scheduled_task", "update_scheduled_task"} {
		if !strings.HasPrefix(byName["task_delegation_"+name].Properties["instruction"].Description, byName["task_delegation_create_session"].Properties["instruction"].Description+" ") {
			t.Errorf("%s must share the ordinary full-brief guidance", name)
		}
	}
	if !strings.HasPrefix(byName["task_delegation_supplement_todo"].Properties["instruction"].Description, byName["task_delegation_supplement_task"].Properties["instruction"].Description+" ") {
		t.Error("todo supplements must share the ordinary incremental guidance")
	}
	for _, tc := range []struct {
		name, field string
		required    []string
		style       []string
		phrases     []string
	}{
		{"create_session", "instruction", []string{"instruction"}, full, nil},
		{"create_scheduled_task", "instruction", []string{"instruction", "schedule"}, full, []string{"Put the schedule in schedule", "return as the reminder"}},
		{"create_todo", "instruction", []string{"instruction"}, full, []string{"business deadline", "wait for an explicit start"}},
		{"supplement_task", "instruction", []string{"task_id"}, incremental, nil},
		{"supplement_todo", "instruction", []string{"task_id", "instruction", "expected_version"}, incremental, []string{"appends this change", "do not resend or rewrite", "does not start the todo", "原文证据"}},
		{"update_scheduled_task", "instruction", []string{"schedule_id"}, full, []string{"preserving unchanged requirements", "replaces the entire saved brief for future runs", "Omit it if the work itself is unchanged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := byName["task_delegation_"+tc.name]
			if !slices.Equal(s.Required, tc.required) {
				t.Fatalf("required fields = %v, want %v", s.Required, tc.required)
			}
			d := s.Properties[tc.field].Description
			if strings.Contains(d, "Include the goal, exact target and scope") || strings.Contains(d, "expected deliverable and criteria for completion") {
				t.Fatal("task descriptions must not require a checklist of sections")
			}
			if _, ok := s.Properties["text"]; tc.name == "supplement_task" && ok {
				t.Fatal("ordinary supplement must not expose the old text field")
			}
			for _, phrase := range slices.Concat(tc.style, tc.phrases) {
				if !strings.Contains(d, phrase) {
					t.Errorf("missing guidance %q in %q", phrase, d)
				}
			}
		})
	}
}
