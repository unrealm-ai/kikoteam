// Package app assembles and runs the Agent Engine process.
package app

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/runtime"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

type Config struct {
	DSN, BackendURL, Token, Address, HostID, Root, RepoRoot string
	SandboxMode, SandboxImage, SandboxBackendURL            string
	Capacity                                                int
	Idle                                                    time.Duration
}

func Load() (Config, error) {
	c := Config{DSN: os.Getenv("DATABASE_URL"), BackendURL: strings.TrimRight(os.Getenv("KIKO_BACKEND_URL"), "/"), Token: os.Getenv("KIKO_ENGINE_TOKEN"), Address: os.Getenv("KIKO_ENGINE_ADDRESS"), HostID: os.Getenv("KIKO_ENGINE_HOST_ID"), Root: os.Getenv("KIKO_STORAGE_LOCAL_ROOT"), RepoRoot: os.Getenv("KIKO_REPO_ROOT"), Capacity: 100, Idle: time.Minute}
	if c.DSN == "" || c.BackendURL == "" || len(c.Token) < 32 {
		return c, errors.New("DATABASE_URL, KIKO_BACKEND_URL and KIKO_ENGINE_TOKEN (32+ bytes) required")
	}
	if c.Address == "" {
		c.Address = "127.0.0.1:0"
	}
	if c.HostID == "" {
		v, err := os.Hostname()
		if err != nil {
			return c, err
		}
		c.HostID = v
	}
	if c.Root == "" {
		c.Root = "~/.kiko"
	}
	if c.Root == "~" || strings.HasPrefix(c.Root, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return c, err
		}
		c.Root = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(c.Root, "~"), "/"))
	}
	var err error
	c.Root, err = filepath.Abs(c.Root)
	if err != nil {
		return c, err
	}
	if c.RepoRoot == "" {
		c.RepoRoot = "."
	}
	c.RepoRoot, err = filepath.Abs(c.RepoRoot)
	if err != nil {
		return c, err
	}
	if raw := os.Getenv("KIKO_ENGINE_CAPACITY"); raw != "" {
		c.Capacity, err = strconv.Atoi(raw)
		if err != nil || c.Capacity < 1 {
			return c, errors.New("invalid Engine capacity")
		}
	}
	if raw := os.Getenv("KIKO_ENGINE_IDLE_TIMEOUT"); raw != "" {
		c.Idle, err = time.ParseDuration(raw)
		if err != nil || c.Idle < time.Second {
			return c, errors.New("invalid Engine idle timeout")
		}
	}
	c.SandboxMode = os.Getenv("KIKO_SANDBOX_MODE")
	switch c.SandboxMode {
	case "", environment.Process:
		c.SandboxMode = environment.Process
	case environment.Podman:
		c.SandboxImage = os.Getenv("KIKO_SANDBOX_IMAGE")
		if c.SandboxImage == "" {
			c.SandboxImage = "localhost/kikoteam/sandbox:local"
		}
		c.SandboxBackendURL = strings.TrimRight(os.Getenv("KIKO_SANDBOX_BACKEND_URL"), "/")
		if c.SandboxBackendURL != "" {
			u, e := url.Parse(c.SandboxBackendURL)
			if e != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "http" && u.Scheme != "https") {
				return c, errors.New("invalid KIKO_SANDBOX_BACKEND_URL")
			}
		}
	default:
		return c, errors.New("KIKO_SANDBOX_MODE must be process or podman")
	}
	return c, nil
}

type runtimeFailure struct {
	operation string
	cause     error
}

func (e *runtimeFailure) Error() string { return e.cause.Error() }
func (e *runtimeFailure) Unwrap() error { return e.cause }

func RuntimeFailureAttrs(err error) []any {
	operation := "run"
	var failure *runtimeFailure
	if errors.As(err, &failure) {
		operation = failure.operation
	}
	code := "operation_failed"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code = "timeout"
	case errors.Is(err, context.Canceled):
		code = "canceled"
	case errors.Is(err, syscall.EADDRINUSE):
		code = "address_in_use"
	case errors.Is(err, os.ErrPermission):
		code = "permission_denied"
	case errors.Is(err, os.ErrNotExist):
		code = "not_found"
	}
	return []any{"operation", operation, "error_code", code}
}

