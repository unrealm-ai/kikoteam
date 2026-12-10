package pi

import (
	"context"
	"strings"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
)

var _ harness.Client = (*Client)(nil)

// RunTurn translates native Pi RPC updates once, at the Engine boundary.
func (c *Client) RunTurn(ctx context.Context, text string, accepted func(), event func(harness.Event)) (string, error) {
	return c.Prompt(ctx, text, accepted, func(u Update) {
		if e, ok := ProjectUpdate(u); ok && event != nil {
			event(e)
		}
	})
}

func ProjectUpdate(u Update) (e harness.Event, ok bool) {
	switch u["type"] {
	case "message_update":
		delta, _ := u["assistantMessageEvent"].(map[string]any)
		switch delta["type"] {
		case "text_delta":
			e.Text, _ = delta["delta"].(string)
		case "thinking_delta", "toolcall_delta":
		default:
			return e, false
		}
		e.Kind = harness.AssistantDelta
	case "message_end":
		return projectMessage(u)
	case "tool_execution_start", "tool_execution_update", "tool_execution_end":
		switch u["type"] {
		case "tool_execution_start":
			e.Kind = harness.ToolStarted
		case "tool_execution_update":
			e.Kind = harness.ToolUpdated
		case "tool_execution_end":
			e.Kind = harness.ToolFinished
		}
		e.Tool.ID, _ = u["toolCallId"].(string)
		e.Tool.Name, e.Tool.NameKnown = u["toolName"].(string)
		e.Tool.Failed, _ = u["isError"].(bool)
		e.Tool.Args, e.Tool.ArgsKnown = u["args"]
		e.Tool.Result, e.Tool.ResultKnown = u["result"]
		e.Tool.PartialResult, e.Tool.PartialResultKnown = u["partialResult"]
	case "agent_settled":
		e.Kind = harness.TurnSettled
	case QueueRemovalUpdate:
		e.Kind = harness.SteeringRemoved
		e.RemovedSteering, _ = u["steering"].([]string)
	case "extension_ui_request":
		if u["method"] != "confirm" {
			return e, false
		}
		e.Kind = harness.NativeConfirmation
		e.Confirmation.ID, _ = u["id"].(string)
		e.Confirmation.Title, e.Confirmation.TitleKnown = u["title"].(string)
		e.Confirmation.Message, e.Confirmation.MessageKnown = u["message"].(string)
		e.Confirmation.TimeoutMillis, _ = u["timeout"].(float64)
	case "extension_error":
		if u["event"] != "before_agent_start" {
			return e, false
		}
		e.Kind = harness.SetupFailed
		e.Text, _ = u["error"].(string)
	default:
		return e, false
	}
	return e, true
}

func projectMessage(u Update) (e harness.Event, ok bool) {
	m, _ := u["message"].(map[string]any)
	blocks, _ := m["content"].([]any)
	switch m["role"] {
	case "user":
		e.Kind = harness.UserMessage
		e.Text, e.UserTextKnown = m["content"].(string)
		if !e.UserTextKnown && len(blocks) == 1 {
			block, _ := blocks[0].(map[string]any)
			if block["type"] == "text" {
				e.Text, e.UserTextKnown = block["text"].(string)
			}
		}
	case "assistant":
		e.Kind = harness.AssistantMessage
		e.Commentary, _ = u["intermediate"].(bool)
		e.ContinuesWithTool = m["stopReason"] == "toolUse"
		e.Interrupted = m["stopReason"] == "error" || m["stopReason"] == "aborted" || m["stopReason"] == "length"
		var b strings.Builder
		for _, raw := range blocks {
			block, _ := raw.(map[string]any)
			switch block["type"] {
			case "text":
				text, _ := block["text"].(string)
				b.WriteString(text)
			case "toolCall":
				e.ContinuesWithTool = true
			}
		}
		e.Text = b.String()
	default:
		return e, false
	}
	return e, true
}
