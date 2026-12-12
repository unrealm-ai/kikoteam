// Package builtin holds the generated, project-relative Builtin MCP catalog.
package builtin

import (
	_ "embed"
	"encoding/json"

	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

// Catalog is generated with node dist/catalog.js --all from builtin-mcp.
//
//go:embed catalog.json
var Catalog json.RawMessage

// CodexCatalog keeps the shared Runner definitions byte-for-byte and replaces
// only edit in the CX-facing catalogue. The Pi-only generated snapshot stays
// unchanged, including when discovery happens before the Runner starts.
func CodexCatalog() json.RawMessage {
	var catalog struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(Catalog, &catalog); err != nil {
		panic(err)
	}
	for i, raw := range catalog.Tools {
		var spec struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &spec); err != nil {
			panic(err)
		}
		if spec.Name == "edit" {
			catalog.Tools[i] = toolcontract.MustWireJSON("apply_patch", false)
		}
	}
	result, err := json.Marshal(catalog)
	if err != nil {
		panic(err)
	}
	return result
}
