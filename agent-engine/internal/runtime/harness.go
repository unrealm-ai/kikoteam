package runtime

import (
	"context"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

// harnessClient keeps the existing Engine event projection for the laboratory
// adapter. It does not assert that native Pi and Codex events are equivalent.
type harnessClient interface {
	SessionID() string
	Alive() bool
	Close() error
	GetState(context.Context) (pi.State, error)
	Steer(context.Context, string) (string, error)
	TakeQueue(context.Context) ([]string, error)
	Confirm(context.Context, string, bool) error
	Prompt(context.Context, string, func(), func(pi.Update)) (string, error)
}
