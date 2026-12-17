package codexlab

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMCPBridgeIsScopedAndClosed(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer bound" {
			t.Error("wrong destination or forwarded credential")
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	bridge, err := NewMCPBridge("http://127.0.0.1:4188", "http://127.0.0.1:8418", upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	a, release, err := bridge.Register(map[string]MCPServer{"runner": {URL: upstream.URL + "/mcp", Headers: map[string]string{"Authorization": "Bearer bound"}, Tools: []string{"read"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	route, _ := url.Parse(a["runner"].URL)
	if route.Port() != "8418" || a["runner"].Headers != nil {
		t.Fatal("wrong host route or leaked headers")
	}
	request := func(tool string) int {
		in := httptest.NewRequest(http.MethodPost, route.Path, strings.NewReader(`{"method":"tools/call","params":{"name":"`+tool+`"}}`))
		in.Header.Set("Authorization", "Bearer arbitrary")
		out := httptest.NewRecorder()
		bridge.ServeHTTP(out, in)
		return out.Code
	}
	if request("write") != 403 || request("read") != 200 {
		t.Fatal("tool scope not enforced")
	}
	release()
	if request("read") != 404 {
		t.Fatal("closed route still reusable")
	}
	if _, _, err := bridge.Register(map[string]MCPServer{"outside": {URL: "http://internal.invalid/mcp", Tools: []string{"read"}}}, false); err == nil {
		t.Fatal("untrusted MCP destination accepted")
	}
}

func TestMCPBridgeBusinessBudgetAppliesOnlyToToolCalls(t *testing.T) {
	const toolBudget = 465 * time.Second
	type testCase struct {
		wire string
		want time.Duration
	}
	for _, tc := range []testCase{
		{`{"method":"tools/list"}`, mcpHeaderBudget},
		{`{"method":"tools/call","params":{"name":"xhs_submit_note"}}`, toolBudget},
	} {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			deadline, ok := r.Context().Deadline()
			if remaining := time.Until(deadline); !ok || remaining < tc.want-time.Second || remaining > tc.want {
				t.Errorf("%s: wrong deadline %v", tc.wire, remaining)
			}
			w.WriteHeader(http.StatusOK)
		})
		h := limitMCPTools(next, []string{"xhs_submit_note"}, &TurnGate{}, "xiaohongshu", toolBudget, nil)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.wire)))
		if out.Code != http.StatusOK {
			t.Fatalf("%s: unexpected response %d", tc.wire, out.Code)
		}
	}
}

func TestMCPBridgeDoesNotReplayTimedOutBusinessWrite(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer scoped-xhs" {
			t.Error("missing signed business grant")
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		select {
		case <-r.Context().Done():
		case <-time.After(4 * time.Second):
			t.Error("timed-out request was not cancelled upstream")
		}
	}))
	defer upstream.Close()
	bridge, err := NewMCPBridge("http://127.0.0.1:4188", "", upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	routes, cleanup, err := bridge.Register(map[string]MCPServer{
		"xiaohongshu": {URL: upstream.URL + "/mcp/platform-plugins/xiaohongshu",
			Headers: map[string]string{"Authorization": "Bearer scoped-xhs"},
			Tools:   []string{"xhs_submit_note"}, ToolTimeoutSeconds: 1},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	server := routes["xiaohongshu"]
	if server.ToolTimeoutSeconds != 1 || len(server.Headers) != 0 {
		t.Fatal("App Server budget was lost or route exposed Manager credentials")
	}
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRecorder()
	in := httptest.NewRequest(http.MethodPost, u.Path, strings.NewReader(`{"method":"tools/call","params":{"name":"xhs_submit_note","arguments":{"proposal_id":"fixture"}}}`))
	bridge.ServeHTTP(out, in)
	if out.Code != http.StatusBadGateway || calls.Load() != 1 {
		t.Fatalf("expected an unknown write result with no replay, got status %d, %d calls", out.Code, calls.Load())
	}
}

func TestCodexRoutesDoNotFallback(t *testing.T) {
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "ws://host.docker.internal:4186/")
	t.Setenv("KIKO_LOCAL_CODEX_WS_TOKEN", "host-test-token")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "")
	if u, _, e := EndpointForProtocol("codex_local"); e != nil || u.Hostname() != "host.docker.internal" {
		t.Fatalf("host route: %v %v", u, e)
	}
	if _, _, e := EndpointForProtocol("openai_responses"); e == nil {
		t.Fatal("API fell back to host")
	}
	t.Setenv("KIKO_RESPONSES_CODEX_WS_URL", "ws://127.0.0.1:4187/")
	t.Setenv("KIKO_RESPONSES_CODEX_WS_TOKEN", "api-test-token")
	if u, key, e := EndpointForProtocol("openai_responses"); e != nil || u.Port() != "4187" || key != "api-test-token" {
		t.Fatal("API did not select its own App Server")
	}
	t.Setenv("KIKO_LOCAL_CODEX_WS_URL", "")
	if _, _, e := EndpointForProtocol("codex_local"); e == nil {
		t.Fatal("host fell back to API")
	}
}

func TestSharedHostMCPRoutesKeepSeparateToolScopes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path+" "+r.Header.Get("Authorization"))
	}))
	defer upstream.Close()
	bridge, err := NewMCPBridge("http://127.0.0.1:4188", "http://127.0.0.1:8418", upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	register := func(name string) (string, func()) {
		t.Helper()
		m, done, err := bridge.Register(map[string]MCPServer{"runner": {
			URL:     upstream.URL + "/" + name,
			Headers: map[string]string{"Authorization": "Bearer " + name},
			Tools:   []string{"read_" + name},
		}}, true)
		if err != nil {
			t.Fatal(err)
		}
		route, err := url.Parse(m["runner"].URL)
		if err != nil {
			t.Fatal(err)
		}
		return route.Path, done
	}
	a, closeA := register("a")
	defer closeA()
	b, closeB := register("b")
	defer closeB()
	if a == b {
		t.Fatal("separate scopes reused the same route")
	}
	request := func(path, tool string, code int, body string) {
		t.Helper()
		in := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"method":"tools/call","params":{"name":"read_`+tool+`"}}`))
		out := httptest.NewRecorder()
		bridge.ServeHTTP(out, in)
		if out.Code != code || (body != "" && out.Body.String() != body) {
			t.Fatalf("route result: %d %q", out.Code, out.Body.String())
		}
	}
	request(a, "a", 200, "/a Bearer a")
	request(b, "b", 200, "/b Bearer b")
	request(a, "b", 403, "")
	request(b, "a", 403, "")
	closeA()
	request(a, "a", 404, "")
	request(b, "b", 200, "/b Bearer b")
}
