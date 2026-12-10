package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
)

type commandResult struct {
	data json.RawMessage
	err  error
}

type inputAck struct {
	Disposition string `json:"disposition"`
}

type State = harness.State

func (c *Client) GetState(ctx context.Context) (State, error) {
	data, err := c.call(ctx, "get_state", nil)
	var state struct {
		SessionID           string `json:"sessionId"`
		SessionFile         string `json:"sessionFile"`
		IsStreaming         bool   `json:"isStreaming"`
		PendingMessageCount int    `json:"pendingMessageCount"`
	}
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	return State{SessionID: state.SessionID, SessionFile: state.SessionFile,
		IsStreaming: state.IsStreaming, PendingMessageCount: state.PendingMessageCount}, err
}

// Abort acknowledges the native command; the Prompt owner still waits for
// agent_settled. Clearing queues prevents accepted follow-ups from running next.
func (c *Client) Abort(ctx context.Context) error {
	if err := c.ClearQueue(ctx); err != nil {
		return err
	}
	_, err := c.call(ctx, "abort", nil)
	return err
}

// Prompt owns the event stream until Pi has settled, not merely acknowledged input.
// Other callers may submit steering/follow-up commands while this owner drains events.
func (c *Client) Prompt(ctx context.Context, text string, onAccepted func(), onUpdate func(Update)) (string, error) {
	if !c.promptMu.TryLock() {
		return "", errors.New("pi prompt already active")
	}
	defer c.promptMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.active = true
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.active = false; c.mu.Unlock() }()
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan commandResult, 1)
	go func() {
		data, err := c.call(requestCtx, "prompt", map[string]any{"message": text})
		result <- commandResult{data, err}
	}()
	return c.waitPrompt(ctx, result, onAccepted, onUpdate)
}

func (c *Client) waitPrompt(ctx context.Context, result <-chan commandResult, onAccepted func(), onUpdate func(Update)) (string, error) {
	accepted, settled, aborted := false, false, false
	lastStop := ""
	for {
		if accepted && settled {
			return promptOutcome(lastStop, aborted)
		}
		select {
		case r := <-result:
			if r.err != nil {
				if ctx.Err() != nil {
					return c.cancelPrompt(ctx, onUpdate)
				}
				return "", r.err
			}
			var ack inputAck
			if json.Unmarshal(r.data, &ack) != nil {
				return "", errors.Join(errors.New("invalid Pi prompt acknowledgement"), c.Close())
			}
			switch ack.Disposition {
			case "started", "handled":
				if onAccepted != nil {
					onAccepted()
				}
				if ack.Disposition == "handled" {
					return "handled", nil
				}
				accepted = true
			case "queued":
				return "", errors.Join(errors.New("unexpected queued starting prompt"), c.Close())
			default:
				return "", errors.Join(errors.New("unknown Pi prompt disposition"), c.Close())
			}
		case u := <-c.updates:
			onUpdate(u)
			if u["type"] == "message_end" {
				if m, ok := u["message"].(map[string]any); ok && m["role"] == "assistant" {
					lastStop, _ = m["stopReason"].(string)
				}
			}
			if u["type"] == "agent_settled" {
				settled = true
				aborted, _ = u["aborted"].(bool)
			}
		case <-ctx.Done():
			return c.cancelPrompt(ctx, onUpdate)
		case <-c.readDone:
			for {
				select {
				case u := <-c.updates:
					onUpdate(u)
				default:
					return "", c.readErr
				}
			}
		case <-c.closing:
			return "", errors.New("pi closed during prompt")
		}
	}
}

// ErrToolBatchSettled distinguishes Pi ending after tool results from a
// completed assistant reply. A platform tool must prove its own boundary.
var ErrToolBatchSettled = harness.ErrTerminalToolBatch

var (
	ErrPromptAborted   = harness.ErrTurnAborted
	ErrPromptTruncated = harness.ErrOutputTruncated
	ErrPromptModel     = harness.ErrModelFailed
)

