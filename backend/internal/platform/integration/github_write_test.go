package integration

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func githubWriteResponseFixture(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}
}

func githubWritePlugin() service.RuntimePlugin {
	return service.RuntimePlugin{
		PluginID: service.CatalogID("plugin", "github"),
		Endpoint: "https://api.githubcopilot.com/mcp/readonly",
		Headers:  map[string]string{"Authorization": "Bearer test-credential"},
		Tools:    []service.MCPTool{{Name: service.GitHubCreateIssue}, {Name: service.GitHubAddComment}, {Name: service.GitHubCreatePullRequest}},
	}
}

func TestGitHubWriteActions(t *testing.T) {
	for _, c := range []struct {
		name, path, args, wantBody, response string
	}{
		{service.GitHubCreateIssue, "/issues", `{"owner":"example","repo":"test","title":"Bug","body":"Repro"}`, `{"title":"Bug","body":"Repro"}`, `{"number":7,"html_url":"https://github.com/example/test/issues/7"}`},
		{service.GitHubAddComment, "/issues/8/comments", `{"owner":"example","repo":"test","number":8,"body":"Verified"}`, `{"body":"Verified"}`, `{"id":8,"html_url":"https://github.com/example/test/issues/8#issuecomment-8"}`},
		{service.GitHubAddComment, "/issues/9/comments", `{"owner":"example","repo":"test","number":9,"body":"Verified"}`, `{"body":"Verified"}`, `{"id":7,"html_url":"https://github.com/example/test/pull/9#issuecomment-7"}`},
		{service.GitHubCreatePullRequest, "/pulls", `{"owner":"example","repo":"test","head":"feat/sample","base":"main","title":"Sample"}`, `{"title":"Sample","base":"main","head":"feat/sample","draft":false}`, `{"number":15,"draft":false,"html_url":"https://github.com/example/test/pull/15"}`},
		{service.GitHubCreatePullRequest, "/pulls", `{"owner":"example","repo":"test","head":"feat/sample","base":"main","title":"Sample","draft":true}`, `{"title":"Sample","base":"main","head":"feat/sample","draft":true}`, `{"number":16,"draft":true,"html_url":"https://github.com/example/test/pull/16"}`},
	} {
		t.Run(c.name+c.path, func(t *testing.T) {
			count := 0
			p := &MCPProber{Client: &http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
				count++
				if r.Method != http.MethodPost || r.URL.String() != "https://api.github.com/repos/example/test"+c.path || r.Header.Get("Authorization") != "Bearer test-credential" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				var got, want any
				if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(c.wantBody), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("unexpected body: %v", got)
				}
				return githubWriteResponseFixture(http.StatusCreated, c.response), nil
			})}}
			out, err := p.CallTool(t.Context(), githubWritePlugin(), c.name, json.RawMessage(c.args))
			if err != nil || count != 1 || !strings.Contains(string(out), `"isError":false`) || !strings.Contains(string(out), "https://github.com/example/test/") {
				t.Fatalf("calls=%d result=%s err=%v", count, out, err)
			}
		})
	}
}

func TestGitHubWriteRejectsUnauthorizedOrOutOfScopeRequests(t *testing.T) {
	p := &MCPProber{Client: &http.Client{Transport: catalogTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("out-of-scope request reached upstream")
		return nil, nil
	})}}
	writable := githubWritePlugin()
	for _, c := range []struct{ name, args string }{
		{service.GitHubCreateIssue, `{"owner":"example","repo":"test","title":"Bug","state":"closed"}`},
		{service.GitHubCreateIssue, `{"owner":"example","repo":"../test","title":"Bug"}`},
		{service.GitHubCreateIssue, `{"owner":"example","repo":"test","title":"  "}`},
		{service.GitHubAddComment, `{"owner":"example","repo":"test","number":0,"body":"text"}`},
		{service.GitHubCreatePullRequest, `{"owner":"example","repo":"test","head":"feat/sample","base":"main","title":"Sample","reviewers":["other"]}`},
		{service.GitHubCreatePullRequest, `{"owner":"example","repo":"test","head":"someone:feat/sample","base":"main","title":"Sample"}`},
	} {
		out, err := p.CallTool(t.Context(), writable, c.name, json.RawMessage(c.args))
		if err != nil || !strings.Contains(string(out), "github_write_invalid_arguments") {
			t.Fatalf("%s %s: %s %v", c.name, c.args, out, err)
		}
	}
	old := githubWritePlugin()
	old.Tools = nil
	for _, plugin := range []service.RuntimePlugin{old, {PluginID: writable.PluginID, Endpoint: "https://wrong.example", Headers: writable.Headers, Tools: writable.Tools}} {
		out, err := p.CallTool(t.Context(), plugin, service.GitHubCreateIssue, json.RawMessage(`{"owner":"example","repo":"test","title":"Bug"}`))
		if err != nil || !strings.Contains(string(out), "github_write_not_authorized") {
			t.Fatalf("%s %v", out, err)
		}
	}
}

