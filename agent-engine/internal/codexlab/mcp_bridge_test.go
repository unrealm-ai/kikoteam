package codexlab

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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
