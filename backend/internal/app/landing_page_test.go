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

func TestWebFilesServesStaticDocsAndBlogPages(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"index.html":                 "<!doctype html><title>KIKO SPA</title>",
		"sitemap.xml":                `<?xml version="1.0" encoding="UTF-8"?><urlset/>`,
		"docs/index.html":            "<!doctype html><h1>KIKO Docs</h1>",
		"docs/quickstart/index.html": "<!doctype html><h1>Quickstart</h1>",
		"docs/quickstart.md":         "# Quickstart\n\nBody.\n",
		"blog/index.html":            "<!doctype html><h1>KIKO Blog</h1>",
		"blog/rss.xml":               `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"/>`,
		"en/docs/index.html":         "<!doctype html><h1>KIKO Docs EN</h1>",
		"en/blog/index.html":         "<!doctype html><h1>KIKO Blog EN</h1>",
		"content-assets/site.css":    "body { margin: 0; }",
		"brand/mark.svg":             "<svg/>",
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	resolver := &stubLandingResolver{}
	handler := webFilesWithLanding(dir, resolver, nil, nil)

	// Directory paths without trailing slash and explicit /index.html 301 to canonical trailing-slash URL.
	for _, tc := range []struct {
		req  string
		want string
	}{
		{"/docs", "/docs/"},
		{"/docs?utm_source=zhihu", "/docs/?utm_source=zhihu"},
		{"/docs/index.html", "/docs/"},
		{"/docs/index.html?ref=nav", "/docs/?ref=nav"},
		{"/docs/quickstart", "/docs/quickstart/"},
		{"/docs//quickstart", "/docs/quickstart/"},
		{"/en/docs", "/en/docs/"},
		{"/en/blog", "/en/blog/"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.req, nil))
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != tc.want {
			t.Fatalf("GET %s = %d Location=%q, want 301 %q", tc.req, w.Code, w.Header().Get("Location"), tc.want)
		}
	}

	// Canonical directory index pages serve HTML with 200, no-cache, nosniff, and no noindex tag.
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/docs/", "<!doctype html><h1>KIKO Docs</h1>"},
		{"/docs/quickstart/", "<!doctype html><h1>Quickstart</h1>"},
		{"/blog/", "<!doctype html><h1>KIKO Blog</h1>"},
		{"/en/docs/", "<!doctype html><h1>KIKO Docs EN</h1>"},
		{"/en/blog/", "<!doctype html><h1>KIKO Blog EN</h1>"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != http.StatusOK || w.Body.String() != tc.body {
			t.Fatalf("GET %s = %d %q, want 200 %q", tc.path, w.Code, w.Body.String(), tc.body)
		}
		if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Fatalf("GET %s Content-Type = %q", tc.path, ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("GET %s Cache-Control = %q", tc.path, cc)
		}
		if xr := w.Header().Get("X-Robots-Tag"); xr != "" {
			t.Fatalf("GET %s unexpected X-Robots-Tag = %q", tc.path, xr)
		}
	}

	// HEAD on static doc page succeeds with empty body.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/docs/", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("HEAD /docs/ = %d len=%d", w.Code, w.Body.Len())
	}

	// Markdown mirrors and XML feeds carry explicit UTF-8 media types even without OS mime.types.
	for _, tc := range []struct {
		path   string
		wantCT string
	}{
		{"/docs/quickstart.md", "text/markdown; charset=utf-8"},
		{"/blog/rss.xml", "application/rss+xml; charset=utf-8"},
		{"/sitemap.xml", "application/xml; charset=utf-8"},
	} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != tc.wantCT {
			t.Fatalf("GET %s = %d Content-Type=%q, want 200 %q", tc.path, w.Code, w.Header().Get("Content-Type"), tc.wantCT)
		}
	}

	// Static CSS asset serves cleanly with 200.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/content-assets/site.css", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("GET /content-assets/site.css = %d ct=%q", w.Code, w.Header().Get("Content-Type"))
	}

	// Missing docs/blog/en routes and directories without index.html return HTTP 404 without hitting DB.
	for _, missing := range []string{"/docs/missing", "/blog/missing/", "/en/", "/en/docs/missing", "/brand/", "/brand"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, missing, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", missing, w.Code)
		}
	}

	// None of the reserved content paths should ever query ResolvePublic.
	if len(resolver.calls) != 0 {
		t.Fatalf("static/reserved paths unexpectedly queried ResolvePublic: %v", resolver.calls)
	}
}