func Run(ctx context.Context, c Config, log *slog.Logger) error {
	ctx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	for _, name := range []string{"agent-engine/node_modules/.bin/pi", "agent-engine/scripts/pi.sh"} {
		if _, err := os.Stat(filepath.Join(c.RepoRoot, name)); err != nil {
			return &runtimeFailure{"check_runtime_dependencies", err}
		}
	}
	db, err := sql.Open("pgx", c.DSN)
	if err != nil {
		return &runtimeFailure{"open_database", err}
	}
	defer func() {
		if e := db.Close(); e != nil {
			log.Warn("Engine database close failed", "event", "shutdown.database_failed")
		}
	}()
	db.SetMaxOpenConns(20)
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.Address)
	if err != nil {
		return &runtimeFailure{"listen_http", err}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	var ready atomic.Bool
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if e := server.Shutdown(cleanup); e != nil {
			log.Warn("Engine HTTP close failed", "event", "shutdown.http_failed")
		}
	}()
	id := runtime.NewID()
	if err := os.MkdirAll(c.Root, 0700); err != nil {
		return &runtimeFailure{"prepare_storage_root", err}
	}
	if err := runtime.ValidateNodeRoots(c.Root); err != nil {
		return &runtimeFailure{"validate_storage_roots", err}
	}
	backend := &integration.Backend{URL: c.BackendURL, Token: c.Token, EngineID: id, HTTP: &http.Client{Timeout: 15 * time.Second}}
	sandboxes := &runtime.Sandboxes{Backend: backend, Root: c.Root, Binary: filepath.Join(c.RepoRoot, "sandbox-runner/bin/sandbox-runner"), Builtin: filepath.Join(c.RepoRoot, "sandbox-runner/builtin-mcp/dist/http-main.js"), Log: log}
	if c.SandboxMode == environment.Podman {
		sandboxes.Podman = &runtime.Podman{Image: c.SandboxImage, BackendURL: c.SandboxBackendURL}
	} else {
		sandboxes.Lifetime, err = lockLifetime(c.Root, id)
		if err != nil {
			return &runtimeFailure{"lock_engine_lifetime", err}
		}
		defer func() { _ = sandboxes.Lifetime.Close() }() //nolint:errcheck // Process mode transfers this descriptor to its children.
	}
	codexMCP, stopCodexMCP := optionalCodexBridge(ctx, c.BackendURL, log)
	defer stopCodexMCP()
	worker := &runtime.Worker{Store: &repository.Store{DB: db, EngineID: id}, Backend: backend, Sandboxes: sandboxes, Root: c.Root, Pi: filepath.Join(c.RepoRoot, "agent-engine/node_modules/.bin/pi"), Launcher: filepath.Join(c.RepoRoot, "agent-engine/scripts/pi.sh"), Idle: c.Idle, Log: log, CodexMCP: codexMCP}
	endpoint := "http://" + listener.Addr().String()
	registered := false
	var podmanReady atomic.Bool
	podmanReady.Store(sandboxes.Podman == nil)
	seq := int64(0)
	runtimeWake := make(chan sessionWake, 128)
	var wg sync.WaitGroup
	if sandboxes.Podman != nil {
		wg.Go(func() { probePodman(ctx, sandboxes.Podman, &podmanReady, log) })
	}
	defer func() {
		cancelWorkers()
		wg.Wait()
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer stop()
		if err := sandboxes.Close(cleanup); err != nil {
			log.Error("Sandbox cleanup unresolved", "event", "sandbox.cleanup_failed")
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			log.Info("Engine shutdown started", "event", "shutdown.started", "engine_id", id)
			ready.Store(false)
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			seq++
			err = backend.Call(cleanup, "POST", "/engines/"+id+"/heartbeat", map[string]any{"heartbeat_seq": strconv.FormatInt(seq, 10), "accepting": false}, nil)
			stop()
			if err != nil {
				log.Warn("Engine drain notification pending", "event", "engine.drain_pending")
			}
			return nil
		}
		accepting := podmanReady.Load()
		if !registered && accepting {
			err = backend.Call(ctx, "POST", "/engines", map[string]any{"engine_id": id, "host_id": c.HostID, "endpoint": endpoint, "capacity": c.Capacity, "accepting": true, "heartbeat_seq": "0", "sandbox_mode": c.SandboxMode}, nil)
			if err == nil {
				registered = true
				log.Info("Engine registered", "event", "engine.registered", "engine_id", id)
			}
		}
		if registered {
			seq++
			err = backend.Call(ctx, "POST", "/engines/"+id+"/heartbeat", map[string]any{"heartbeat_seq": strconv.FormatInt(seq, 10), "accepting": accepting}, nil)
			wasReady := ready.Swap(err == nil && accepting)
			if err == nil && accepting && !wasReady {
				signalSession(runtimeWake, sessionWake{discover: true})
			}
			if seq == 1 {
				wg.Go(func() { watchRuntimeWake(ctx, c.DSN, runtimeWake, log) })
				wg.Go(func() { discoverRuntime(ctx, &ready, runtimeWake, backend, worker, log) })
				wg.Go(func() { reapRuntime(ctx, sandboxes, log) })
			}
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("Backend execution control temporarily unavailable", "event", "engine.backend_unavailable")
		}
		select {
		case <-ctx.Done():
		case err = <-serveErr:
			if !errors.Is(err, http.ErrServerClosed) {
				return &runtimeFailure{"serve_http", err}
			}
			return nil
		case <-tick.C:
		}
	}
}

// Refuse CX tool execution when its bridge cannot start, without making
// the Engine unavailable to Pi.
func optionalCodexBridge(ctx context.Context, backend string, log *slog.Logger) (*codexlab.MCPBridge, func()) {
	disabled := func() {}
	addr := os.Getenv("KIKO_CODEX_MCP_BRIDGE_LISTEN")
	if addr == "" {
		return nil, disabled
	}
	bridge, err := codexlab.NewMCPBridge(os.Getenv("KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN"), os.Getenv("KIKO_CODEX_MCP_BRIDGE_HOST_ORIGIN"), backend)
	if err != nil {
		log.Warn("Codex MCP bridge disabled", "event", "codex.mcp_bridge_unavailable", "error_code", "invalid_origin")
		return nil, disabled
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Warn("Codex MCP bridge disabled", "event", "codex.mcp_bridge_unavailable", "error_code", "cannot_listen")
		return nil, disabled
	}
	server := &http.Server{Handler: bridge, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Codex MCP bridge stopped", "event", "codex.mcp_bridge_failed")
		}
	}()
	return bridge, func() { _ = server.Close() }
}

// Probe Podman off the heartbeat loop so slow host container commands cannot
// stall heartbeats past the 15-second loss timeout.
func probePodman(ctx context.Context, podman *runtime.Podman, ready *atomic.Bool, log *slog.Logger) {
	check := func() {
		err := podman.Check(ctx)
		ready.Store(err == nil)
		if err != nil && ctx.Err() == nil {
			log.Warn("Podman unavailable", "event", "environment.unavailable", "error", err)
		}
	}
	check()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			check()
		}
	}
}
