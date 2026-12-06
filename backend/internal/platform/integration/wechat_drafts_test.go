package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

const wxFixture = `{"app_id":"wx0123456789abcdef","app_secret":"0123456789abcdef0123456789abcdef"}`

func wxFixtureProber(transport http.RoundTripper) *MCPProber {
	return &MCPProber{Client: &http.Client{Transport: transport}, WechatSettings: func(context.Context) (service.WechatDraftSettings, error) {
		return service.WechatDraftSettings{EgressIP: "8.8.8.8"}, nil
	}}
}

func TestWechatDraftOfficialAPI(t *testing.T) {
	var paths []string
	p := wxFixtureProber(catalogTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.weixin.qq.com" || r.Header.Get(service.WechatDraftHeader) != "" {
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
		method := "POST"
		if r.URL.Path == "/cgi-bin/draft/count" {
			method = "GET"
		}
		if r.Method != method {
			t.Fatalf("%s: got method %s, want %s", r.URL.Path, r.Method, method)
		}
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/cgi-bin/stable_token" && r.URL.Query().Get("access_token") != "fixture-token" {
			t.Fatal("missing token")
		}
		switch r.URL.Path {
		case "/cgi-bin/stable_token":
			body, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(body), "wx0123456789abcdef") || r.URL.RawQuery != "" {
				t.Fatal("unexpected token request")
			}
			return fixtureResponse(`{"access_token":"fixture-token"}`), nil
		case "/cgi-bin/draft/count":
			return fixtureResponse(`{"total_count":0}`), nil
		case "/cgi-bin/material/add_material", "/cgi-bin/media/uploadimg":
			reader, err := r.MultipartReader()
			if err != nil {
				t.Fatal(err)
			}
			part, err := reader.NextPart()
			if err != nil || part.FormName() != "media" || part.FileName() != "image.png" {
				t.Fatal("missing media", err)
			}
			if r.URL.Path == "/cgi-bin/material/add_material" {
				return fixtureResponse(`{"media_id":"cover"}`), nil
			}
			return fixtureResponse(`{"url":"http://mmbiz.qpic.cn/asset"}`), nil
		case "/cgi-bin/draft/add":
			var payload struct{ Articles []map[string]string }
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			a := payload.Articles[0]
			if a["title"] != "测试" || a["thumb_media_id"] != "cover" || !strings.Contains(a["content"], "&lt;script&gt;") || !strings.Contains(a["content"], "https://mmbiz.qpic.cn/asset") {
				t.Fatal(a)
			}
			return fixtureResponse(`{"media_id":"draft-1"}`), nil
		default:
			t.Fatalf("unapproved WeChat endpoint: %s", r.URL.Path)
			return nil, nil
		}
	}))
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var plugin service.Plugin
	for _, resource := range catalog.Plugins {
		if resource.Key == service.WechatDraftKey {
			plugin = resource.Definition()
		}
	}
	tools, err := p.Probe(t.Context(), plugin, wxFixture)
	if err != nil || len(tools) != 1 || tools[0].Name != service.WechatDraftTool || len(paths) != 0 {
		t.Fatalf("tool discovery: %+v %v", tools, err)
	}
	if err = p.VerifyConnection(t.Context(), plugin, wxFixture); err != nil {
		t.Fatal(err)
	}
	img := service.WechatDraftImage{Name: "image.png", Data: []byte("payload")}
	runtime := service.RuntimePlugin{PluginID: plugin.ID, Endpoint: plugin.Endpoint, Headers: connectionHeaders(plugin, wxFixture)}
	result, err := p.CreateWechatDraft(t.Context(), runtime, service.WechatDraftInput{Title: "测试", Body: "<script>示例</script>"}, []service.WechatDraftImage{img, img})
	if err != nil || result.Status != "draft_created" || result.MediaID != "draft-1" {
		t.Fatalf("%+v %v", result, err)
	}
	want := []string{"/cgi-bin/stable_token", "/cgi-bin/draft/count", "/cgi-bin/stable_token", "/cgi-bin/material/add_material", "/cgi-bin/media/uploadimg", "/cgi-bin/draft/add"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("got %v want %v", paths, want)
	}
	if _, err = p.CallTool(t.Context(), runtime, "publish", nil); err == nil {
		t.Fatal("remote relay accepted a WeChat operation")
	}
}

func TestWechatDraftConnectionFailures(t *testing.T) {
	plugin := service.Plugin{ID: service.CatalogID("plugin", service.WechatDraftKey)}
	for _, tc := range []struct{ raw, code string }{
		{`{"errcode":40164,"errmsg":"private upstream raw reply"}`, "wechat_ip_not_whitelisted"},
		{`{"errcode":40125}`, "wechat_credential_invalid"},
		{`{"errcode":48001}`, "wechat_draft_permission_missing"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			p := wxFixtureProber(catalogTransport(func(*http.Request) (*http.Response, error) { return fixtureResponse(tc.raw), nil }))
			err := p.VerifyConnection(t.Context(), plugin, wxFixture)
			var failure *service.Error
			if !errors.As(err, &failure) || failure.Code != tc.code || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
