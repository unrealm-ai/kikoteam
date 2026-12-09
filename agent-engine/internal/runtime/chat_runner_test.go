package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestChatSandboxCatalogDoesNotWaitForRunner(t *testing.T) {
	var runnerRequests atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runnerRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/prepare"):
			_, _ = fmt.Fprintf(w, `{"url":%q,"token":"builtin-token"}`, server.URL+"/mcp")
		case strings.HasSuffix(r.URL.Path, "/execution-window"):
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/mcp":
			if r.Header.Get("Authorization") != "Bearer builtin-token" {
				t.Error("unexpected tool credential")
			}
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"fixture-read"}]}}`)
		default:
			t.Errorf("unexpected downstream path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	bridge, err := newChatToolBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiting := make(chan struct{}, 1)
	unblock := make(chan struct{})
	phase := &chatToolPhase{ctx: ctx, cancel: cancel, bearer: "old", check: func(context.Context) error { return nil },
		waitRunner: func(ctx context.Context) (*integration.Runner, error) {
			waiting <- struct{}{}
			select {
			case <-unblock:
				return &integration.Runner{URL: server.URL, Token: "runner-token", HTTP: server.Client()}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}
	bridge.configure(phase)
	rpc := func(token, method string) (int, string, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, bridge.url, strings.NewReader(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{"name":"read","arguments":{"path":"fixture.txt"}}}`, method)))
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := server.Client().Do(req)
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = resp.Body.Close() }() //nolint:errcheck // Read-only fixture response.
		raw, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw), err
	}
	status, payload, err := rpc("old", "tools/list")
	if err != nil || status != http.StatusOK || runnerRequests.Load() != 0 || len(waiting) != 0 {
		t.Fatalf("catalogue touched Runner: status=%d err=%v", status, err)
	}
	var catalog struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.Unmarshal([]byte(payload), &catalog); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(catalog.Result.Tools))
	for _, spec := range catalog.Result.Tools {
		names = append(names, spec.Name)
	}
	want := slices.Clone(chatBuiltinNames)
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(want, names) {
		t.Fatalf("wrong local tool definitions: %v", names)
	}
	called := make(chan error, 1)
	go func() {
		status, body, err := rpc("old", "tools/call")
		if err == nil && (status != http.StatusOK || !strings.Contains(body, "fixture-read")) {
			err = fmt.Errorf("unexpected tool response %d %s", status, body)
		}
		called <- err
	}()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("tool did not wait for Runner")
	}
	if runnerRequests.Load() != 0 {
		t.Fatal("tool was forwarded before Runner became ready")
	}
	close(unblock)
	if err := <-called; err != nil {
		t.Fatal(err)
	}
	if runnerRequests.Load() != 3 || phase.seal() == nil {
		t.Fatal("expected prepare, fenced Open, one tool call and recorded Runner")
	}
	if status, _, err := rpc("old", "tools/call"); err != nil || status != http.StatusUnauthorized || runnerRequests.Load() != 3 {
		t.Fatal("sealed turn retained authority", status, err)
	}
}

func TestChatSandboxChecksAuthorityBeforePreparing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := chatToolPhase{ctx: ctx, cancel: cancel, check: func(context.Context) error { return errors.New("not current") },
		waitRunner: func(context.Context) (*integration.Runner, error) {
			t.Error("revoked call waited for Runner or opened a window")
			return nil, errors.New("unexpected wait")
		}}
	if _, err := p.endpoint(ctx); err == nil {
		t.Fatal("revoked call was admitted")
	}
	quiet := 0
	work := repository.Work{Mode: "chat", ConversationID: "conv", Lifecycle: "active", ParentLifecycle: "active", BackgroundCount: &quiet}
	if !mayWarmChat(work) {
		t.Fatal("known quiet session cannot warm")
	}
	work.BackgroundCount = nil
	if mayWarmChat(work) {
		t.Fatal("unknown runtime cannot skip reconciliation")
	}
}

func TestCodexChatRunnerNegotiatesAndForwardsStatelessWire(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("MCP-Protocol-Version") != codexRunnerWireVersion ||
			r.Header.Get("Accept") != "application/json, text/event-stream" ||
			r.Header.Get("Authorization") != "Bearer runner-bound" {
			t.Error("Runner did not receive the agreed wire or bound credentials")
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
	}))
	defer target.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bridge := &chatToolBridge{active: &chatToolPhase{
		ctx: ctx, cancel: cancel, bearer: "fixture", codex: true,
		check:  func(context.Context) error { return nil },
		opened: integration.Endpoint{URL: target.URL, Token: "runner-bound"},
	}}
	request := func(raw string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/", strings.NewReader(raw)).WithContext(t.Context())
		r.Header.Set("Authorization", "Bearer fixture")
		w := httptest.NewRecorder()
		bridge.serveHTTP(w, r)
		return w
	}
	init := request(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`)
	if init.Code != 200 || !strings.Contains(init.Body.String(), codexRunnerWireVersion) || calls.Load() != 0 {
		t.Fatalf("discovery should negotiate the known revision without starting Runner: %d %s", init.Code, init.Body.String())
	}
	out := request(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","arguments":{"path":"fixture.txt"}}}`)
	if out.Code != 200 || calls.Load() != 1 {
		t.Fatalf("wanted one forwarded call, got %d and %d", calls.Load(), out.Code)
	}
}
