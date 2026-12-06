package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type stubLandingResolver struct {
	page      service.PublicLandingPage
	found     bool
	rootFound bool
	err       error
	rootErr   error
	calls     []string
	rootCalls int
}

func (s *stubLandingResolver) ResolvePublic(_ context.Context, suffix string) (service.PublicLandingPage, bool, error) {
	s.calls = append(s.calls, suffix)
	if s.err != nil {
		return service.PublicLandingPage{}, false, s.err
	}
	if !s.found || suffix != s.page.PathSuffix {
		return service.PublicLandingPage{}, false, nil
	}
	return s.page, true, nil
}

func (s *stubLandingResolver) ResolveRoot(_ context.Context) (service.PublicLandingPage, bool, error) {
	s.rootCalls++
	if s.rootErr != nil {
		return service.PublicLandingPage{}, false, s.rootErr
	}
	if !s.rootFound {
		return service.PublicLandingPage{}, false, nil
	}
	return s.page, true, nil
}

func TestWebFilesServesConfiguredLandingPage(t *testing.T) {
	dir := t.TempDir()
	const spaShell = "<!doctype html><title>KIKO SPA</title>"
	const landingHTML = "<!doctype html><title>KIKO Landing</title><h1>Welcome</h1>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(spaShell), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"robots.txt":    "User-agent: *\nAllow: /\n",
		"sitemap.xml":   "<?xml version=\"1.0\" encoding=\"UTF-8\"?><urlset/>",
		"llms.txt":      "# KIKO\n",
		"llms-full.txt": "# KIKO Full\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	resolver := &stubLandingResolver{
		found: true,
		page: service.PublicLandingPage{
			Version:    3,
			PathSuffix: "landing",
			HTML:       landingHTML,
			UpdatedAt:  time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		},
	}
	handler := webFilesWithLanding(dir, resolver, nil, nil)

	// GET /landing returns configured HTML with expected headers and ETag.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/landing", nil))
	if w.Code != http.StatusOK || w.Body.String() != landingHTML {
		t.Fatalf("GET /landing = %d %q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if nosniff := w.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", nosniff)
	}
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag header")
	}

	// Conditional GET with matching ETag returns 304 Not Modified.
	condReq := httptest.NewRequest(http.MethodGet, "/landing", nil)
	condReq.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, condReq)
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("conditional GET = %d len=%d", w.Code, w.Body.Len())
	}

	// HEAD /landing returns 200 with empty body.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/landing", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("HEAD /landing = %d len=%d ct=%q", w.Code, w.Body.Len(), w.Header().Get("Content-Type"))
	}

	// Trailing slash /landing/ redirects to canonical /landing preserving query string.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/landing/?utm_source=demo", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/landing?utm_source=demo" {
		t.Fatalf("GET /landing/ = %d Location=%q", w.Code, w.Header().Get("Location"))
	}

	// Unknown non-SPA routes return HTTP 404 instead of a Soft-404 SPA shell.
	for _, unknown := range []string{"/other", "/docs", "/blog", "/invite/"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, unknown, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d %q, want 404", unknown, w.Code, w.Body.String())
		}
	}

	// Static SEO/GEO files are served with HTTP 200 and never query ResolvePublic.
	resolver.calls = nil
	for _, seoPath := range []string{"/robots.txt", "/sitemap.xml", "/llms.txt", "/llms-full.txt"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, seoPath, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", seoPath, w.Code)
		}
		if len(resolver.calls) != 0 {
			t.Fatalf("path %q unexpectedly queried suffix resolver: %v", seoPath, resolver.calls)
		}
	}

	// Invite entries serve the SPA shell uncached with no-referrer and noindex headers.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/invite/tok", nil))
	if w.Code != http.StatusOK || w.Body.String() != spaShell ||
		w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("GET /invite/tok = %d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}

	// Static assets, auth entries, and reserved SPA routes must never query ResolvePublic.
	resolver.calls = nil
	for _, path := range []string{"/", "/robots.txt", "/tasks/secret", "/r/code", "/invite/tok", "/login", "/register", "/assets/missing.js"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if len(resolver.calls) != 0 {
			t.Fatalf("path %q unexpectedly queried suffix resolver: %v", path, resolver.calls)
		}
	}

	// Database lookup failure fails only the requested landing candidate with 503.
	resolver.err = errors.New("database temporarily unavailable")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/landing", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("DB failure status = %d, want 503", w.Code)
	}
}

