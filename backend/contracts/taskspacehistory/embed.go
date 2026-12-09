// Package taskspacehistory owns the registered MCP tool catalogue and its order.
package taskspacehistory

import (
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

var Tools = toolcontract.MustCatalogJSON(false, toolcontract.TaskSpaceHistoryTools()...)
