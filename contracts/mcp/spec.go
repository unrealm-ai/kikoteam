// Package mcp reads the checked-in input contracts for KIKO-owned tools.
package mcp

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed *.json
var contracts embed.FS

type Definition struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

type authored struct {
	Description string          `json:"description"`
	TaskBinding string          `json:"taskBinding"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

const currentTask = "current_task"

// Load returns the fixed chat or task projection. Scope is selected by
// the registering server, never by a model call or a task-card flag.
func Load(name string, task bool) (Definition, error) {
	var spec authored
	raw, err := contracts.ReadFile(name + ".json")
	if err != nil {
		return Definition{}, err
	}
	if err = json.Unmarshal(raw, &spec); err != nil {
		return Definition{}, err
	}
	var shape map[string]json.RawMessage
	if spec.Description == "" || json.Unmarshal(spec.InputSchema, &shape) != nil || string(shape["type"]) != `"object"` {
		return Definition{}, fmt.Errorf("invalid tool contract %s", name)
	}
	if spec.TaskBinding != "" {
		if spec.TaskBinding != currentTask {
			return Definition{}, fmt.Errorf("unknown task binding for %s", name)
		}
		var props map[string]json.RawMessage
		if err = json.Unmarshal(shape["properties"], &props); err != nil || props["task_id"] == nil {
			return Definition{}, fmt.Errorf("missing task_id in tool contract %s", name)
		}
		if task {
			delete(props, "task_id")
			projected, err := json.Marshal(props)
			if err != nil {
				return Definition{}, err
			}
			shape["properties"] = projected
			if raw := shape["required"]; raw != nil {
				var required []string
				if err = json.Unmarshal(raw, &required); err != nil {
					return Definition{}, err
				}
				required = slices.DeleteFunc(required, func(s string) bool { return s == "task_id" })
				projected, err = json.Marshal(required)
				if err != nil {
					return Definition{}, err
				}
				shape["required"] = projected
			}
			spec.InputSchema, err = json.Marshal(shape)
			if err != nil {
				return Definition{}, err
			}
		}
	}
	return Definition{Name: name, Description: spec.Description, InputSchema: spec.InputSchema}, nil
}
