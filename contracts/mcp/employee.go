package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
)

type employeeSelf struct {
	Description    string   `json:"description"`
	OmitProperties []string `json:"omitProperties"`
}

// LoadEmployee preserves the two existing employee-management capability
// profiles. The server selects the profile from the authenticated capability,
// not from model inputs. Ordinary employees cannot select a different employee.
func LoadEmployee(name string, assistant bool) (Definition, error) {
	def, err := Load(name, false)
	if err != nil || assistant {
		return def, err
	}
	raw, err := contracts.ReadFile(name + ".json")
	if err != nil {
		return Definition{}, err
	}
	var source struct {
		EmployeeSelf employeeSelf `json:"employeeSelf"`
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		return Definition{}, err
	}
	profile := source.EmployeeSelf
	if profile.Description == "" || len(profile.OmitProperties) == 0 {
		return Definition{}, fmt.Errorf("tool %s has no self-management profile", name)
	}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(def.InputSchema, &schema); err != nil {
		return Definition{}, err
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(schema["properties"], &properties); err != nil {
		return Definition{}, err
	}
	var required []string
	if r := schema["required"]; r != nil {
		if err := json.Unmarshal(r, &required); err != nil {
			return Definition{}, err
		}
	}
	for _, field := range profile.OmitProperties {
		if _, ok := properties[field]; !ok || slices.Contains(required, field) {
			return Definition{}, fmt.Errorf("invalid omitted property %s for %s", field, name)
		}
		delete(properties, field)
	}
	schema["properties"], err = json.Marshal(properties)
	if err != nil {
		return Definition{}, err
	}
	def.InputSchema, err = json.Marshal(schema)
	def.Description = profile.Description
	return def, err
}
