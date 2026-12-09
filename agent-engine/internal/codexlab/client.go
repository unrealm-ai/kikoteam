// Package codexlab adapts a trusted local App Server to KIKO's execution
// lifecycle. Tools are supplied by the Engine's per-turn MCP bridge.
package codexlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
)

type message struct {
	ID     json.RawMessage     `json:"id"`
	Method string              `json:"method"`
	Params json.RawMessage     `json:"params"`
	Result json.RawMessage     `json:"result"`
	Error  *struct{ Code int } `json:"error"`
}

type Client struct {
	conn      *websocket.Conn
	write     sync.Mutex
	mu        sync.Mutex
	next      int
	pending   map[string]chan message
	events    chan message
	done      chan struct{}
	closeOnce sync.Once
	thread    string
	effort    string
	turn      string
}

// MCPServer configs are assembled by the Engine from a current KIKO scope.
type MCPServer struct {
	URL          string
	Headers      map[string]string
	Tools        []string
	RequiredTool string
}

type Provider struct {
	Protocol          string
	BaseURL           string
	APIKey            string
	Effort            string
	TrustedCompletion string // From Manager receipt provenance, never from prompt text alone.
}

// EndpointForProtocol never falls back between login and API deployments.
func EndpointForProtocol(protocol string) (*url.URL, string, error) {
	var prefix string
	switch protocol {
	case "codex_local":
		prefix = "KIKO_LOCAL_CODEX"
	case "openai_responses":
		prefix = "KIKO_RESPONSES_CODEX"
	default:
		return nil, "", errors.New("unsupported Codex model protocol")
	}
	u, err := url.Parse(os.Getenv(prefix + "_WS_URL"))
	token := os.Getenv(prefix + "_WS_TOKEN")
	if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || token == "" || len(token) > 4096 || strings.ContainsAny(token, " \r\n\t\x00") {
		return nil, "", errors.New("authenticated App Server is not configured for this Codex connection")
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && !net.ParseIP(host).IsLoopback() && !(protocol == "codex_local" && host == "host.docker.internal") {
		return nil, "", errors.New("App Server must be local to its selected deployment")
	}
	return u, token, nil
}

func Start(ctx context.Context, model, cwd, instructions, native string, servers map[string]MCPServer, provider Provider) (*Client, error) {
	u, token, err := EndpointForProtocol(provider.Protocol)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("Codex model is required")
	}
	address := u.String()
	mcp := map[string]any{}
	for name, server := range servers {
		r, e := url.Parse(server.URL)
		if e != nil || r.Scheme != "http" || (r.Hostname() != "localhost" && !net.ParseIP(r.Hostname()).IsLoopback()) || r.User != nil || r.Fragment != "" || len(server.Tools) == 0 {
			return nil, errors.New("invalid loopback MCP in Codex lab")
		}
		entry := map[string]any{"url": server.URL, "enabled_tools": server.Tools, "required": server.RequiredTool != "", "default_tools_approval_mode": "approve"}
		if len(server.Headers) != 0 {
			entry["http_headers"] = server.Headers
		}
		mcp[name] = entry
	}
	ready, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	d := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	conn, res, err := d.DialContext(ready, address, http.Header{"Authorization": []string{"Bearer " + token}})
	if err != nil {
		if res != nil {
			_ = res.Body.Close()
		}
		return nil, errors.New("Codex lab App Server connection failed")
	}
	conn.SetReadLimit(4 << 20)
	effort := provider.Effort
	if effort == "" && provider.Protocol == "openai_responses" {
		effort = "low" // Preserve the existing Responses API default.
	}
	c := &Client{conn: conn, effort: effort, pending: map[string]chan message{}, events: make(chan message, 512), done: make(chan struct{})}
	go c.read()
	good := false
	defer func() {
		if !good {
			_ = c.Close()
		}
	}()
	init := map[string]any{"clientInfo": map[string]string{"name": "kiko-codex-engine-lab", "version": "0.1"}}
	if provider.TrustedCompletion != "" {
		init["capabilities"] = map[string]bool{"experimentalApi": true, "requestAttestation": false}
	}
	if e := c.call(ready, "initialize", init, nil); e != nil {
		return nil, e
	}
	if e := c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized"}); e != nil {
		return nil, e
	}
	var identity struct{ Account struct{ Type string } }
	if provider.Protocol == "codex_local" {
		if e := c.call(ready, "account/read", map[string]bool{"refreshToken": false}, &identity); e != nil {
			return nil, e
		}
		if identity.Account.Type != "chatgpt" {
			return nil, errors.New("Codex requires a locally signed-in ChatGPT account for this model")
		}
	}
	opts := map[string]any{"model": model, "cwd": cwd, "approvalPolicy": "never", "sandbox": "read-only", "developerInstructions": instructions, "config": map[string]any{"mcp_servers": mcp, "web_search": "disabled", "features": map[string]bool{"shell_tool": false, "unified_exec": false, "apps": false, "plugins": false, "hooks": false}}}
	if provider.Protocol == "openai_responses" {
		base, err := url.Parse(provider.BaseURL)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || provider.APIKey == "" {
			return nil, errors.New("Codex Responses provider is missing a verified endpoint or API credential")
		}
		// Explicit provider avoids falling back to the local ChatGPT subscription.
		// Credentials come from the authorized harness config, not the model prompt.
		opts["modelProvider"] = "kiko_responses"
		opts["config"].(map[string]any)["model_providers"] = map[string]any{"kiko_responses": map[string]any{
			"name": "KIKO Responses", "base_url": provider.BaseURL, "wire_api": "responses",
			"requires_openai_auth": false, "http_headers": map[string]string{"Authorization": "Bearer " + provider.APIKey},
		}}
	} else if provider.Protocol != "codex_local" {
		return nil, errors.New("unsupported Codex model protocol")
	}
	method := "thread/start"
	if native != "" {
		method = "thread/resume"
		opts["threadId"] = native
		opts["excludeTurns"] = true
	}
	var started struct{ Thread struct{ ID string } }
	if e := c.call(ready, method, opts, &started); e != nil {
		return nil, e
	}
	if started.Thread.ID == "" || (native != "" && started.Thread.ID != native) {
		return nil, errors.New("Codex thread identity mismatch")
	}
	c.thread = started.Thread.ID
	// Verify the model-visible catalog against the Engine allowlist.
	for {
		var status struct {
			Data []struct {
				Name  string
				Tools map[string]json.RawMessage
			}
		}
		if e := c.call(ready, "mcpServerStatus/list", map[string]any{"threadId": c.thread}, &status); e != nil {
			return nil, e
		}
		found := map[string]bool{}
		for _, srv := range status.Data {
			allowed, exposed := servers[srv.Name]
			for name := range srv.Tools {
				matches := false
				for _, n := range allowed.Tools {
					if name == n {
						matches = true
						break
					}
				}
				if !exposed || !matches {
					return nil, errors.New("unexpected model-visible MCP tool in Codex lab")
				}
				if name == allowed.RequiredTool {
					found[srv.Name] = true
				}
			}
		}
		complete := true
		for name, server := range servers {
			if server.RequiredTool != "" && !found[name] {
				complete = false
			}
		}
		if complete {
			break
		}
		select {
		case <-ready.Done():
			return nil, errors.New("required Codex MCP did not become ready")
		case <-time.After(200 * time.Millisecond):
		}
	}
	// A warm thread/resume can retain the previous developer instructions.
	// Append only the verified receipt itself as developer-role evidence,
	// not a dynamic authority override or a marker in the user prompt.
	if provider.TrustedCompletion != "" {
		receipt := map[string]any{"type": "message", "role": "developer", "content": []map[string]string{
			{"type": "input_text", "text": provider.TrustedCompletion},
		}}
		if e := c.call(ready, "thread/inject_items", map[string]any{"threadId": c.thread, "items": []any{receipt}}, nil); e != nil {
			return nil, e
		}
	}
	good = true
	return c, nil
}

