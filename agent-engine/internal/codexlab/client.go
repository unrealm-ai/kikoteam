// Package codexlab adapts a trusted local App Server to KIKO's execution
// lifecycle. Tools are supplied by the Engine's per-turn MCP bridge.
package codexlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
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

var ErrTaskCardMCPUnavailable = errors.New("required task-card tools are unavailable")

// MCPServer configs are assembled by the Engine from a current KIKO scope.
type MCPServer struct {
	URL                string
	Headers            map[string]string
	Tools              []string
	RequiredTool       string
	RequiredTools      []string                                            // Additional tools that must be ready before submitting the model turn.
	AwaitTool          string                                              // A bounded best-effort wait, not a native readiness prerequisite.
	FilterCall         func(context.Context, string, json.RawMessage) bool `json:"-"`
	ToolTimeoutSeconds int                                                 // Optional business call budget; never supplied by the model.
}

type Provider struct {
	Protocol          string
	BaseURL           string
	APIKey            string
	Effort            string
	Ephemeral         bool
	TrustedCompletion string // Fixed Engine scene guidance, never a receipt, answer, or model-provided marker.
}

// EndpointForProtocol never falls back between login and API deployments.
func EndpointForProtocol(protocol string) (*url.URL, string, error) {
	var prefix string
	switch protocol {
	case "codex_local":
		c := localcodex.Connection{Address: os.Getenv(localcodex.AddressEnv), Token: os.Getenv(localcodex.TokenEnv)}
		if dir := os.Getenv(localcodex.DirectoryEnv); dir != "" {
			var err error
			c, err = localcodex.Active(dir)
			if err != nil {
				return nil, "", err
			}
		}
		u, err := localcodex.Parse(c)
		if err != nil {
			return nil, "", err
		}
		return u, c.Token, nil
	case "openai_responses":
		prefix = "KIKO_RESPONSES_CODEX"
	default:
		return nil, "", errors.New("unsupported Codex model protocol")
	}
	u, err := url.Parse(os.Getenv(prefix + "_WS_URL"))
	token := os.Getenv(prefix + "_WS_TOKEN")
	if path := os.Getenv(prefix + "_WS_TOKEN_FILE"); path != "" {
		if token != "" {
			return nil, "", errors.New("configure exactly one API Codex App Server credential source")
		}
		token, err = readAPICapabilityFile(path)
		if err != nil {
			return nil, "", err
		}
		u, err = url.Parse(os.Getenv(prefix + "_WS_URL"))
	}
	if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || token == "" || len(token) > 4096 || strings.ContainsAny(token, " \r\n\t\x00") {
		return nil, "", errors.New("authenticated App Server is not configured for this Codex connection")
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && !net.ParseIP(host).IsLoopback() {
		return nil, "", errors.New("App Server must be local to its selected deployment")
	}
	return u, token, nil
}

func readAPICapabilityFile(path string) (string, error) {
	invalid := errors.New("API Codex App Server credential file is not a private, usable file")
	if !filepath.IsAbs(path) {
		return "", invalid
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4097 {
		return "", invalid
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) {
		return "", invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return "", invalid
	}
	defer func() { _ = f.Close() }()
	if opened, e := f.Stat(); e != nil || !os.SameFile(info, opened) || opened.Mode().Perm()&0077 != 0 {
		return "", invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, 4098))
	if err != nil || len(data) > 4097 {
		return "", invalid
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}

// Endpoint pins the selected transport for one turn so a concurrent
// connection re-test cannot change what execution directory/bridge it uses.
type Endpoint struct {
	url      *url.URL
	token    string
	protocol string
}

func ResolveEndpoint(protocol string) (Endpoint, error) {
	u, token, err := EndpointForProtocol(protocol)
	return Endpoint{url: u, token: token, protocol: protocol}, err
}

// ResolveTurnEndpoint waits for the optional host service only for a local
// Codex turn. Built-in API Codex and manually managed connections are unchanged.
func ResolveTurnEndpoint(ctx context.Context, protocol string) (Endpoint, error) {
	if dir, activation := os.Getenv(localcodex.DirectoryEnv), os.Getenv(localcodex.ActivationEnv); protocol == "codex_local" && dir != "" && activation != "" {
		c, err := localcodex.AwaitConnection(ctx, dir, activation, true)
		if err != nil {
			return Endpoint{}, err
		}
		u, err := localcodex.Parse(c)
		return Endpoint{url: u, token: c.Token, protocol: protocol}, err
	}
	return ResolveEndpoint(protocol)
}

// OnHost indicates that paths and tools must be mapped across the container boundary.
func (e Endpoint) OnHost() bool {
	return e.url != nil && e.protocol == "codex_local" && localcodex.IsHostAlias(e.url.Hostname())
}

func Start(ctx context.Context, model, cwd, instructions, native string, servers map[string]MCPServer, provider Provider) (*Client, error) {
	e, err := ResolveEndpoint(provider.Protocol)
	if err != nil {
		return nil, err
	}
	return e.Start(ctx, model, cwd, instructions, native, servers, provider)
}

func (e Endpoint) Start(ctx context.Context, model, cwd, instructions, native string, servers map[string]MCPServer, provider Provider) (*Client, error) {
	if e.url == nil || e.protocol != provider.Protocol {
		return nil, errors.New("Codex connection does not match the selected model protocol")
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("Codex model is required")
	}
	address := e.url.String()
	mcp := map[string]any{}
	for name, server := range servers {
		r, e := url.Parse(server.URL)
		if e != nil || r.Scheme != "http" || (r.Hostname() != "localhost" && !net.ParseIP(r.Hostname()).IsLoopback()) || r.User != nil || r.Fragment != "" || len(server.Tools) == 0 {
			return nil, errors.New("invalid loopback MCP in Codex lab")
		}
		entry := map[string]any{"url": server.URL, "enabled_tools": server.Tools, "required": server.RequiredTool != "" || len(server.RequiredTools) != 0, "default_tools_approval_mode": "approve"}
		if server.ToolTimeoutSeconds > 0 {
			entry["tool_timeout_sec"] = server.ToolTimeoutSeconds
		}
		if len(server.Headers) != 0 {
			entry["http_headers"] = server.Headers
		}
		mcp[name] = entry
	}
	ready, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	d := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	conn, res, err := d.DialContext(ready, address, http.Header{"Authorization": []string{"Bearer " + e.token}})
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
	if provider.Ephemeral {
		if native != "" {
			return nil, errors.New("ephemeral Codex sessions cannot resume native history")
		}
		opts["ephemeral"] = true
	}
	if native != "" {
		method = "thread/resume"
		opts["threadId"] = native
		opts["excludeTurns"] = true
	}
	if native != "" {
		// An active thread will join its previous connector configuration
		// even when thread/resume is given new MCP servers. Read state
		// without subscribing, then make the first resume after it's idle.
		cancel()
		settle, stop := context.WithTimeout(ctx, 55*time.Second)
		waitErr := c.waitNativeIdle(settle, native)
		stop()
		if waitErr != nil {
			return nil, waitErr
		}
		rebind, stopRebind := context.WithTimeout(ctx, 20*time.Second)
		defer stopRebind()
		ready = rebind
	}
	var started nativeThreadState
	if e := c.call(ready, method, opts, &started); e != nil {
		return nil, e
	}
	if started.Thread.ID == "" || (native != "" && started.Thread.ID != native) {
		return nil, errors.New("Codex thread identity mismatch")
	}
	if started.Thread.Status.Type == "active" {
		return nil, errors.New("Codex thread is busy; no new prompt was submitted")
	}
	c.thread = started.Thread.ID
	// An optional 3P relay can be late, but may not hold up the model turn.
	optionalUntil := time.Now().Add(1500 * time.Millisecond)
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
		found := map[string]map[string]bool{}
		for _, srv := range status.Data {
			allowed, exposed := servers[srv.Name]
			names := make(map[string]bool, len(srv.Tools))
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
				names[name] = true
			}
			found[srv.Name] = names
		}
		complete, missingHandoffCards := true, false
		for name, server := range servers {
			if server.RequiredTool != "" && !found[name][server.RequiredTool] {
				complete = false
			}
			for _, tool := range server.RequiredTools {
				if !found[name][tool] {
					complete = false
					missingHandoffCards = missingHandoffCards || name == "task_cards"
				}
			}
		}
		if complete {
			waitingOptional := false
			for name, server := range servers {
				if server.AwaitTool != "" && !found[name][server.AwaitTool] {
					waitingOptional = true
					break
				}
			}
			if !waitingOptional || !time.Now().Before(optionalUntil) {
				break
			}
		}
		select {
		case <-ready.Done():
			if missingHandoffCards {
				return nil, ErrTaskCardMCPUnavailable
			}
			return nil, errors.New("required Codex MCP did not become ready")
		case <-time.After(200 * time.Millisecond):
		}
	}
	// A warm thread/resume can retain the previous developer instructions.
	// Only append fixed Engine instructions scoped to the upcoming input.
	// Never inject a receipt, a user-supplied answer, or a new grant.
	if provider.TrustedCompletion != "" {
		scene := map[string]any{"type": "message", "role": "developer", "content": []map[string]string{
			{"type": "input_text", "text": provider.TrustedCompletion},
		}}
		if e := c.call(ready, "thread/inject_items", map[string]any{"threadId": c.thread, "items": []any{scene}}, nil); e != nil {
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
		return fmt.Errorf("Codex %s: %w", method, ctx.Err())
	case <-c.done:
		return fmt.Errorf("Codex %s: App Server disconnected", method)
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("Codex %s RPC rejected (%d): %w", method, m.Error.Code, harness.ErrInputRejected)
		}
		if dst != nil {
			return json.Unmarshal(m.Result, dst)
		}
		return nil
	}
}

