package repository

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestWechatDraftSettingsPlatformHTTP(t *testing.T) {
	db, _, _, _, actor, _, cookie := managerFixture(t)
	store := &WechatDraftSettingsStore{DB: db}
	api := (&controller.Server{Auth: &service.AuthService{Store: &AuthStore{DB: db}}, WechatDrafts: store, Origin: "https://example.test"}).Handler()
	const admin = "/api/v1/platform/wechat-draft-settings"
	const setup = "/api/v1/integrations/wechat-drafts/setup"
	call := func(method, path, body string, auth, csrf bool, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth {
			req.Header.Set("Cookie", cookie)
		}
		if csrf {
			req.Header.Set("Origin", "https://example.test")
			req.Header.Set("X-CSRF-Protection", "1")
		}
		out := httptest.NewRecorder()
		api.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatalf("%s %s got %d want %d: %s", method, path, out.Code, status, out.Body)
		}
		return out.Body.String()
	}
	call(http.MethodGet, setup, "", false, false, 401)
	call(http.MethodGet, setup, "", true, false, 200)
	call(http.MethodGet, admin, "", true, false, 403)
	const config = `{"expected_version":0,"egress_ip":"8.8.8.8"}`
	call(http.MethodPatch, admin, config, true, true, 403)
	reviewExec(t, db, `UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor)
	call(http.MethodPatch, admin, config, true, false, 403)
	call(http.MethodPatch, admin, `{"expected_version":0,"egress_ip":"192.168.1.1"}`, true, true, 400)
	call(http.MethodPatch, admin, config, true, true, 200)
	call(http.MethodPatch, admin, config, true, true, 409)
	if out := call(http.MethodGet, setup, "", true, false, 200); !strings.Contains(out, `"egress_ip":"8.8.8.8"`) || strings.Contains(out, "version") {
		t.Fatal(out)
	}
	call(http.MethodPatch, admin, `{"expected_version":1,"egress_ip":""}`, true, true, 200)
	if got, err := store.Current(t.Context()); err != nil || got.EgressIP != "" || got.Version != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}

type wechatTransportFixture func(*http.Request) (*http.Response, error)

func (f wechatTransportFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWechatDraftCatalogBindsEncryptedAccountAndCapability(t *testing.T) {
	db, _, _, workspace, actor, employee, _ := managerFixture(t)
	ctx := t.Context()
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var entry service.CatalogPlugin
	for _, p := range catalog.Plugins {
		if p.Key == service.WechatDraftKey {
			entry = p
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck // Commit owns success.
	if err = syncCatalogResources(ctx, tx, service.TemplateCatalog{Plugins: []service.CatalogPlugin{entry}}, nil); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	runtime := runtimeCapabilityServices(t, db)
	setup := &WechatDraftSettingsStore{DB: db}
	reviewExec(t, db, `INSERT INTO platform_wechat_draft_settings(version,egress_ip) VALUES(1,'8.8.8.8')`)
	runtime.Plugins.Probe = &integration.MCPProber{WechatSettings: setup.Current, Client: &http.Client{Transport: wechatTransportFixture(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"fixture-token"}`
		switch r.URL.Path {
		case "/cgi-bin/stable_token":
		case "/cgi-bin/draft/count":
			body = `{"total_count":0}`
		default:
			t.Fatalf("unexpected discovery write: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}}
	plugin := entry.Definition()
	actual, err := runtime.Plugins.Get(ctx, workspace, actor, plugin.ID)
	if err != nil || actual.Name != "微信公众号" || !actual.Listed {
		t.Fatalf("%+v %v", actual, err)
	}
	secret := `{"app_id":"wx0123456789abcdef","app_secret":"0123456789abcdef0123456789abcdef"}`
	account, err := runtime.Plugins.PutAccount(ctx, workspace, actor, "", plugin.ID, service.PluginAccountPut{Name: "测试公众号", PluginVersionID: plugin.VersionID, Secret: &secret})
	if err != nil || !account.Validated || len(account.Tools) != 1 {
		t.Fatalf("account not bound: %v", err)
	}
	data, err := json.Marshal(account)
	if err != nil || strings.Contains(string(data), "0123456789abcdef") || strings.Contains(string(account.Credential), "0123456789abcdef") {
		t.Fatal("cleartext credential escaped")
	}
	pack, err := runtime.Packages.Create(ctx, workspace, actor, employee, service.PackageCreate{Name: "公众号", Plugins: []service.PackagePlugin{{PluginID: plugin.ID, VersionID: plugin.VersionID}}})
	if err != nil || len(pack.Plugins) != 1 {
		t.Fatalf("could not use official plugin in capability pack: %v", err)
	}
	read, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Rollback() //nolint:errcheck // This transaction only reads capabilities.
	admitted, err := SnapshotCapabilities(ctx, read, workspace, actor, employee)
	if err != nil || len(admitted.Accounts) != 1 || admitted.Accounts[0].ID != account.ID {
		t.Fatalf("capability account not admitted: %v", err)
	}
}