func (c *Client) send(v any) error {
	c.write.Lock()
	defer c.write.Unlock()
	if e := c.conn.SetWriteDeadline(time.Now().Add(4 * time.Second)); e != nil {
		return e
	}
	return c.conn.WriteJSON(v)
}
func (c *Client) read() {
	defer c.Close()
	for {
		var m message
		if e := c.conn.ReadJSON(&m); e != nil {
			return
		}
		if m.Method != "" && len(m.ID) > 0 && string(m.ID) != "null" {
			if e := c.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "Disabled in KIKO lab"}}); e != nil {
				return
			}
			continue
		}
		if len(m.ID) > 0 {
			var id int
			if json.Unmarshal(m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[fmt.Sprint(id)]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- m:
				default:
				}
			}
			continue
		}
		select {
		case c.events <- m:
		case <-c.done:
			return
		}
	}
}
func (c *Client) call(ctx context.Context, method string, params any, dst any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.next++
	id := c.next
	key := fmt.Sprint(id)
	ch := make(chan message, 1)
	c.pending[key] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, key); c.mu.Unlock() }()
	if e := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); e != nil {
		return fmt.Errorf("Codex %s send failed", method)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return errors.New("Codex App Server disconnected")
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("Codex %s RPC rejected (%d): %w", method, m.Error.Code, pi.ErrCommandRejected)
		}
		if dst != nil {
			return json.Unmarshal(m.Result, dst)
		}
		return nil
	}
}
func (c *Client) SessionID() string { return c.thread }
func (c *Client) Alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}
func (c *Client) Close() error {
	c.closeOnce.Do(func() { close(c.done); _ = c.conn.Close() })
	return nil
}
func (c *Client) active() string { c.mu.Lock(); defer c.mu.Unlock(); return c.turn }
func (c *Client) GetState(context.Context) (pi.State, error) {
	return pi.State{IsStreaming: c.active() != ""}, nil
}
func (c *Client) TakeQueue(context.Context) ([]string, error) { return nil, nil } // No fabricated unconsumed-input evidence.
func (c *Client) Confirm(context.Context, string, bool) error {
	return errors.New("native approval is disabled in the Codex lab")
}
func (c *Client) Steer(ctx context.Context, text string) (string, error) {
	id := c.active()
	if id == "" {
		return "", pi.ErrCommandRejected
	}
	var out struct{ TurnID string }
	e := c.call(ctx, "turn/steer", map[string]any{"threadId": c.thread, "expectedTurnId": id, "input": textInput(text)}, &out)
	if e != nil {
		return "", e
	}
	if out.TurnID != id {
		return "", errors.New("Codex steer turn identity mismatch")
	}
	return "accepted", nil // Accepted is not consumed; only a user item can supply that evidence.
}
func textInput(text string) []map[string]string {
	return []map[string]string{{"type": "text", "text": text}}
}

