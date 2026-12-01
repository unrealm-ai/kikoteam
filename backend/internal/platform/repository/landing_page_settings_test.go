package repository

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestLandingPageSettingsPlatformHTTP(t *testing.T) {
	db, _, _, _, actor, _, cookie := managerFixture(t)
	store := &LandingPageSettingsStore{DB: db}
	svc := &service.LandingPageSettingsService{Store: store, PublicOrigin: "https://kikoteam.com"}
	api := (&controller.Server{
		Auth:        &service.AuthService{Store: &AuthStore{DB: db}},
		LandingPage: svc,
		Origin:      "https://kikoteam.com",
	}).Handler()

	call := func(method, body string, auth, csrf bool, status int) (service.LandingPageSettings, string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/platform/landing-page-settings", strings.NewReader(body))
		if auth {
			r.Header.Set("Cookie", cookie)
		}
		if csrf {
			r.Header.Set("Origin", "https://kikoteam.com")
			r.Header.Set("X-CSRF-Protection", "1")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: got HTTP %d, want %d: %s", method, w.Code, status, w.Body)
		}
		var out service.LandingPageSettings
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			return out, ""
		}
		var errBody struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("%s: decode error response: %v (%s)", method, err, w.Body)
		}
		return out, errBody.Error.Code
	}

	// Unauthenticated and non-admin callers are rejected.
	call(http.MethodGet, "", false, false, http.StatusUnauthorized)
	_, code := call(http.MethodGet, "", true, false, http.StatusForbidden)
	if code != "platform_admin_required" {
		t.Fatalf("non-admin GET code = %q, want platform_admin_required", code)
	}
	const firstEnabled = `{"expected_version":0,"enabled":true,"path_suffix":"/Landing/","html":"<!doctype html><html><body><h1>KIKO</h1></body></html>"}`
	call(http.MethodPatch, firstEnabled, true, true, http.StatusForbidden)

	// Promote to platform admin and verify CSRF protection and unconfigured default.
	reviewExec(t, db, `UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor)
	call(http.MethodPatch, firstEnabled, true, false, http.StatusForbidden)

	got, _ := call(http.MethodGet, "", true, false, http.StatusOK)
	if got != (service.LandingPageSettings{Version: 0, Enabled: false, PathSuffix: "", HTML: "", PublicOrigin: "https://kikoteam.com", URL: ""}) {
		t.Fatalf("unexpected default: %+v", got)
	}
	if _, found, err := svc.ResolvePublic(t.Context(), "landing"); err != nil || found {
		t.Fatalf("unconfigured resolve = (%t, %v), want false, nil", found, err)
	}

	// Validation errors.
	if _, code = call(http.MethodPatch, `{"expected_version":0,"enabled":true,"path_suffix":"","html":"<h1>hi</h1>"}`, true, true, http.StatusBadRequest); code != "landing_page_incomplete" {
		t.Fatalf("empty suffix when enabled: code = %q", code)
	}
	if _, code = call(http.MethodPatch, `{"expected_version":0,"enabled":true,"path_suffix":"landing","html":"   "}`, true, true, http.StatusBadRequest); code != "landing_page_incomplete" {
		t.Fatalf("blank html when enabled: code = %q", code)
	}
	if _, code = call(http.MethodPatch, `{"expected_version":0,"enabled":true,"path_suffix":"/","html":"<h1>hi</h1>"}`, true, true, http.StatusBadRequest); code != "invalid_landing_page_suffix" {
		t.Fatalf("root suffix: code = %q", code)
	}
	if _, code = call(http.MethodPatch, `{"expected_version":0,"enabled":true,"path_suffix":"api/v1","html":"<h1>hi</h1>"}`, true, true, http.StatusBadRequest); code != "reserved_landing_page_suffix" {
		t.Fatalf("reserved suffix: code = %q", code)
	}

	// Save enabled landing page with mixed-case/slashed suffix -> canonical lowercase.
	got, _ = call(http.MethodPatch, firstEnabled, true, true, http.StatusOK)
	if got.Version != 1 || !got.Enabled || got.PathSuffix != "landing" || got.URL != "https://kikoteam.com/landing" || !strings.Contains(got.HTML, "<h1>KIKO</h1>") {
		t.Fatalf("unexpected first save: %+v", got)
	}
	pub, found, err := svc.ResolvePublic(t.Context(), "landing")
	if err != nil || !found || pub.Version != 1 || pub.PathSuffix != "landing" || pub.HTML != got.HTML {
		t.Fatalf("ResolvePublic(landing) = (%+v, %t, %v)", pub, found, err)
	}

	// Stale expected_version returns 409 conflict.
	if _, code = call(http.MethodPatch, firstEnabled, true, true, http.StatusConflict); code != "landing_page_settings_version_conflict" {
		t.Fatalf("stale version code = %q, want landing_page_settings_version_conflict", code)
	}

	// Large standalone HTML (> 16 KiB default body limit) saves cleanly and moves suffix.
	largeHTML := "<!doctype html><html><body>" + strings.Repeat("<p>KIKO landing</p>", 16000) + "</body></html>"
	payload, err := json.Marshal(map[string]any{
		"expected_version": 1,
		"enabled":          true,
		"path_suffix":      "promo/launch-2026",
		"html":             largeHTML,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = call(http.MethodPatch, string(payload), true, true, http.StatusOK)
	if got.Version != 2 || got.PathSuffix != "promo/launch-2026" || got.URL != "https://kikoteam.com/promo/launch-2026" || len(got.HTML) != len(largeHTML) {
		t.Fatalf("large save failed: version=%d suffix=%q url=%q len=%d", got.Version, got.PathSuffix, got.URL, len(got.HTML))
	}
	if _, found, err = svc.ResolvePublic(t.Context(), "landing"); err != nil || found {
		t.Fatalf("old suffix should no longer resolve: found=%t err=%v", found, err)
	}
	if pub, found, err = svc.ResolvePublic(t.Context(), "promo/launch-2026"); err != nil || !found || pub.Version != 2 || len(pub.HTML) != len(largeHTML) {
		t.Fatalf("new suffix did not resolve: found=%t err=%v", found, err)
	}

	// Disabling preserves saved suffix & HTML while turning off public resolution.
	disablePayload, err := json.Marshal(map[string]any{
		"expected_version": 2,
		"enabled":          false,
		"path_suffix":      "promo/launch-2026",
		"html":             largeHTML,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = call(http.MethodPatch, string(disablePayload), true, true, http.StatusOK)
	if got.Version != 3 || got.Enabled || got.PathSuffix != "promo/launch-2026" || len(got.HTML) != len(largeHTML) {
		t.Fatalf("disable should preserve draft: version=%d enabled=%t suffix=%q", got.Version, got.Enabled, got.PathSuffix)
	}
	if _, found, err = svc.ResolvePublic(t.Context(), "promo/launch-2026"); err != nil || found {
		t.Fatalf("disabled landing page must not resolve: found=%t err=%v", found, err)
	}
}