type nativeThreadState struct {
	Thread struct {
		ID     string
		Status struct{ Type string }
	}
}

func (c *Client) waitNativeIdle(ctx context.Context, thread string) error {
	check := time.NewTicker(250 * time.Millisecond)
	defer check.Stop()
	for {
		var snapshot nativeThreadState
		if err := c.call(ctx, "thread/read", map[string]any{"threadId": thread, "includeTurns": false}, &snapshot); err != nil {
			return err
		}
		if snapshot.Thread.ID != thread {
			return errors.New("Codex thread identity mismatch while waiting for prior turn")
		}
		switch snapshot.Thread.Status.Type {
		case "idle", "notLoaded":
			return nil
		case "active":
		default:
			return errors.New("Codex thread did not report a usable recovery state")
		}
		select {
		case <-check.C:
		case <-ctx.Done():
			return errors.New("previous Codex turn has not settled; no new prompt was submitted")
		}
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
func (c *Client) GetState(context.Context) (harness.State, error) {
	return harness.State{IsStreaming: c.active() != ""}, nil
}
func (c *Client) TakeQueue(context.Context) ([]string, error) { return nil, nil } // No fabricated unconsumed-input evidence.
func (c *Client) Confirm(context.Context, string, bool) error {
	return errors.New("native approval is disabled in the Codex lab")
}

// ErrSteerNotAdmitted is positive evidence of rejection, not a timeout
// or loss of the transport after a possibly delivered input.
var ErrSteerNotAdmitted = harness.ErrSteerNotAdmitted

func (c *Client) Steer(ctx context.Context, text string) (string, error) {
	id := c.active()
	if id == "" {
		return "", ErrSteerNotAdmitted
	}
	var out struct{ TurnID string }
	e := c.call(ctx, "turn/steer", map[string]any{"threadId": c.thread, "expectedTurnId": id, "input": textInput(text)}, &out)
	if errors.Is(e, harness.ErrInputRejected) {
		return "", ErrSteerNotAdmitted
	}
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

func (c *Client) RunTurn(ctx context.Context, text string, accepted func(), update func(harness.Event)) (string, error) {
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
	var exhausted <-chan struct{}
	completedItems := make(map[string]struct{})
	for {
		select {
		case <-stop:
			stop = nil
			interrupt, stopInterrupt := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
			defer stopInterrupt() // The stop case can run only once.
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
				if u, ok := projectItem(m.Method, item); ok && update != nil {
					update(u)
				}
			case "turn/completed":
				turn, _ := p["turn"].(map[string]any)
				if turn["id"] != id {
					continue
				}
				if update != nil {
					update(harness.Event{Kind: harness.TurnSettled})
				}
				if ctx.Err() != nil || turn["status"] == "interrupted" {
					return "cancelled", harness.ErrTurnAborted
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
func projectItem(method string, item map[string]any) (e harness.Event, ok bool) {
	switch item["type"] {
	case "userMessage":
		if method != "item/completed" {
			return e, false
		}
		return harness.Event{Kind: harness.UserMessage, Text: userText(item), UserTextKnown: true}, true
	case "agentMessage":
		if method != "item/completed" || item["phase"] == "partial_answer" {
			return e, false
		}
		text, _ := item["text"].(string)
		return harness.Event{Kind: harness.AssistantMessage, Text: text, Commentary: item["phase"] == "commentary"}, true
	case "mcpToolCall":
		e.Kind = harness.ToolStarted
		e.Tool.ID, _ = item["id"].(string)
		e.Tool.Name, e.Tool.NameKnown = item["tool"].(string)
		e.Tool.Args, e.Tool.ArgsKnown = item["arguments"], true
		if method == "item/completed" {
			e.Kind = harness.ToolFinished
			result, _ := item["result"].(map[string]any)
			e.Tool.Failed = item["status"] != "completed" || result["isError"] == true
			e.Tool.Result = map[string]any{"content": item["result"], "details": map[string]any{"server": item["server"], "tool": item["tool"]}}
			e.Tool.ResultKnown = true
		}
		return e, true
	default:
		return e, false
	}
}

var _ harness.Client = (*Client)(nil)