func TestRootLandingPageRoutesBySession(t *testing.T) {
	dir := t.TempDir()
	const spaShell = "<!doctype html><title>KIKO SPA</title>"
	const landingHTML = "<!doctype html><title>KIKO Landing</title><h1>Public</h1>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(spaShell), 0o600); err != nil {
		t.Fatal(err)
	}

	resolver := &stubLandingResolver{
		found:     true,
		rootFound: true,
		page: service.PublicLandingPage{
			Version:    2,
			PathSuffix: "landing",
			HTML:       landingHTML,
			UpdatedAt:  time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		},
	}

	var authChecks []string
	var authErr error
	validate := func(_ context.Context, token string) (bool, error) {
		authChecks = append(authChecks, token)
		if authErr != nil {
			return false, authErr
		}
		return token == "valid-session", nil
	}
	handler := webFilesWithLanding(dir, resolver, validate, nil)

	// Unauthenticated GET / without cookie receives landing page HTML directly without calling session validator.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != landingHTML {
		t.Fatalf("anonymous GET / = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Header().Get("Vary"), "Cookie") {
		t.Fatalf("anonymous GET / headers = %v", w.Header())
	}
	if len(authChecks) != 0 {
		t.Fatalf("anonymous GET / unexpectedly checked session: %v", authChecks)
	}

	// HEAD / without cookie returns 200 with empty body and private no-store headers.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("anonymous HEAD / = %d len=%d headers=%v", w.Code, w.Body.Len(), w.Header())
	}

	// Expired/invalid cookie falls back to landing page HTML.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "expired-session"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != landingHTML || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("expired cookie GET / = %d %q headers=%v", w.Code, w.Body.String(), w.Header())
	}

	// Authenticated user opening / enters the SPA workspace directly with private no-store + Vary: Cookie.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "valid-session"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != spaShell {
		t.Fatalf("authenticated GET / = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Header().Get("Vary"), "Cookie") {
		t.Fatalf("authenticated GET / headers = %v", w.Header())
	}

	// Explicit suffix /landing remains accessible even when authenticated.
	req = httptest.NewRequest(http.MethodGet, "/landing", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "valid-session"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != landingHTML {
		t.Fatalf("authenticated GET /landing = %d %q", w.Code, w.Body.String())
	}

	// /?invitation_token=... must always serve SPA shell without querying root landing page.
	resolver.rootCalls = 0
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/?invitation_token=invite-secret", nil))
	if w.Code != http.StatusOK || w.Body.String() != spaShell || resolver.rootCalls != 0 {
		t.Fatalf("invitation GET / = %d %q rootCalls=%d", w.Code, w.Body.String(), resolver.rootCalls)
	}

	// /login and /register always serve SPA shell with noindex for unauthenticated visitors.
	for _, authPath := range []string{"/login", "/login/", "/register", "/register/"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, authPath, nil))
		if w.Code != http.StatusOK || w.Body.String() != spaShell || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
			t.Fatalf("GET %s = %d headers=%v %q, want noindex SPA shell", authPath, w.Code, w.Header(), w.Body.String())
		}
	}

	// Session check DB failure returns 503 instead of showing landing page to a signed-in user.
	authErr = errors.New("db unavailable")
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "valid-session"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("session check error status = %d, want 503", w.Code)
	}
	authErr = nil

	// Root lookup DB failure returns 503.
	resolver.rootErr = errors.New("db unavailable")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("root lookup error status = %d, want 503", w.Code)
	}
	resolver.rootErr = nil

	// When serve_at_root is disabled, anonymous GET / serves SPA shell normally.
	resolver.rootFound = false
	authChecks = nil
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != spaShell || w.Header().Get("Cache-Control") != "no-cache" || len(authChecks) != 0 {
		t.Fatalf("root disabled GET / = %d %q headers=%v authChecks=%v", w.Code, w.Body.String(), w.Header(), authChecks)
	}
}

func TestLandingPageWorksWithoutStaticWebDir(t *testing.T) {
	resolver := &stubLandingResolver{
		found: true,
		page: service.PublicLandingPage{
			Version:    1,
			PathSuffix: "landing",
			HTML:       "<h1>Standalone</h1>",
		},
	}
	handler := webFilesWithLanding("", resolver, nil, nil)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/landing", nil))
	if w.Code != http.StatusOK || w.Body.String() != "<h1>Standalone</h1>" {
		t.Fatalf("GET /landing without web dir = %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/unknown", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /unknown without web dir = %d, want 404", w.Code)
	}
}
