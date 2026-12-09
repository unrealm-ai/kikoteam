// Package humanconfirmation owns the registered MCP tool catalogue and its order.
package humanconfirmation

import (
	"encoding/json"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

var Tools = buildCatalog()

func buildCatalog() []byte {
	data, err := json.Marshal(map[string]json.RawMessage{
		"chat": toolcontract.MustCatalogJSON(false, "task_card_confirmation_list", "task_card_confirmation_answer", "task_card_confirmation_receipt"),
		"task": toolcontract.MustCatalogJSON(false, "task_card_confirmation_list_candidates"),
	})
	if err != nil {
		panic(err)
	}
	return data
}
