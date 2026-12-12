package runner

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// The Engine publishes one loopback port for the whole environment. Resolve
// only existing Session bindings; the builtin authenticates the original token.
func (s *server) containerMCP(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || host != "127.0.0.1" || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" {
		http.Error(w, "invalid MCP origin", http.StatusForbidden)
		return
	}
	b, err := s.get(r.Context(), r.PathValue("session_id"), false)
	if err != nil || b == nil {
		http.NotFound(w, r)
		return
	}
	target, err := url.Parse(b.url)
	if err != nil {
		http.Error(w, "endpoint unavailable", http.StatusServiceUnavailable)
		return
	}
	if err = http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
		http.Error(w, "stream unavailable", http.StatusServiceUnavailable)
		return
	}
	proxy := httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
		req.Out.URL.Scheme = target.Scheme
		req.Out.URL.Host = target.Host
		req.Out.URL.Path = target.Path
		req.Out.URL.RawPath = ""
		req.Out.Host = target.Host
	}}
	proxy.ServeHTTP(w, r)
}
