package mcp

import "encoding/json"

type wireDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// MustWireJSON returns only the three model-facing fields. Invalid authored
// definitions are a build-time/programmer error, not a recoverable request.
func MustWireJSON(name string, task bool) json.RawMessage {
	def, err := Load(name, task)
	if err != nil {
		panic(err)
	}
	result, err := json.Marshal(wireDefinition(def))
	if err != nil {
		panic(err)
	}
	return result
}

// MustCatalogJSON materializes an explicitly ordered registration profile.
// Registration owns tool selection; files in the contracts directory are not
// implicitly discovered or made callable.
func MustCatalogJSON(task bool, names ...string) []byte {
	tools := make([]json.RawMessage, 0, len(names))
	for _, name := range names {
		tools = append(tools, MustWireJSON(name, task))
	}
	data, err := json.Marshal(tools)
	if err != nil {
		panic(err)
	}
	return data
}
