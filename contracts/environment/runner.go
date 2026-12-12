package environment

import "path/filepath"

const (
	ContainerPort = "18081"
	RunnerBinary  = "/opt/kikoteam/sandbox-runner/bin/sandbox-runner"
	BuiltinScript = "/opt/kikoteam/sandbox-runner/builtin-mcp/dist/http-main.js"
)

// Launch bootstraps one Runner instance.
type Launch struct {
	BackendURL         string `json:"backend_url"`
	ConfigToken        string `json:"config_token"`
	ManagementToken    string `json:"management_token"`
	EnvironmentID      string `json:"environment_id"`
	Mode               string `json:"sandbox_mode"`
	EngineID           string `json:"engine_id"`
	Root               string `json:"root"`
	Builtin            string `json:"builtin"`
	InstanceGeneration int64  `json:"instance_generation,string"`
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

func RunnerSessionsDir(root, workspace, environmentID string) string {
	return filepath.Join(root, "workspaces", workspace, "environments", environmentID, "sessions")
}

func RunnerSessionDir(root, workspace, environmentID, sessionID string) string {
	return filepath.Join(RunnerSessionsDir(root, workspace, environmentID), sessionID, "runner")
}
