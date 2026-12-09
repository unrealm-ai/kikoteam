// Package builtin holds the generated, project-relative Builtin MCP catalog.
package builtin

import (
	_ "embed"
	"encoding/json"
)

// Catalog is generated with node dist/catalog.js --all from builtin-mcp.
//
//go:embed catalog.json
var Catalog json.RawMessage
