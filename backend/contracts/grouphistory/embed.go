// Package grouphistory owns the registered MCP tool catalogue and its order.
package grouphistory

import (
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

var Tools = toolcontract.MustCatalogJSON(false, toolcontract.GroupHistoryTools()...)
