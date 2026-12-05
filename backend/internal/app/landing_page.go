package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type landingPageResolver interface {
	ResolvePublic(context.Context, string) (service.PublicLandingPage, bool, error)
	ResolveRoot(context.Context) (service.PublicLandingPage, bool, error)
}

type sessionValidator func(context.Context, string) (bool, error)

func webFiles(dir string) http.Handler {
	return webFilesWithLanding(dir, nil, nil, nil)
}

func webFilesWithLanding(dir string, resolver landingPageResolver, isAuthenticated sessionValidator, log *slog.Logger) http.Handler {
	var files http.Handler
	if dir != "" {
		files = http.FileServer(http.Dir(dir))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if dir == "" {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/webhooks/") || strings.HasPrefix(r.URL.Path, "/mcp/") {
			http.NotFound(w, r)
			return
		}
		if dir != "" && (strings.HasPrefix(r.URL.Path, "/tasks/") || strings.HasPrefix(r.URL.Path, "/r/")) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		if r.URL.Path == "/" && tryServeRootLandingPage(w, r, dir, resolver, isAuthenticated, log) {
			return
		}
		if dir != "" {
			path := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
			if st, e := os.Stat(path); e == nil && !st.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		if tryServeLandingPage(w, r, resolver, log) {
			return
		}
		if dir == "" || !isSPAEntryPath(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		serveSPAEntry(w, r, dir)
	})
}

func isSPAEntryPath(reqPath string) bool {
	switch reqPath {
	case "/", "/login", "/login/", "/register", "/register/":
		return true
	default:
		return strings.HasPrefix(reqPath, "/invite/") && len(reqPath) > len("/invite/")
	}
}

func serveSPAEntry(w http.ResponseWriter, r *http.Request, dir string) {
	if strings.HasPrefix(r.URL.Path, "/invite/") {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Path != "/" {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
	}
	http.ServeFile(w, r, filepath.Join(dir, "index.html"))
}

func tryServeRootLandingPage(w http.ResponseWriter, r *http.Request, dir string, resolver landingPageResolver, isAuthenticated sessionValidator, log *slog.Logger) bool {
	if resolver == nil || r.URL.Query().Has("invitation_token") {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	page, found, err := resolver.ResolveRoot(ctx)
	if err != nil {
		if log != nil {
			log.ErrorContext(r.Context(), "Root landing page lookup failed", "event", "landing_page.root_lookup_failed", "error_code", "database_unavailable")
		}
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return true
	}
	if !found {
		return false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	rawToken := ""
	if c, cookieErr := r.Cookie("kiko_session"); cookieErr == nil {
		rawToken = c.Value
	}
	if rawToken != "" && isAuthenticated != nil {
		authed, authErr := isAuthenticated(ctx, rawToken)
		if authErr != nil {
			if log != nil {
				log.ErrorContext(r.Context(), "Root landing session check failed", "event", "landing_page.session_check_failed", "error_code", "database_unavailable")
			}
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return true
		}
		if authed {
			if dir == "" {
				http.NotFound(w, r)
				return true
			}
			serveNoStoreHTMLFile(w, r, filepath.Join(dir, "index.html"))
			return true
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "landing.html", time.Time{}, strings.NewReader(page.HTML))
	return true
}

func serveNoStoreHTMLFile(w http.ResponseWriter, r *http.Request, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(data))
}

func tryServeLandingPage(w http.ResponseWriter, r *http.Request, resolver landingPageResolver, log *slog.Logger) bool {
	if resolver == nil {
		return false
	}
	suffix, trailingSlash, ok := service.LandingPageCandidateSuffix(r.URL.Path)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	page, found, err := resolver.ResolvePublic(ctx, suffix)
	if err != nil {
		if log != nil {
			log.ErrorContext(r.Context(), "Landing page lookup failed", "event", "landing_page.lookup_failed", "path_suffix", suffix, "error_code", "database_unavailable")
		}
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return true
	}
	if !found {
		return false
	}
	if trailingSlash {
		target := "/" + page.PathSuffix
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.Redirect(w, r, target, http.StatusFound)
		return true
	}
	sum := sha256.Sum256([]byte(page.HTML))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", fmt.Sprintf(`"landing-v%d-%x"`, page.Version, sum[:8]))
	http.ServeContent(w, r, "landing.html", page.UpdatedAt, strings.NewReader(page.HTML))
	return true
}
