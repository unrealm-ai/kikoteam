package runtime

import (
	"context"
	"os"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

// preparedSession combines the shared assembly with the Pi projection data.
// Codex only accepts SessionConfig plus common turn context and grants.
type preparedSession struct {
	harness.SessionConfig
	TurnContext           harness.TurnContext
	TaskSpaceHistory      harness.AuthorizedRoute
	Lifetime              *os.File
	Directory             string
	RuntimeDirectory      string
	PiCommand             string
	Launcher              string
	PiSkillPaths          []string
	SkillCatalogue        string
	PlanOnly              bool
	HumanToolsExtension   string
	HumanTools            pi.HumanToolsConfig
	WorkMCPRole           string
	PolicyExtension       string
	Policy                any
	TurnCapabilityPlugins any
	Environment           map[string]string
}

func (c preparedSession) piConfig() pi.Config {
	human := c.HumanTools
	human.TurnContext = c.TurnContext
	return pi.Config{
		Lifetime: c.Lifetime, Directory: c.Directory, RuntimeDirectory: c.RuntimeDirectory,
		PiCommand: c.PiCommand, Launcher: c.Launcher, Instruction: c.Instruction,
		Model: c.Model, Chat: c.Chat, ChatPromptManaged: c.ChatPromptManaged,
		MCP: c.MCP, ChatMCP: c.ChatMCP, RelayServers: c.RelayServers, RelayHeaders: c.RelayHeaders,
		Skills: c.PiSkillPaths, SkillCatalogue: c.SkillCatalogue, PlanOnly: c.PlanOnly,
		HumanToolsExtension: c.HumanToolsExtension, HumanTools: human,
		WorkMCPRole: c.WorkMCPRole, PolicyExtension: c.PolicyExtension, Policy: c.Policy,
		TurnCapabilityPlugins: c.TurnCapabilityPlugins, Environment: c.Environment,
	}
}

func planPi(config pi.Config, signature string, lane groupNativeLane) turnLaunch {
	out := turnLaunch{
		signature: signature, nativeRuntimeDirectory: config.RuntimeDirectory,
		prepareCredentials: config.PrepareHumanTools,
		humanBoundary:      config.HumanTools.Token != "" || config.HumanTools.CardConfirmationToken != "",
		workBoundary:       config.HumanTools.WorkToken != "" || config.HumanTools.CardConfirmationToken != "",
		start: func(ctx context.Context, native string, timings *harness.StartupTimings) (harness.Client, error) {
			c, err := pi.StartObserved(ctx, config, native, timings)
			if err != nil {
				return nil, err
			}
			return c, nil
		},
	}
	if lane.persistent {
		out.resolveNative = func(string) (string, error) { return groupNativeRecord(config.Directory, "") }
	}
	return out
}
