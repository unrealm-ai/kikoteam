package harness

import "encoding/json"

// SessionConfig is assembled from the Manager grant and the platform prompt.
// Drivers project the same data into their own native configuration. Internal
// routes and credentials are never part of model-visible tool definitions.
type SessionConfig struct {
	Instruction       string
	Model             Model
	Chat              bool
	ChatPromptManaged bool
	Skills            []Skill
	MCP               map[string]any
	ChatMCP           map[string]ChatMCPServer
	RelayServers      map[string]RelayServer
	RelayHeaders      map[string]map[string]string
}

type Skill struct {
	SkillID     string `json:"skill_id"`
	VersionID   string `json:"version_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
}

// AuthorizedRoute is scoped to the admitted input, not startup identity.
type AuthorizedRoute struct {
	URL, Token, Input string
}

type Model struct {
	Vision   bool   `json:"supports_images,omitempty"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"base_url"`
	ID       string `json:"model_id"`
	Key      string `json:"-"`
}

type RelayServer struct {
	Tools        []MCPDefinition   `json:"tools,omitempty"`
	Revision     string            `json:"revision,omitempty"`
	Timeout      int               `json:"timeout,omitempty"`
	URL          string            `json:"url"`
	ToolExposure map[string]string `json:"toolExposure"`
}

type ChatMCPServer struct {
	SchemaOnly    bool              `json:"schema_only,omitempty"`
	Tools         []MCPDefinition   `json:"tools,omitempty"`
	Revision      string            `json:"revision,omitempty"`
	Timeout       int               `json:"timeout,omitempty"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	RequiredTools []string          `json:"required_tools"`
	Exposure      string            `json:"exposure,omitempty"`
	ToolExposure  map[string]string `json:"tool_exposure,omitempty"`
	Description   string            `json:"description,omitempty"`
}

type MCPDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}
