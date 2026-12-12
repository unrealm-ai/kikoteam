package environment

import "path/filepath"

const (
	ContainerPort = "18081"
	RunnerBinary  = "/opt/kikoteam/sandbox-runner/bin/sandbox-runner"
	BuiltinScript = "/opt/kikoteam/sandbox-runner/builtin-mcp/dist/http-main.js"
)

// Launch bootstraps one Runner. The native launcher uses the original ID
// spelling for older Runner binaries with strict configuration decoders.
type Launch struct {
	BackendURL         string `json:"backend_url"`
	ConfigToken        string `json:"config_token"`
	ManagementToken    string `json:"management_token"`
	EnvironmentID      string `json:"environment_id,omitempty"`
	LegacyID           string `json:"sandbox_id,omitempty"`
	EngineID           string `json:"engine_id"`
	Root               string `json:"root"`
	Builtin            string `json:"builtin"`
	InstanceGeneration int64  `json:"instance_generation,string,omitempty"`
}

// Callers validate the owner IDs before deriving any host paths.
func ProjectName(conversation, task, session string, legacyTask bool) string {
	if conversation != "" {
		return "conv-" + conversation
	}
	if legacyTask {
		return "task-" + task
	}
	return "session-" + session
}

func ProjectDir(root, workspace, conversation, task, session string, legacyTask bool) string {
	return filepath.Join(root, "workspaces", workspace, "projects", ProjectName(conversation, task, session, legacyTask))
}
