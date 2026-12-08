package assistant_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/assistant"
	ms "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	ps "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type engineFixture struct{}

func (engineFixture) HarnessConfig(context.Context, string, string, string, int64, string) (ms.HarnessConfig, string, error) {
	return ms.HarnessConfig{WorkspaceID: "verified-workspace", AgentID: "verified-agent", Mode: "chat", ChatExecution: true, Configuration: ms.Configuration{Capabilities: &ps.ExecutionCapabilities{}}}, "verified-actor", nil
}

func TestAssistantMCPChecksInputAndLiveGrant(t *testing.T) {
	secret := strings.Repeat("x", 32)
	id := ms.DelegationIdentity{SessionID: ms.NewID(), AssignmentID: ms.NewID(), EngineID: ms.NewID(), Generation: 1}
	input := ms.NewID()
	token, err := assistant.Token(secret, input, "platform", id)
	if err != nil {
		t.Fatal(err)
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "check"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, map[string]bool, error) {
		return nil, map[string]bool{"verified": true}, nil
	})
	mux := http.NewServeMux()
	allowed := true
	assistant.Mount(mux, engineFixture{}, func(_ context.Context, w, actor, a, key string, _ *ps.ExecutionCapabilities) (bool, error) {
		if w != "verified-workspace" || actor != "verified-actor" || a != "verified-agent" || key != "platform" {
			t.Fatal("request fields replaced verified runtime identity")
		}
		return allowed, nil
	}, secret, "platform", "chat", server)
	call := func(inputID string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp/assistant/platform", strings.NewReader(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"check","arguments":{}}}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Kiko-Assistant-Input", inputID)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := call(input); w.Code != 200 || !strings.Contains(w.Body.String(), "verified") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call(ms.NewID()); w.Code != 401 {
		t.Fatal(w.Code)
	}
	allowed = false
	if w := call(input); w.Code != 403 {
		t.Fatal(w.Code)
	}
}

type platformEngine struct {
	hits    *int
	full    bool
	allowed bool
}

func (e *platformEngine) HarnessConfig(_ context.Context, _ string, _ string, _ string, _ int64, input string) (ms.HarnessConfig, string, error) {
	*e.hits++
	return ms.HarnessConfig{Mode: "chat", ChatExecution: true, InputID: input, KikoAssistant: e.full, EmployeeManagementEligible: e.allowed}, "fixture-actor", nil
}

func TestPlatformDiscoveryUsesSignedProfileAndCallsRevalidate(t *testing.T) {
	secret := strings.Repeat("s", 40)
	id := ms.DelegationIdentity{SessionID: ms.NewID(), AssignmentID: ms.NewID(), EngineID: ms.NewID(), Generation: 1}
	input := ms.NewID()
	ordinaryToken, err := assistant.PlatformToken(secret, input, id, false)
	if err != nil {
		t.Fatal(err)
	}
	fullToken, err := assistant.PlatformToken(secret, input, id, true)
	if err != nil {
		t.Fatal(err)
	}
	hits, called := 0, 0
	engine := &platformEngine{hits: &hits, allowed: true}
	server := func(name string) *sdk.Server {
		s := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
		sdk.AddTool(s, &sdk.Tool{Name: name}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, map[string]string, error) {
			called++
			return nil, map[string]string{"verified": name}, nil
		})
		return s
	}
	mux := http.NewServeMux()
	assistant.MountPlatform(mux, engine, secret, server("full_test_tool"), server("ordinary_test_tool"))
	request := func(token, in, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp/assistant/platform", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Kiko-Assistant-Input", in)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, seq := range []struct{ token, kind, excluded string }{{ordinaryToken, "ordinary_test_tool", "full_test_tool"}, {fullToken, "full_test_tool", "ordinary_test_tool"}} {
		if w := request(seq.token, input, list); w.Code != 200 || !strings.Contains(w.Body.String(), seq.kind) || strings.Contains(w.Body.String(), seq.excluded) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if hits != 0 || called != 0 {
		t.Fatalf("discovery ran live authorization or tool body: %d / %d", hits, called)
	}
	for _, x := range []struct{ token, input string }{{fullToken, ms.NewID()}, {strings.Replace(ordinaryToken, "ordinary.", "full.", 1), input}} {
		if w := request(x.token, x.input, list); w.Code != 401 {
			t.Fatal("wrong input or profile was accepted", w.Code)
		}
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ordinary_test_tool","arguments":{}}}`
	if w := request(ordinaryToken, input, call); w.Code != 200 || !strings.Contains(w.Body.String(), "verified") || hits != 1 || called != 1 {
		t.Fatal("eligible live call failed", w.Code, w.Body.String(), hits, called)
	}
	engine.allowed = false
	if w := request(ordinaryToken, input, call); w.Code != 403 || hits != 2 || called != 1 {
		t.Fatal("prior discovery authorized a revoked call", w.Code, hits, called)
	}
	engine.allowed, engine.full = true, true
	if w := request(ordinaryToken, input, call); w.Code != 403 || called != 1 {
		t.Fatal("stale catalogue profile admitted after profile change", w.Code, called)
	}
}
