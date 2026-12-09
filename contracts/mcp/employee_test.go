package mcp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEmployeeContractCapabilityProfiles(t *testing.T) {
	for name, hidden := range map[string][]string{
		"get_employee":            {"employee_id"},
		"list_employee_resources": {"employee_id", "purpose"},
		"update_employee":         {"employee_id"},
	} {
		t.Run(name, func(t *testing.T) {
			assistant, err := LoadEmployee(name, true)
			if err != nil {
				t.Fatal(err)
			}
			self, err := LoadEmployee(name, false)
			if err != nil {
				t.Fatal(err)
			}
			if self.Description == "" || self.Description == assistant.Description {
				t.Fatal("missing distinct self-service description")
			}
			var fullSchema, selfSchema map[string]any
			if err := json.Unmarshal(assistant.InputSchema, &fullSchema); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(self.InputSchema, &selfSchema); err != nil {
				t.Fatal(err)
			}
			props, ok := fullSchema["properties"].(map[string]any)
			if !ok {
				t.Fatal("missing full profile properties")
			}
			for _, key := range hidden {
				if _, exists := props[key]; !exists {
					t.Fatalf("full profile missing %s", key)
				}
				delete(props, key)
			}
			if !reflect.DeepEqual(fullSchema, selfSchema) {
				t.Fatal("self-service schema changes more than its explicit optional fields")
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(MustWireJSON(name, false), &wire); err != nil {
				t.Fatal(err)
			}
			if len(wire) != 3 || wire["name"] == nil || wire["description"] == nil || wire["inputSchema"] == nil {
				t.Fatalf("unexpected fields in MCP wire definition: %v", wire)
			}
		})
	}
}