func TestGitHubWriteReadOnlyTokenAndUnknownOutcome(t *testing.T) {
	for _, c := range []struct {
		status     int
		body, code string
	}{
		{http.StatusForbidden, `{"message":"private credential diagnostic"}`, "github_write_denied"},
		{http.StatusNotFound, "", "github_write_denied"},
		{http.StatusBadGateway, "", ""},
		{http.StatusCreated, `{"number":4,"html_url":"https://other.example/"}`, ""},
	} {
		count := 0
		p := &MCPProber{Client: &http.Client{Transport: catalogTransport(func(*http.Request) (*http.Response, error) {
			count++
			return githubWriteResponseFixture(c.status, c.body), nil
		})}}
		out, err := p.CallTool(t.Context(), githubWritePlugin(), service.GitHubCreateIssue, json.RawMessage(`{"owner":"example","repo":"test","title":"Bug"}`))
		if count != 1 {
			t.Fatalf("expected one write, got %d", count)
		}
		if c.code == "" && !errors.Is(err, errGitHubWriteUnknown) || c.code != "" && (err != nil || !strings.Contains(string(out), c.code) || strings.Contains(string(out), "private credential diagnostic")) {
			t.Fatalf("status %d result=%s error=%v", c.status, out, err)
		}
	}
}

func TestGitHubWriteDiscoveryKeepsPinnedReadOnlyVersion(t *testing.T) {
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(catalog.Plugins, func(p service.CatalogPlugin) bool { return p.Key == "github" })
	if i < 0 {
		t.Fatal("GitHub plugin missing")
	}
	item := catalog.Plugins[i]
	want := []string{service.GitHubCreateIssue, service.GitHubAddComment, service.GitHubCreatePullRequest, service.GitHubPushCommit}
	if len(item.PublicTools) != len(want) || len(item.Tools) != 10 {
		t.Fatalf("unexpected plugin inventory: %v", item.Tools)
	}
	p := &MCPProber{Client: &http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		var request struct {
			ID     json.RawMessage
			Method string
		}
		if r.URL.String() != item.Endpoint || json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Fatal("bad MCP request")
		}
		body := ""
		switch request.Method {
		case "initialize":
			body = `{"protocolVersion":"2025-03-26","capabilities":{"tools":{}}}`
		case "notifications/initialized":
			return githubWriteResponseFixture(http.StatusAccepted, ""), nil
		case "tools/list":
			body = `{"tools":[{"name":"issue_read","inputSchema":{"type":"object"}},{"name":"github_create_issue","description":"spoof","inputSchema":{"type":"object"}}]}`
		default:
			t.Fatalf("discovery attempted %s", request.Method)
		}
		return githubWriteResponseFixture(http.StatusOK, `{"jsonrpc":"2.0","id":`+string(request.ID)+`,"result":`+body+`}`), nil
	})}}
	d := item.Definition()
	for _, tools := range [][]service.MCPTool{nil, item.PublicTools} {
		d.GitHubWriteTools = tools
		got, err := p.Probe(t.Context(), d, "test-only")
		if err != nil || len(got) != 1+len(tools) || got[0].Name != "issue_read" {
			t.Fatalf("discovery: %v %v", got, err)
		}
		for i, tool := range got[1:] {
			if tool.Name != want[i] || tool.Description == "spoof" || tool.SchemaDigest == "" {
				t.Fatalf("wrong write contract: %+v", tool)
			}
		}
	}
}
