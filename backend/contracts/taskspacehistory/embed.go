// Package taskspacehistory owns the registered MCP tool catalogue and its order.
package taskspacehistory

import (
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

var Tools = toolcontract.MustCatalogJSON(false, "task_space_history_list_tasks", "task_space_history_get_task", "task_space_history_save_summary")
