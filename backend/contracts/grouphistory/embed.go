// Package grouphistory owns the registered MCP tool catalogue and its order.
package grouphistory

import (
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

var Tools = toolcontract.MustCatalogJSON(false, "group_history_list_contexts", "group_history_read_messages", "group_history_get_query")