func promptOutcome(stop string, aborted bool) (string, error) {
	if aborted || stop == "aborted" {
		return "cancelled", ErrPromptAborted
	}
	switch stop {
	case "stop":
		return "end_turn", nil
	case "toolUse":
		return "tool_batch_end", ErrToolBatchSettled
	case "length":
		return "max_tokens", ErrPromptTruncated
	case "error":
		return "", ErrPromptModel
	default:
		return "", fmt.Errorf("pi settled without a final assistant result (%s)", stop)
	}
}

// QueueRemovalUpdate is emitted by the RPC client only, from a successful
// clear_queue reply while the prompt is being canceled. It is not a model event.
const QueueRemovalUpdate = "kiko_native_queue_removed"

func (c *Client) cancelPrompt(ctx context.Context, onUpdate func(Update)) (string, error) {
	// Retire this process even after abort settles: cancellation can race with
	// prompt preflight, whose acceptance may not yet have reached the caller.
	defer func() { _ = c.Close() }() //nolint:errcheck // Cancellation result already fails; retirement is mandatory.
	// A cancelled command wait is not evidence that execution stopped. Abort has
	// no request ID here: only agent_settled (or process death) releases the owner.
	// A failed/late RPC response gives no proof of which inputs were removed.
	// Continue with abort even if the short evidence probe did not answer.
	probe, stopProbe := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	pending, err := c.TakeQueue(probe)
	stopProbe()
	if err == nil && len(pending) != 0 && onUpdate != nil {
		onUpdate(Update{"type": QueueRemovalUpdate, "steering": pending})
	}
	abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err != nil {
		// Try clearing without waiting for its reply; this has no consumption
		// evidence but preserves the abort ordering of the old RPC path.
		_ = c.sendCommand(abortCtx, map[string]any{"type": "clear_queue"})
	}
	if err := c.sendCommand(abortCtx, map[string]any{"type": "abort"}); err != nil {
		return "cancelled", errors.Join(ctx.Err(), err)
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case u := <-c.updates:
			onUpdate(u)
			if u["type"] == "agent_settled" {
				return "cancelled", ctx.Err()
			}
		case <-c.readDone:
			return "cancelled", errors.Join(ctx.Err(), c.readErr)
		case <-timer.C:
			return "cancelled", errors.Join(ctx.Err(), c.Close())
		case <-c.closing:
			return "cancelled", ctx.Err()
		}
	}
}

// Steer queues native user input; success is acknowledgement, not consumption.
func (c *Client) Steer(ctx context.Context, text string) (string, error) {
	data, err := c.call(ctx, "steer", map[string]any{"message": text})
	if err != nil {
		return "", err
	}
	var ack inputAck
	if json.Unmarshal(data, &ack) != nil || (ack.Disposition != "queued" && ack.Disposition != "handled") {
		return "", errors.New("invalid Pi steer acknowledgement")
	}
	return ack.Disposition, nil
}

// FollowUp uses Pi's in-memory queue, not the platform's durable Input queue.
func (c *Client) FollowUp(ctx context.Context, text string) error {
	_, err := c.call(ctx, "follow_up", map[string]any{"message": text})
	return err
}
func (c *Client) ClearQueue(ctx context.Context) error {
	_, err := c.TakeQueue(ctx)
	return err
}

// TakeQueue clears both queues and returns only the removed steering messages.
func (c *Client) TakeQueue(ctx context.Context) ([]string, error) {
	data, err := c.call(ctx, "clear_queue", nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Steering []string `json:"steering"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result.Steering, nil
}
func (c *Client) SetQueueMode(ctx context.Context, queue, mode string) error {
	if queue != "steering" && queue != "follow_up" {
		return errors.New("invalid Pi queue")
	}
	if mode != "all" && mode != "one-at-a-time" {
		return errors.New("invalid Pi queue mode")
	}
	_, err := c.call(ctx, "set_"+queue+"_mode", map[string]any{"mode": mode})
	return err
}
