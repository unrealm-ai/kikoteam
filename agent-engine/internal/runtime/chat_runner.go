package runtime

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/builtin"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

type chatRunnerWarmup struct {
	done   chan struct{}
	cancel context.CancelFunc
	runner *integration.Runner
	err    error
}

func mayWarmChat(work repository.Work) bool {
	// Never bypass previous work recovery, pending stop, or unknown activity.
	return work.Mode == "chat" && work.ConversationID != "" && work.ActiveTurnID == nil &&
		work.Lifecycle == "active" && work.ParentLifecycle == "active" &&
		work.StopRevision == work.AppliedStopRevision && sessionLocallyQuiet(work)
}

func (w *Worker) warmChatRunner(ctx context.Context, work repository.Work) *chatRunnerWarmup {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	p := &chatRunnerWarmup{done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(p.done)
		defer cancel()
		p.runner, p.err = w.prepareRunner(ctx, work)
		if p.err == nil && work.Generation <= 1 {
			_, p.err = p.runner.Prepare(ctx, work.SessionID)
		}
	}()
	return p
}

func (p *chatRunnerWarmup) wait(ctx context.Context) (*integration.Runner, error) {
	select {
	case <-p.done:
		return p.runner, p.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *chatRunnerWarmup) finishedWithError() bool {
	select {
	case <-p.done:
		return p.err != nil && p.runner == nil
	default:
		return false
	}
}

func (w *Worker) newChatToolPhase(ctx context.Context, work repository.Work, turn repository.Turn, runner *integration.Runner, warmup *chatRunnerWarmup) *chatToolPhase {
	ctx, cancel := context.WithCancel(ctx)
	return &chatToolPhase{ctx: ctx, cancel: cancel, work: work, turn: turn, bearer: NewID(),
		waitRunner: func(ctx context.Context) (*integration.Runner, error) {
			if runner != nil {
				return runner, nil
			}
			if warmup == nil {
				return nil, errors.New("sandbox is unavailable")
			}
			return warmup.wait(ctx)
		},
		verify: func(ctx context.Context, runner *integration.Runner) error {
			state, err := runner.State(ctx, work.SessionID)
			if stateErr := w.recordActivity(ctx, work, state, err); stateErr != nil {
				return stateErr
			}
			if !activityKnown(state, err) {
				return errors.New("sandbox activity is not verified")
			}
			return nil
		},
		check: func(ctx context.Context) error { return w.Store.ToolWindowOpen(ctx, work, turn.ID) },
	}
}

type chatToolPhase struct {
	mu         sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	work       repository.Work
	turn       repository.Turn
	harness    string
	bearer     string
	codex      bool
	onFailure  func(error)
	waitRunner func(context.Context) (*integration.Runner, error)
	check      func(context.Context) error
	verify     func(context.Context, *integration.Runner) error
	runner     *integration.Runner
	opened     integration.Endpoint
	openErr    error
}

func (p *chatToolPhase) endpoint(ctx context.Context) (integration.Endpoint, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil || ctx.Err() != nil {
		return integration.Endpoint{}, context.Canceled
	}
	if err := p.check(ctx); err != nil {
		return integration.Endpoint{}, err
	}
	if p.openErr != nil || p.opened.URL != "" {
		return p.opened, p.openErr
	}
	runner, err := p.waitRunner(ctx)
	if err != nil {
		return integration.Endpoint{}, err
	}
	if runner == nil {
		return integration.Endpoint{}, errors.New("sandbox is unavailable")
	}
	if err = p.check(ctx); err != nil {
		return integration.Endpoint{}, err
	}
	ep, err := runner.Prepare(ctx, p.work.SessionID)
	if err != nil {
		return integration.Endpoint{}, err
	}
	if p.verify != nil {
		if err = p.verify(ctx, runner); err != nil {
			return integration.Endpoint{}, err
		}
	}
	// Even an ambiguous Open (e.g. reply lost) must be fenced at turn end.
	p.runner = runner
	if err = runner.Open(ctx, p.work, p.turn.ID, p.harness); err != nil {
		p.openErr = err
		return integration.Endpoint{}, err
	}
	p.opened = ep
	return ep, nil
}

func (p *chatToolPhase) seal() *integration.Runner {
	p.cancel()
	return p.usedRunner()
}

func (p *chatToolPhase) usedRunner() *integration.Runner {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runner
}

// This listener is accessed only by the Pi adapter in the Engine. The
// adapter's per-call ticket pins credentials to the originating turn.
type chatToolBridge struct {
	server *http.Server
	url    string
	mu     sync.RWMutex
	active *chatToolPhase
}

func newChatToolBridge() (*chatToolBridge, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &chatToolBridge{url: "http://" + l.Addr().String()}
	b.server = &http.Server{Handler: http.HandlerFunc(b.serveHTTP), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second}
	go func() { _ = b.server.Serve(l) }() //nolint:errcheck // Scope exit closes the private listener.
	return b, nil
}

func (b *chatToolBridge) configure(p *chatToolPhase) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active = p
}

