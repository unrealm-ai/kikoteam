package codexlab

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// MCPBridge publishes only per-session routes created by Engine. It does not
// accept a destination or credentials from the caller.
type MCPBridge struct {
	mu          sync.RWMutex
	routes      map[string]http.Handler
	inner, host string
	backend     *url.URL
}

func NewMCPBridge(inner, host, backend string) (*MCPBridge, error) {
	for _, origin := range []string{inner, host} {
		if origin == "" {
			continue
		}
		u, e := url.Parse(origin)
		if e != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) || u.Port() == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("invalid Codex MCP bridge origin")
		}
	}
	if inner == "" {
		return nil, errors.New("Codex MCP bridge requires an internal origin")
	}
	peer, err := url.Parse(backend)
	if err != nil {
		return nil, err
	}
	return &MCPBridge{routes: map[string]http.Handler{}, inner: inner, host: host, backend: peer}, nil
}

func (b *MCPBridge) Register(servers map[string]MCPServer, onHost bool) (map[string]MCPServer, func(), error) {
	registered, _, cleanup, err := b.RegisterTurn(servers, onHost)
	return registered, cleanup, err
}

func (b *MCPBridge) RegisterTurn(servers map[string]MCPServer, onHost bool) (map[string]MCPServer, *TurnGate, func(), error) {
	origin := b.inner
	if onHost {
		origin = b.host
	}
	if origin == "" {
		return nil, nil, nil, errors.New("host Codex MCP bridge is not configured")
	}
	gate := &TurnGate{}
	var paths []string
	cleanup := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, path := range paths {
			delete(b.routes, path)
		}
	}
	result := make(map[string]MCPServer, len(servers))
	for name, server := range servers {
		handler, err := b.proxy(name, server)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		var entropy [32]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		path := "/kiko-codex-mcp/" + hex.EncodeToString(entropy[:])
		b.mu.Lock()
		b.routes[path] = limitMCPTools(handler, server.Tools, gate, name, time.Duration(server.ToolTimeoutSeconds)*time.Second, server.FilterCall)
		b.mu.Unlock()
		paths = append(paths, path)
		server.URL, server.Headers, server.FilterCall = origin+path, nil, nil
		result[name] = server
	}
	return result, gate, cleanup, nil
}

func (b *MCPBridge) proxy(name string, server MCPServer) (http.Handler, error) {
	target, err := url.Parse(server.URL)
	if err != nil || target.Scheme != "http" || target.User != nil || target.Fragment != "" || target.Path == "" || (target.Hostname() != "localhost" && !net.ParseIP(target.Hostname()).IsLoopback() && (target.Host != b.backend.Host || target.Scheme != b.backend.Scheme)) {
		return nil, errors.New("untrusted Codex MCP destination")
	}
	if name == "kiko_card_boundary" && (target.Host != b.backend.Host || target.Scheme != b.backend.Scheme || !strings.HasPrefix(target.Path, "/mcp/human-confirmations/boundary/") || server.Headers["Authorization"] == "") {
		return nil, errors.New("untrusted task-card boundary MCP")
	}
	transport := mcpTransport
	if server.ToolTimeoutSeconds > 0 {
		// The scoped request context supplies the call deadline for slow
		// business tools; discovery keeps the usual header budget.
		transport = mcpLongCallTransport
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = target.Scheme, target.Host
			r.Out.URL.Path, r.Out.URL.RawPath, r.Out.URL.RawQuery = target.Path, target.RawPath, target.RawQuery
			r.Out.Host = target.Host
			for _, key := range []string{"Authorization", "Cookie", "Origin", "X-Api-Key", "Proxy-Authorization"} {
				r.Out.Header.Del(key)
			}
			for key := range r.Out.Header {
				if strings.HasPrefix(strings.ToLower(key), "x-kiko-") {
					r.Out.Header.Del(key)
				}
			}
			if name == "kiko_card_boundary" {
				r.Out.Header.Set("Accept-Encoding", "identity")
			}
			for key, value := range server.Headers {
				r.Out.Header.Set(key, value)
			}
		},
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "MCP unavailable", http.StatusBadGateway)
		},
		FlushInterval: -1,
	}
	if name == "kiko_card_boundary" {
		proxy.ModifyResponse = consumeBoundary
	}
	return proxy, nil
}

const mcpHeaderBudget = 45 * time.Second

var (
	mcpTransport         = newMCPTransport(mcpHeaderBudget)
	mcpLongCallTransport = newMCPTransport(0)
)

func newMCPTransport(headerBudget time.Duration) *http.Transport {
	return &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, ResponseHeaderTimeout: headerBudget, IdleConnTimeout: 30 * time.Second}
}

func (b *MCPBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || !strings.HasPrefix(r.URL.Path, "/kiko-codex-mcp/") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet && r.Method != http.MethodDelete {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	b.mu.RLock()
	route := b.routes[r.URL.Path]
	b.mu.RUnlock()
	if route == nil {
		http.NotFound(w, r)
		return
	}
	route.ServeHTTP(w, r)
}

// Preserve the narrowed catalogue even if a client sends tools/call directly.
func limitMCPTools(next http.Handler, allowed []string, gate *TurnGate, server string, callBudget time.Duration, filter func(context.Context, string, json.RawMessage) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		budget := mcpHeaderBudget
		if r.Method == http.MethodPost {
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
			if err != nil {
				http.Error(w, "invalid MCP body", http.StatusBadRequest)
				return
			}
			var call struct {
				ID     json.RawMessage
				Method string
				Params struct {
					Name      string
					Arguments json.RawMessage
				}
			}
			if json.Unmarshal(raw, &call) != nil || call.Method == "" {
				http.Error(w, "invalid MCP request", http.StatusBadRequest)
				return
			}
			switch call.Method {
			case "initialize", "notifications/initialized", "notifications/cancelled", "ping", "tools/list":
			case "tools/call":
				budget = callBudget
				permitted := false
				for _, name := range allowed {
					if call.Params.Name == name {
						permitted = true
						break
					}
				}
				if !permitted {
					http.Error(w, "tool not available", http.StatusForbidden)
					return
				}
				boundary, release, ok := gate.admit(server, call.Params.Name, call.Params.Arguments)
				if !ok {
					http.Error(w, "此轮有尚未收尾的确认、交接或工具调用。不要并行执行该操作。", http.StatusConflict)
					return
				}
				defer release()
				if filter != nil && !filter(r.Context(), call.Params.Name, call.Params.Arguments) {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": map[string]any{
						"isError": true, "content": []map[string]string{{"type": "text", "text": "当前轮未获准读取该技能或文件。"}},
					}})
					return
				}
				if boundary != nil {
					r = r.WithContext(context.WithValue(r.Context(), boundaryContextKey{}, boundary))
				}
			default:
				http.Error(w, "MCP method not available", http.StatusForbidden)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		if callBudget > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), budget)
			defer cancel()
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}