func (c *Client) Prompt(ctx context.Context, text string, accepted func(), update func(pi.Update)) (string, error) {
	var started struct{ Turn struct{ ID string } }
	// Leave enough time to learn the id and interrupt if KIKO cancels during submit.
	startup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	params := map[string]any{"threadId": c.thread, "input": textInput(text)}
	if c.effort != "" {
		params["effort"] = c.effort
	}
	if e := c.call(startup, "turn/start", params, &started); e != nil {
		return "", e
	}
	id := started.Turn.ID
	if id == "" {
		return "", errors.New("empty Codex turn identity")
	}
	c.mu.Lock()
	c.turn = id
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.turn = ""; c.mu.Unlock() }()
	observed := false
	stop := ctx.Done()
	var interrupt context.Context
	var interruptCancel context.CancelFunc
	defer func() {
		if interruptCancel != nil {
			interruptCancel()
		}
	}()
	var exhausted <-chan struct{}
	completedItems := make(map[string]struct{})
	for {
		select {
		case <-stop:
			stop = nil
			interrupt, interruptCancel = context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
			if err := c.call(interrupt, "turn/interrupt", map[string]string{"threadId": c.thread, "turnId": id}, nil); err != nil {
				return "cancelled", err
			}
			exhausted = interrupt.Done()
		case <-exhausted:
			_ = c.Close()
			return "cancelled", errors.New("Codex interrupt outcome unknown")
		case <-c.done:
			return "", errors.New("Codex App Server disconnected")
		case m := <-c.events:
			var p map[string]any
			if json.Unmarshal(m.Params, &p) != nil || p["threadId"] != c.thread {
				continue
			}
			if m.Method != "turn/completed" && p["turnId"] != id {
				continue
			}
			switch m.Method {
			case "item/completed", "item/started":
				item, _ := p["item"].(map[string]any)
				if m.Method == "item/completed" {
					if itemID, _ := item["id"].(string); itemID != "" {
						if _, duplicate := completedItems[itemID]; duplicate {
							continue
						}
						completedItems[itemID] = struct{}{}
					}
				}
				if m.Method == "item/completed" && item["type"] == "userMessage" && !observed && userText(item) == text {
					observed = true
					if accepted != nil {
						accepted()
					}
				}
				if u := projectItem(m.Method, item); u != nil {
					update(u)
				}
			case "turn/completed":
				turn, _ := p["turn"].(map[string]any)
				if turn["id"] != id {
					continue
				}
				update(pi.Update{"type": "agent_settled"})
				if ctx.Err() != nil || turn["status"] == "interrupted" {
					return "cancelled", pi.ErrPromptAborted
				}
				if turn["status"] != "completed" {
					return "", errors.New("Codex turn failed")
				}
				if !observed && accepted != nil {
					accepted()
				} // Finalized exact turn establishes root input; never infer steer delivery.
				return "end_turn", nil
			}
		}
	}
}

func userText(item map[string]any) string {
	parts, _ := item["content"].([]any)
	var b strings.Builder
	for _, entry := range parts {
		part, _ := entry.(map[string]any)
		if part["type"] == "text" {
			v, _ := part["text"].(string)
			b.WriteString(v)
		}
	}
	return b.String()
}
func projectItem(method string, item map[string]any) pi.Update {
	switch item["type"] {
	case "userMessage", "agentMessage":
		if method != "item/completed" {
			return nil
		}
		role, text := "assistant", item["text"]
		if item["type"] == "userMessage" {
			role, text = "user", userText(item)
		}
		if role == "assistant" && item["phase"] == "partial_answer" {
			return nil
		}
		return pi.Update{"type": "message_end", "intermediate": role == "assistant" && item["phase"] == "commentary",
			"message": map[string]any{"role": role, "content": []any{map[string]any{"type": "text", "text": text}}}}
	case "mcpToolCall":
		e := pi.Update{"type": "tool_execution_start", "toolCallId": item["id"], "toolName": item["tool"], "args": item["arguments"]}
		if method == "item/completed" {
			e["type"] = "tool_execution_end"
			result, _ := item["result"].(map[string]any)
			e["isError"] = item["status"] != "completed" || result["isError"] == true
			e["result"] = map[string]any{"content": item["result"], "details": map[string]any{"server": item["server"], "tool": item["tool"]}}
		}
		return e
	}
	return nil
}
