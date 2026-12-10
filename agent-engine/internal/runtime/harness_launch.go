package runtime

import (
	"context"
	"errors"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

type launchOptions struct {
	discoverBeforeTurn bool // Configure the Runner proxy before native tool discovery.
	perTurnConnection  bool // Retire the native connection when this turn's tool routes expire.
	persistGroupNative bool // The adapter maintains a per-grant index instead of using a named history file.
}

func harnessOptions(name string) launchOptions {
	if name == "codex" {
		return launchOptions{discoverBeforeTurn: true, perTurnConnection: true, persistGroupNative: true}
	}
	return launchOptions{}
}

type turnLaunch struct {
	signature                   string
	nativeRuntimeDirectory      string
	prepareCredentials          func() error
	resolveNative               func(string) (string, error)
	start                       func(context.Context, string, *harness.StartupTimings) (harness.Client, error)
	humanBoundary, workBoundary bool
	allowCommentary             bool
}

type nativeSessionRecord interface {
	persistNativeReference() error
}

func validateHarness(cfg integration.HarnessConfig) error {
	switch cfg.Configuration.Harness {
	case "codex":
		if cfg.Configuration.Protocol != "codex_local" && cfg.Configuration.Protocol != "openai_responses" {
			return errors.New("model protocol incompatible with Codex")
		}
	case "", "pi": // Empty value is compatible with legacy Pi configuration.
		if cfg.Configuration.Protocol == "codex_local" {
			return errors.New("local Codex model cannot execute in Pi")
		}
	default:
		return errors.New("unsupported harness")
	}
	return nil
}

func (w *Worker) planHarness(current repository.Work, turn repository.Turn, cfg integration.HarnessConfig, endpoint *integration.Endpoint,
	config preparedSession, signature string, lane groupNativeLane) (turnLaunch, error) {
	if cfg.Configuration.Harness == "codex" {
		return w.planCodex(current, turn, cfg, endpoint, config.SessionConfig, config.TurnContext, config.TaskSpaceHistory, config.RuntimeDirectory, lane)
	}
	return planPi(config.piConfig(), signature, lane), nil
}

// A native transport may provide authoritative receipts separately from the
// model-facing tool stream. This is optional and scoped to the current turn.
type nativeToolSettler interface {
	settleTools(context.Context) (toolSettlement, error)
}

type toolSettlement struct {
	humanRequest, workBoundary      string
	humanUnresolved, workUnresolved bool
}