func (b *chatToolBridge) close() {
	_ = b.server.Close() //nolint:errcheck // Private transport is retired with its owner.
}

type chatToolRPC struct {
	ID     json.RawMessage
	Method string
	Params struct {
		Name            string
		ProtocolVersion string
	}
}

func (b *chatToolBridge) serveHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.RLock()
	p := b.active
	b.mu.RUnlock()
	if p == nil || p.ctx.Err() != nil || r.URL.Path != "/" || r.Header.Get("Origin") != "" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+p.bearer)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var rpc chatToolRPC
	if err != nil || json.Unmarshal(body, &rpc) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch rpc.Method {
	case "initialize":
		version := rpc.Params.ProtocolVersion
		if p.codex {
			version = codexRunnerWireVersion
		}
		writeChatToolResult(w, rpc.ID, map[string]any{
			"protocolVersion": version, "serverInfo": map[string]string{"name": "kiko-builtin", "version": "1"},
			"capabilities": map[string]any{"tools": map[string]any{}},
		})
	case "tools/list":
		catalog := builtin.Catalog
		if p.codex {
			catalog = builtin.CodexCatalog()
		}
		writeChatToolResult(w, rpc.ID, catalog)
	case "ping":
		writeChatToolResult(w, rpc.ID, map[string]any{})
	case "notifications/initialized", "notifications/cancelled":
		w.WriteHeader(http.StatusAccepted)
	case "resources/list":
		writeChatToolResult(w, rpc.ID, map[string]any{"resources": []any{}})
	case "resources/templates/list":
		writeChatToolResult(w, rpc.ID, map[string]any{"resourceTemplates": []any{}})
	case "tools/call":
		if !slices.Contains(runnerToolNames(p.codex), rpc.Params.Name) || len(rpc.ID) == 0 {
			writeChatToolError(w, rpc.ID, "工具不在内置目录中")
			return
		}
		if err := forwardChatTool(w, r, p, body); err != nil {
			if p.onFailure != nil {
				p.onFailure(err)
			}
			writeChatToolError(w, rpc.ID, "沙箱工具暂不可用，或执行结果未确认；不要自动重试写操作")
		}
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// Codex and Runner support the legacy stateless JSON-RPC transport at this
// revision. The fixed Engine discovery response and the upstream call must
// agree rather than advertise the client version without negotiating it.
const codexRunnerWireVersion = "2025-11-25"

func forwardChatTool(w http.ResponseWriter, r *http.Request, p *chatToolPhase, body []byte) error {
	wait, stop := context.WithTimeout(r.Context(), 20*time.Second)
	stopOnTurnEnd := context.AfterFunc(p.ctx, stop)
	ep, err := p.endpoint(wait)
	stopOnTurnEnd()
	stop()
	if err != nil || p.ctx.Err() != nil {
		return errors.New("sandbox tool not admitted")
	}
	// After admission the original RPC has its usual lifespan. Runner owns
	// stopping and settlement; no request is automatically replayed here.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stopOnTurnEnd = context.AfterFunc(p.ctx, cancel)
	defer stopOnTurnEnd()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for _, name := range []string{"Content-Type", "Accept", "MCP-Protocol-Version"} {
		req.Header.Set(name, r.Header.Get(name))
	}
	if p.codex {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", codexRunnerWireVersion)
		req.Header.Set(runnerProfileHeader, "codex")
	}
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("sandbox tool transport failed")
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // No writes are made to the upstream response body.
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sandbox tool transport HTTP %d", resp.StatusCode)
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(http.StatusOK)
	var dst io.Writer = w
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		dst = chatToolStream{w}
	}
	_, _ = io.Copy(dst, resp.Body) //nolint:errcheck // Never append a second RPC response after streaming has begun.
	return nil
}

type chatToolStream struct{ http.ResponseWriter }

func (s chatToolStream) Write(p []byte) (int, error) {
	n, err := s.ResponseWriter.Write(p)
	if err == nil {
		err = http.NewResponseController(s.ResponseWriter).Flush()
	}
	return n, err
}

var chatBuiltinNames = []string{"read", "write", "edit", "ls", "find", "grep", "bash_start", "bash_list", "bash_poll", "bash_write", "bash_terminate"}

const (
	runnerMCPServer     = "builtin"
	runnerProfileHeader = "X-Kiko-Runner-Profile"
)

var codexBuiltinNames = []string{"read", "write", "apply_patch", "ls", "find", "grep", "bash_start", "bash_list", "bash_poll", "bash_write", "bash_terminate"}

func runnerToolNames(codex bool) []string {
	if codex {
		return codexBuiltinNames
	}
	return chatBuiltinNames
}

func writeChatToolError(w http.ResponseWriter, id json.RawMessage, message string) {
	writeChatToolResult(w, id, map[string]any{
		"isError": true, "content": []map[string]string{{"type": "text", "text": message}},
	})
}

func writeChatToolResult(w http.ResponseWriter, id json.RawMessage, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result}) //nolint:errcheck // A disconnected Pi cannot receive an RPC response.
}
