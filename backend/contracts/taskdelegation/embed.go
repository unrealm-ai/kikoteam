// Package taskdelegation owns the registered MCP tool catalogue and its order.
package taskdelegation

import (
	_ "embed"
	"encoding/json"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

//go:embed names.json
var namesJSON []byte

// Keep the colliding legacy name in its original delegation namespace.
// This read-only variant is not the work-item execution tool.
//
//go:embed legacy_work_item_get_current.json
var legacy []byte

var Tools = buildCatalog()

func buildCatalog() []byte {
	var names []string
	if err := json.Unmarshal(namesJSON, &names); err != nil {
		panic(err)
	}
	definitions := make([]json.RawMessage, 0, len(names))
	for _, name := range names {
		if name == "work_item_get_current" {
			definitions = append(definitions, legacy)
		} else {
			definitions = append(definitions, toolcontract.MustWireJSON(name, false))
		}
	}
	data, err := json.Marshal(definitions)
	if err != nil {
		panic(err)
	}
	return data
}
