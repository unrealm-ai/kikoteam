package repository

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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
	profileAvailable := true
	runtime.Plugins.Probe = &integration.MCPProber{WechatSettings: setup.Current, Client: &http.Client{Transport: wechatTransportFixture(func(r *http.Request) (*http.Response, error) {
		body := `{"access_token":"fixture-token"}`
		switch r.URL.Path {
		case "/cgi-bin/stable_token":
		case "/cgi-bin/draft/count":
			body = `{"total_count":0}`
		case "/cgi-bin/account/getaccountbasicinfo":
			if profileAvailable {
				body = `{"nick_name":"真实公众号名"}`
			} else {
				body = `{"errcode":48001}`
			}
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
	source, err := runtime.Plugins.ConnectionSource(ctx, workspace, actor, employee, plugin.ID, plugin.VersionID, "", nil)
	if err != nil || source.WorkspaceAvailable == nil || *source.WorkspaceAvailable || source.Account != nil || source.Source != "workspace" {
		t.Fatalf("unconfigured workspace connection: %+v %v", source, err)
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
	if err = read.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Plugins.ImportPrivateWechatAccount(ctx, workspace, employee, actor, plugin.VersionID); err == nil {
		t.Fatal("workspace account must not be copied to an employee")
	}
	privateSecret := `{"app_id":"wx2222222222222222","app_secret":"22222222222222222222222222222222"}`
	private, err := runtime.Plugins.PutAccount(ctx, workspace, actor, employee, plugin.ID, service.PluginAccountPut{Name: "独享公众号", PluginVersionID: plugin.VersionID, Secret: &privateSecret})
	if err != nil {
		t.Fatal(err)
	}
	source, err = runtime.Plugins.ConnectionSource(ctx, workspace, actor, employee, plugin.ID, plugin.VersionID, "", nil)
	if err != nil || source.WorkspaceAvailable == nil || !*source.WorkspaceAvailable || source.Account == nil || source.Account.ID != private.ID {
		t.Fatalf("shared availability with private selection: %+v %v", source, err)
	}
	if err = runtime.Plugins.RevokeAccount(ctx, workspace, actor, "", plugin.ID, account.Version, plugin.VersionID); err != nil {
		t.Fatal(err)
	}
	source, err = runtime.Plugins.ConnectionSource(ctx, workspace, actor, employee, plugin.ID, plugin.VersionID, "", nil)
	if err != nil || source.WorkspaceAvailable == nil || *source.WorkspaceAvailable || source.Account == nil || source.Account.ID != private.ID {
		t.Fatalf("revoked shared availability with private selection: %+v %v", source, err)
	}
	t.Run("multi account packages remain independent", func(t *testing.T) {
		create := func(id string) (service.WechatAccount, error) {
			return runtime.Plugins.CreateWechatAccount(ctx, workspace, employee, actor, service.WechatAccountInput{AppID: id, AppSecret: "0123456789abcdef0123456789abcdef"})
		}
		alpha, e := create("wx0123456789abcdef")
		if e != nil || alpha.Name != "真实公众号名" {
			t.Fatalf("verified nickname not used: %v", e)
		}
		if _, e = create("WX0123456789ABCDEF"); e == nil {
			t.Fatal("duplicate AppID accepted")
		}
		profileAvailable = false
		beta, e := create("wx1111111111111111")
		if e != nil || beta.Name != beta.AppID {
			t.Fatalf("AppID fallback not used: %v", e)
		}
		renamed, e := runtime.Plugins.RenameWechatAccount(ctx, workspace, employee, actor, beta.ID, "可修改名称")
		if e != nil || renamed.Name != "可修改名称" || renamed.AppID != beta.AppID {
			t.Fatalf("rename failed: %v", e)
		}
		rows, e := runtime.Plugins.ListWechatAccounts(ctx, workspace, employee, actor)
		if e != nil || len(rows) != 2 {
			t.Fatalf("unexpected account list: %d %v", len(rows), e)
		}
		for _, a := range rows {
			if len(a.Credential) != 0 {
				t.Fatal("credential was selected for list")
			}
		}
		// Remove the old package from this test to leave exactly the multi-bindings.
		off := false
		if _, e = runtime.Packages.Update(ctx, workspace, actor, employee, pack.ID, service.PackagePatch{Version: pack.Version, Enabled: &off}); e != nil {
			t.Fatal(e)
		}
		build := func(name string, ids ...string) (service.CapabilityPackage, error) {
			return runtime.Packages.Create(ctx, workspace, actor, employee, service.PackageCreate{Name: name, WechatBindingIDs: &ids})
		}
		if _, e = build("重复公众号", alpha.ID, alpha.ID); e == nil {
			t.Fatal("one account accepted twice in a package")
		}
		if _, e = build("无权公众号", service.NewID()); e == nil {
			t.Fatal("unowned account accepted")
		}
		one, e := build("包含两个号", alpha.ID, beta.ID)
		if e != nil || len(one.WechatBindingIDs) != 2 {
			t.Fatalf("two account setup: %v", e)
		}
		two, e := build("复用第一个号", alpha.ID)
		if e != nil || len(two.WechatBindingIDs) != 1 {
			t.Fatalf("cross-package reuse: %v", e)
		}
		tx, e := db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		snap, e := SnapshotCapabilities(ctx, tx, workspace, actor, employee)
		if txErr := tx.Rollback(); e != nil || txErr != nil {
			t.Fatalf("snapshot: %v %v", e, txErr)
		}
		if snap.PluginForAccount(alpha.ID) != plugin.ID || snap.PluginForAccount(service.NewID()) != "" {
			t.Fatal("incorrect relay admission")
		}
		resolve := func(want int) service.RuntimeResources {
			t.Helper()
			r, e := runtime.Resolve(ctx, workspace, actor, employee, snap.ForPlugin(plugin.ID), service.NewID(), true)
			if e != nil || len(r.Plugins) != want {
				t.Fatalf("runtime resolved %d, expected %d: %v", len(r.Plugins), want, e)
			}
			return r
		}
		r := resolve(2)
		for _, p := range r.Plugins {
			if len(p.Tools) != 1 || !strings.Contains(p.Tools[0].Description, "AppID") || p.Headers[service.WechatDraftHeader] == "" {
				t.Fatal("incorrect account-specific runtime definition")
			}
		}
		nothing := []string{}
		if _, e = runtime.Packages.Update(ctx, workspace, actor, employee, one.ID, service.PackagePatch{Version: one.Version, WechatBindingIDs: &nothing}); e != nil {
			t.Fatal(e)
		}
		r = resolve(1)
		if r.Plugins[0].AccountID != alpha.ID {
			t.Fatal("another package should retain only the shared account")
		}
		if _, e = runtime.Packages.Update(ctx, workspace, actor, employee, two.ID, service.PackagePatch{Version: two.Version, WechatBindingIDs: &nothing}); e != nil {
			t.Fatal(e)
		}
		resolve(0)
		imported, e := runtime.Plugins.ImportPrivateWechatAccount(ctx, workspace, employee, actor, plugin.VersionID)
		if e != nil || imported.Name != "独享公众号" || imported.AppID != "wx2222222222222222" || len(imported.Credential) != 0 {
			t.Fatalf("private import failed: %v", e)
		}
		same, e := runtime.Plugins.ImportPrivateWechatAccount(ctx, workspace, employee, actor, plugin.VersionID)
		if e != nil || same.ID != imported.ID {
			t.Fatalf("import must be idempotent: %v", e)
		}
		old, e := runtime.Packages.Get(ctx, workspace, actor, employee, pack.ID)
		if e != nil || len(old.Plugins) != 1 || len(old.WechatBindingIDs) != 0 {
			t.Fatal("import prematurely switched the legacy package")
		}
		profileAvailable = true
		refreshed, e := runtime.Plugins.RefreshWechatAccountName(ctx, workspace, employee, actor, imported.ID)
		if e != nil || refreshed.Name != "真实公众号名" || refreshed.ID != imported.ID || len(refreshed.Credential) != 0 {
			t.Fatalf("refresh failed: %v", e)
		}
		profileAvailable = false
		if _, e = runtime.Plugins.RefreshWechatAccountName(ctx, workspace, employee, actor, imported.ID); e == nil {
			t.Fatal("missing provider name must not overwrite account name")
		}
		picks, e := runtime.Plugins.ListWechatAccounts(ctx, workspace, employee, actor)
		if e != nil || !slices.ContainsFunc(picks, func(a service.WechatAccount) bool { return a.ID == imported.ID && a.Name == refreshed.Name }) {
			t.Fatal("prior label not preserved")
		}
		plugins := []service.PackagePlugin{}
		bindings := []string{imported.ID, beta.ID}
		updated, e := runtime.Packages.Update(ctx, workspace, actor, employee, old.ID, service.PackagePatch{Version: old.Version, Plugins: &plugins, WechatBindingIDs: &bindings})
		if e != nil || len(updated.Plugins) != 0 || len(updated.WechatBindingIDs) != 2 {
			t.Fatalf("atomic package upgrade failed: %v", e)
		}

	})

}
