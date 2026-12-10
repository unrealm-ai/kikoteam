package harness

import (
	"context"
	"errors"
	"time"
)

var (
	ErrSteerNotAdmitted  = errors.New("native harness did not admit the steering input")
	ErrTurnAborted       = errors.New("execution aborted")
	ErrInputRejected     = errors.New("native command rejected")
	ErrOutputTruncated   = errors.New("model output truncated")
	ErrModelFailed       = errors.New("model execution failed")
	ErrTerminalToolBatch = errors.New("native turn settled after a terminal tool batch")
)

// Client controls one native conversation. Acceptance acknowledges the root
// input; only a UserMessage event can prove that a steered message was consumed.
type Client interface {
	SessionID() string
	Alive() bool
	Close() error
	GetState(context.Context) (State, error)
	Steer(context.Context, string) (string, error)
	TakeQueue(context.Context) ([]string, error)
	Confirm(context.Context, string, bool) error
	RunTurn(context.Context, string, func(), func(Event)) (string, error)
}

type State struct {
	SessionID           string
	SessionFile         string
	IsStreaming         bool
	PendingMessageCount int
}

type EventKind uint8

const (
	AssistantDelta EventKind = iota + 1
	AssistantMessage
	UserMessage
	ToolStarted
	ToolUpdated
	ToolFinished
	TurnSettled
	SteeringRemoved
	NativeConfirmation
	SetupFailed
)

type Event struct {
	Kind EventKind
	Text string
	// Root and steered user messages are matched only on exact text.
	UserTextKnown     bool
	Interrupted       bool
	Commentary        bool
	ContinuesWithTool bool
	Tool              ToolEvent
	RemovedSteering   []string
	Confirmation      Confirmation
}
type ToolEvent struct {
	ID, Name                                   string
	Failed, NameKnown                          bool
	Args, Result, PartialResult                any
	ArgsKnown, ResultKnown, PartialResultKnown bool
}
type Confirmation struct {
	ID, Title, Message       string
	TitleKnown, MessageKnown bool
	TimeoutMillis            float64
}

// StartupTimings reports optional native startup measurements.
type StartupTimings struct {
	Config, History, Spawn, RPCState, SessionMetadata time.Duration
}