func TestWebFilesServesEnglishLandingAndPublicTemplates(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"index.html":                               "<!doctype html><title>SPA</title>",
		"angel/index.html":                         "<!doctype html><html lang=\"zh-CN\"><h1>KIKO 天使企业 0 号共创计划</h1>",
		"en/index.html":                            "<!doctype html><html lang=\"en\"><h1>KIKO English</h1>",
		"en/angel/index.html":                      "<!doctype html><html lang=\"en\"><h1>KIKO Angel Enterprise Program</h1>",
		"templates/index.html":                     "<!doctype html><h1>AI 员工模板市场</h1>",
		"templates/index.md":                       "# AI 员工模板市场\n",
		"templates/business-analyst/index.html":    "<!doctype html><h1>经营数据分析师</h1>",
		"templates/business-analyst.md":            "# 经营数据分析师\n",
		"en/templates/index.html":                  "<!doctype html><html lang=\"en\"><h1>AI Employee Templates</h1>",
		"en/templates/index.md":                    "# AI Employee Templates\n",
		"en/templates/business-analyst/index.html": "<!doctype html><html lang=\"en\"><h1>Business Data Analyst</h1>",
		"en/templates/business-analyst.md":         "# Business Data Analyst\n",
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	resolver := &stubLandingResolver{}
	handler := webFilesWithLanding(dir, resolver, nil, nil)

	for _, tc := range []struct {
		req  string
		want string
	}{
		{"/angel", "/angel/"},
		{"/angel/index.html", "/angel/"},
		{"/en", "/en/"},
		{"/en/index.html", "/en/"},
		{"/en/angel", "/en/angel/"},
		{"/en/angel/index.html", "/en/angel/"},
		{"/templates", "/templates/"},
		{"/templates/business-analyst", "/templates/business-analyst/"},
		{"/en/templates", "/en/templates/"},
		{"/en/templates/business-analyst", "/en/templates/business-analyst/"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.req, nil))
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != tc.want {
			t.Fatalf("GET %s = %d Location=%q, want 301 %q", tc.req, w.Code, w.Header().Get("Location"), tc.want)
		}
	}

	for _, tc := range []struct {
		path   string
		wantCT string
		substr string
	}{
		{"/angel/", "text/html; charset=utf-8", "KIKO 天使企业 0 号共创计划"},
		{"/en/", "text/html; charset=utf-8", "KIKO English"},
		{"/en/angel/", "text/html; charset=utf-8", "KIKO Angel Enterprise Program"},
		{"/templates/", "text/html; charset=utf-8", "AI 员工模板市场"},
		{"/templates/index.md", "text/markdown; charset=utf-8", "# AI 员工模板市场"},
		{"/templates/business-analyst/", "text/html; charset=utf-8", "经营数据分析师"},
		{"/templates/business-analyst.md", "text/markdown; charset=utf-8", "# 经营数据分析师"},
		{"/en/templates/", "text/html; charset=utf-8", "AI Employee Templates"},
		{"/en/templates/index.md", "text/markdown; charset=utf-8", "# AI Employee Templates"},
		{"/en/templates/business-analyst/", "text/html; charset=utf-8", "Business Data Analyst"},
		{"/en/templates/business-analyst.md", "text/markdown; charset=utf-8", "# Business Data Analyst"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != tc.wantCT || !strings.Contains(w.Body.String(), tc.substr) {
			t.Fatalf("GET %s = %d ct=%q body=%q", tc.path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}

	for _, missing := range []string{"/angel/missing/", "/en/angel/missing/", "/templates/missing/", "/en/templates/missing/"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, missing, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", missing, w.Code)
		}
	}
	if len(resolver.calls) != 0 {
		t.Fatalf("reserved /en and /templates paths unexpectedly queried ResolvePublic: %v", resolver.calls)
	}
}

func TestDefaultRootLandingPageRoutesBySessionAndCustomOverride(t *testing.T) {
	dir := t.TempDir()
	const spaShell = "<!doctype html><title>KIKO SPA</title>"
	const defaultLanding = "<!doctype html><html lang=\"zh-CN\"><title>KIKO Default Landing</title><h1>Default</h1></html>"
	const customLanding = "<!doctype html><title>KIKO Custom Landing</title><h1>Custom</h1>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(spaShell), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "_landing"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_landing", "index.html"), []byte(defaultLanding), 0o600); err != nil {
		t.Fatal(err)
	}

	resolver := &stubLandingResolver{
		found:     false,
		rootFound: false,
		page: service.PublicLandingPage{
			Version:    4,
			PathSuffix: "promo",
			HTML:       customLanding,
			UpdatedAt:  time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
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

	// Unauthenticated GET / without DB override serves built-in default landing page.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != defaultLanding {
		t.Fatalf("anonymous GET / = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" ||
		!strings.Contains(w.Header().Get("Vary"), "Cookie") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("anonymous GET / headers = %v", w.Header())
	}
	if len(authChecks) != 0 {
		t.Fatalf("anonymous GET / unexpectedly checked session: %v", authChecks)
	}

	// HEAD / serves 200 with empty body and private no-store headers.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("anonymous HEAD / = %d len=%d headers=%v", w.Code, w.Body.Len(), w.Header())
	}

	// Expired/invalid cookie falls back to built-in default landing page.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "expired"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != defaultLanding {
		t.Fatalf("expired cookie GET / = %d %q", w.Code, w.Body.String())
	}

	// Valid session enters the SPA workspace directly.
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

	// /?invitation_token=..., /login, and /register still serve SPA shell.
	resolver.rootCalls = 0
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/?invitation_token=tok", nil))
	if w.Code != http.StatusOK || w.Body.String() != spaShell || resolver.rootCalls != 0 {
		t.Fatalf("invitation GET / = %d %q rootCalls=%d", w.Code, w.Body.String(), resolver.rootCalls)
	}
	for _, authPath := range []string{"/login", "/register"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, authPath, nil))
		if w.Code != http.StatusOK || w.Body.String() != spaShell {
			t.Fatalf("GET %s = %d %q, want SPA shell", authPath, w.Code, w.Body.String())
		}
	}

	// Internal _landing storage path is never exposed directly as a public URL.
	resolver.calls = nil
	for _, internalPath := range []string{"/_landing", "/_landing/", "/_landing/index.html"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, internalPath, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", internalPath, w.Code)
		}
	}
	if len(resolver.calls) != 0 {
		t.Fatalf("internal _landing paths unexpectedly queried ResolvePublic: %v", resolver.calls)
	}

	// Enabling custom root landing page overrides built-in default; disabling restores built-in default.
	resolver.found = true
	resolver.rootFound = true
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != customLanding {
		t.Fatalf("custom override GET / = %d %q", w.Code, w.Body.String())
	}

	resolver.rootFound = false
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != defaultLanding {
		t.Fatalf("reverted default GET / = %d %q", w.Code, w.Body.String())
	}

	// Session check error returns 503 instead of showing landing page to a signed-in user.
	authErr = errors.New("db unavailable")
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kiko_session", Value: "valid-session"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("session error status = %d, want 503", w.Code)
	}
	authErr = nil

	// Root lookup DB error returns 503 instead of silently ignoring a configured override.
	resolver.rootErr = errors.New("db unavailable")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("root lookup error status = %d, want 503", w.Code)
	}
	resolver.rootErr = nil

	// Static handler without resolver also serves built-in default landing page on /.
	w = httptest.NewRecorder()
	webFiles(dir).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != defaultLanding {
		t.Fatalf("webFiles GET / = %d %q", w.Code, w.Body.String())
	}
}
