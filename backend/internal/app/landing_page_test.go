package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type stubLandingResolver struct {
	page  service.PublicLandingPage
	found bool
	err   error
	calls []string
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

func TestWebFilesServesConfiguredLandingPage(t *testing.T) {
	dir := t.TempDir()
	const spaShell = "<!doctype html><title>KIKO SPA</title>"
	const landingHTML = "<!doctype html><title>KIKO Landing</title><h1>Welcome</h1>"
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(spaShell), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "robots.txt"), []byte("User-agent: *\n"), 0o600); err != nil {
		t.Fatal(err)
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
	handler := webFilesWithLanding(dir, resolver, nil)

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

	// Non-matching route falls through to SPA shell.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/other", nil))
	if w.Code != http.StatusOK || w.Body.String() != spaShell {
		t.Fatalf("GET /other = %d %q", w.Code, w.Body.String())
	}

	// Root, static assets, and reserved SPA entry routes must never query the resolver.
	resolver.calls = nil
	for _, path := range []string{"/", "/robots.txt", "/tasks/secret", "/r/code", "/invite/tok", "/assets/missing.js"} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if len(resolver.calls) != 0 {
			t.Fatalf("path %q unexpectedly queried landing resolver: %v", path, resolver.calls)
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

func TestLandingPageWorksWithoutStaticWebDir(t *testing.T) {
	resolver := &stubLandingResolver{
		found: true,
		page: service.PublicLandingPage{
			Version:    1,
			PathSuffix: "landing",
			HTML:       "<h1>Standalone</h1>",
		},
	}
	handler := webFilesWithLanding("", resolver, nil)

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
