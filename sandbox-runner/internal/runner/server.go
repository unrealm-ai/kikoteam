package runner

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

type server struct {
	config              Config
	scope               scope
	ctx                 context.Context
	boot, project, temp string
	backend             *http.Client
	log                 *slog.Logger
	mu                  sync.Mutex
	bindings            map[string]*binding
	closing             bool
	stopped             chan struct{}
	lifetime            *os.File
}

func Run(ctx context.Context, path string) error {
	c, err := load(path)
	if err != nil {
		return err
	}
	s := &server{config: c, ctx: ctx, boot: uuid(), backend: &http.Client{Timeout: 10 * time.Second}, log: slog.New(slog.NewJSONHandler(os.Stderr, nil)), bindings: map[string]*binding{}, stopped: make(chan struct{})}
	if raw := os.Getenv("KIKO_RUNNER_PARENT_PID"); raw != "" {
		parent, err := strconv.Atoi(raw)
		if err != nil || parent < 1 || os.Getppid() != parent {
			return errors.New("engine parent exited before runner startup")
		}
		s.lifetime = os.NewFile(3, "engine-lifetime")
		defer func() { _ = s.lifetime.Close() }() //nolint:errcheck // Inherited descriptor is also closed on process exit.
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		s.ctx = ctx
		go watchParent(ctx, parent, cancel)
	}
	configStarted := time.Now()
	s.scope, err = s.fetch(ctx)
	configElapsed := time.Since(configStarted)
	if err != nil {
		s.log.InfoContext(ctx, "Runner initialization measured", "event", "runner.startup_timing", "sandbox_id", c.EnvironmentID,
			"backend_config_ms", configElapsed.Milliseconds(), "ready", false)
		return err
	}
	localStarted := time.Now()
	// An orphaned container can outlive its Engine. Drop its local resources
	// when its existing configuration scope expires, even across a partition.
	if c.Mode == environment.Podman {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go s.watchContainerScope(ctx, cancel)
	}
	s.project, err = s.scope.directory(c.Root)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.project, 0700); err != nil {
		return err
	}
	// Unix socket paths include this directory and must fit even with a long Engine temp root.
	s.temp, err = os.MkdirTemp("/tmp", "kr-")
	if err != nil {
		return err
	}
	defer func() {
		if e := os.RemoveAll(s.temp); e != nil {
			s.log.Warn("Runner temporary directory cleanup failed", "event", "runner.cleanup_failed")
		}
	}()
	address := "127.0.0.1:0"
	if c.Mode == environment.Podman {
		address = "0.0.0.0:" + environment.ContainerPort
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	if c.Mode == environment.Podman {
		mux.HandleFunc("/sessions/{session_id}/mcp", s.containerMCP)
		mux.HandleFunc("GET /identity", s.handle(func(*http.Request) (any, error) {
			return map[string]any{"environment_id": s.scope.ID, "instance_generation": strconv.FormatInt(c.InstanceGeneration, 10), "engine_id": c.EngineID, "boot_id": s.boot}, nil
		}))
	}
	mux.HandleFunc("POST /sessions/{session_id}/prepare", s.handle(s.prepare))
	mux.HandleFunc("POST /sessions/{session_id}/execution-window", s.handle(s.open))
	mux.HandleFunc("POST /sessions/{session_id}/close-window", s.handle(s.closeWindow))
	mux.HandleFunc("GET /sessions/{session_id}/state", s.handle(s.stateOf))
	mux.HandleFunc("POST /sessions/{session_id}/process-completions/ack", s.handle(s.ackProcessCompletions))
	mux.HandleFunc("POST /sessions/{session_id}/stop", s.handle(s.stop))
	mux.HandleFunc("POST /sessions/{session_id}/release", s.handle(s.release))
	mux.HandleFunc("POST /shutdown", s.handle(s.shutdown))
	httpServer := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.Serve(listener) }()
	if err = json.NewEncoder(os.Stdout).Encode(map[string]string{"event": "runner.ready", "url": "http://" + listener.Addr().String(), "boot_id": s.boot, "project": s.project}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "Runner initialization measured", "event", "runner.startup_timing", "sandbox_id", c.EnvironmentID,
		"backend_config_ms", configElapsed.Milliseconds(), "local_setup_ms", time.Since(localStarted).Milliseconds(), "ready", true)
	select {
	case <-ctx.Done():
	case <-s.stopped:
	case err = <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("Runner listener failed", "event", "runner.listener_failed")
		}
	}
	cleanup, cancel := deadline(ctx)
	defer cancel()
	stopErr := s.closeBindings(cleanup)
	return errors.Join(stopErr, httpServer.Shutdown(cleanup))
}

type operation func(*http.Request) (any, error)

func (s *server) watchContainerScope(ctx context.Context, cancel context.CancelFunc) {
	tick := time.NewTicker(environment.LossTimeout / 3)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := s.fetch(ctx); err == nil {
				last = time.Now()
			} else if errors.Is(err, errScopeReleased) || time.Since(last) >= environment.LossTimeout {
				cancel()
				return
			}
		}
	}
}

func watchParent(ctx context.Context, parent int, cancel context.CancelFunc) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if os.Getppid() != parent {
				cancel()
				return
			}
		}
	}
}

func (s *server) handle(op operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.config.ManagementToken)) != 1 {
			w.WriteHeader(401)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		out, err := op(r.WithContext(ctx))
		if err != nil {
			w.WriteHeader(409)
			out = map[string]any{"error": map[string]string{"code": "execution_unresolved", "message": "Runner operation could not be confirmed"}}
			s.log.Warn("Runner operation not confirmed", "event", "runner.request_failed", "route", r.Pattern)
		}
		if err = json.NewEncoder(w).Encode(out); err != nil {
			s.log.Debug("Runner response closed", "event", "http.closed")
		}
	}
}
func (s *server) get(ctx context.Context, id string, create bool) (*binding, error) {
	return s.getBinding(ctx, id, create, &bindingTiming{})
}
func (s *server) getBinding(ctx context.Context, id string, create bool, timing *bindingTiming) (*binding, error) {
	if !validID(id) {
		return nil, errors.New("invalid session")
	}
	lockStarted := time.Now()
	s.mu.Lock()
	timing.lock = time.Since(lockStarted)
	defer s.mu.Unlock()
	if s.closing {
		return nil, errors.New("runner closing")
	}
	b := s.bindings[id]
	if b != nil {
		timing.state = "reused"
		return b, nil
	}
	if !create {
		return nil, nil
	}
	timing.state = "new"
	configStarted := time.Now()
	cfg, err := s.fetch(ctx)
	timing.config = time.Since(configStarted)
	if err != nil {
		return nil, err
	}
	if cfg.Lifecycle != "active" {
		return nil, errors.New("parent archived")
	}
	allowed := false
	for _, v := range cfg.Sessions {
		if v.SessionID == id && v.Lifecycle == "active" && v.EngineID != nil && *v.EngineID == s.config.EngineID {
			allowed = true
		}
	}
	if !allowed {
		return nil, errors.New("session not assigned")
	}
	builtinStarted := time.Now()
	b, err = s.startBuiltin(ctx, id, &timing.stages)
	timing.builtin = time.Since(builtinStarted)
	if err == nil {
		s.bindings[id] = b
	}
	return b, err
}
func (s *server) prepare(r *http.Request) (any, error) {
	started := time.Now()
	id := r.PathValue("session_id")
	if !validID(id) {
		return nil, errors.New("invalid session")
	}
	var timing bindingTiming
	b, err := s.getBinding(r.Context(), id, true, &timing)
	s.log.LogAttrs(r.Context(), slog.LevelInfo, "Session binding preparation measured",
		append(timing.attrs(), slog.String("event", "runner.prepare_timing"), slog.String("sandbox_id", s.scope.ID),
			slog.String("session_id", id), slog.Int64("elapsed_ms", time.Since(started).Milliseconds()), slog.Bool("ready", err == nil))...)
	if err != nil {
		return nil, err
	}
	address := b.url
	if s.config.Mode == environment.Podman {
		address = "/sessions/" + r.PathValue("session_id") + "/mcp"
	}
	return map[string]string{"url": address, "token": b.token}, nil
}
func (s *server) open(r *http.Request) (_ any, resultErr error) {
	var in struct {
		AssignmentID string `json:"assignment_id"`
		Generation   int64  `json:"generation,string"`
		HarnessID    string `json:"harness_instance_id"`
		TurnID       string `json:"turn_id"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !validID(in.AssignmentID) || !validID(in.HarnessID) || !validID(in.TurnID) || in.Generation < 1 {
		return nil, errors.New("invalid execution identity")
	}
	id := r.PathValue("session_id")
	if !validID(id) {
		return nil, errors.New("invalid session")
	}
	started := time.Now()
	var bindingStages bindingTiming
	var bindingElapsed, bindingLock, configElapsed, publishElapsed time.Duration
	defer func(ctx context.Context) {
		s.log.LogAttrs(ctx, slog.LevelInfo, "Execution window opening measured",
			append(bindingStages.attrs(), slog.String("event", "runner.open_window_timing"), slog.String("sandbox_id", s.scope.ID),
				slog.String("session_id", id), slog.String("assignment_id", in.AssignmentID), slog.Int64("generation", in.Generation),
				slog.String("turn_id", in.TurnID), slog.Int64("binding_ms", bindingElapsed.Milliseconds()),
				slog.Int64("binding_lock_wait_ms", bindingLock.Milliseconds()), slog.Int64("window_config_ms", configElapsed.Milliseconds()),
				slog.Int64("window_publish_ms", publishElapsed.Milliseconds()), slog.Int64("elapsed_ms", time.Since(started).Milliseconds()),
				slog.Bool("ready", resultErr == nil))...)
	}(r.Context())
	b, err := s.getBinding(r.Context(), id, true, &bindingStages)
	bindingElapsed = time.Since(started)
	if err != nil {
		return nil, err
	}
	bindingLockStarted := time.Now()
	b.mu.Lock()
	bindingLock = time.Since(bindingLockStarted)
	defer b.mu.Unlock()
	configStarted := time.Now()
	cfg, err := s.fetch(r.Context())
	configElapsed = time.Since(configStarted)
	if err != nil {
		return nil, err
	}
	allowed := false
	for _, v := range cfg.Sessions {
		if v.SessionID == r.PathValue("session_id") && v.Lifecycle == "active" && v.AssignmentID != nil && *v.AssignmentID == in.AssignmentID && v.Generation == in.Generation && v.EngineID != nil && *v.EngineID == s.config.EngineID {
			allowed = !v.Chat || (v.ChatTurnID != nil && *v.ChatTurnID == in.TurnID)
		}
	}
	if cfg.Lifecycle != "active" || !allowed {
		return nil, errors.New("execution no longer admitted")
	}
	old := b.window
	if !old.Open || old.AssignmentID != in.AssignmentID || old.Generation != in.Generation || old.HarnessID != in.HarnessID || old.TurnID != in.TurnID {
		b.window = window{Revision: old.Revision + 1, AssignmentID: in.AssignmentID, Generation: in.Generation, HarnessID: in.HarnessID, TurnID: in.TurnID, Open: true, Token: b.token}
	}
	publishStarted := time.Now()
	result, err := b.call(r.Context(), "/execution-window", b.window)
	publishElapsed = time.Since(publishStarted)
	return result, err
}

// Close only this Turn's admission. Background processes remain owned by their Session.
func (s *server) closeWindow(r *http.Request) (any, error) {
	var in struct {
		TurnID string `json:"turn_id"`
	}
	if err := decode(r, &in); err != nil || !validID(in.TurnID) {
		return nil, errors.New("invalid turn")
	}
	b, err := s.get(r.Context(), r.PathValue("session_id"), false)
	if err != nil || b == nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.window.TurnID != in.TurnID {
		return nil, nil
	}
	if b.window.Open {
		b.window.Open = false
		b.window.Revision++
	}
	return b.call(r.Context(), "/execution-window", b.window)
}

func (s *server) stateOf(r *http.Request) (any, error) {
	b, err := s.get(r.Context(), r.PathValue("session_id"), false)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return activity{Verified: true}, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.call(r.Context(), "/state", nil)
}

type processCompletionAck struct {
	ProcessIDs []string `json:"process_ids"`
}

func (s *server) ackProcessCompletions(r *http.Request) (any, error) {
	var in processCompletionAck
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.ProcessIDs) == 0 || len(in.ProcessIDs) > 16 {
		return nil, errors.New("invalid process IDs")
	}
	for _, id := range in.ProcessIDs {
		if !validID(id) {
			return nil, errors.New("invalid process ID")
		}
	}
	b, err := s.get(r.Context(), r.PathValue("session_id"), false)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errors.New("session binding is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err = b.call(r.Context(), "/process-completions/ack", in); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (s *server) stop(r *http.Request) (any, error) {
	b, err := s.get(r.Context(), r.PathValue("session_id"), false)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return activity{Verified: true}, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stop(r.Context())
}
func (s *server) release(r *http.Request) (any, error) {
	id := r.PathValue("session_id")
	if !validID(id) {
		return nil, errors.New("invalid session")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.bindings[id]
	if b == nil {
		return activity{Verified: true}, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	state, err := b.stop(r.Context())
	if err != nil {
		return nil, err
	}
	if err = b.abort(r.Context()); err != nil {
		return nil, err
	}
	b.transport.CloseIdleConnections()
	delete(s.bindings, id)
	return state, nil
}
func (s *server) shutdown(r *http.Request) (any, error) {
	var in struct {
		Reclaim bool `json:"reclaim"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Reclaim {
		cfg, err := s.fetch(r.Context())
		if err != nil {
			return nil, err
		}
		if !cfg.ReclaimAllowed {
			return nil, errors.New("reclaim not authorized")
		}
	}
	if err := s.closeBindings(r.Context()); err != nil {
		return nil, err
	}
	select {
	case <-s.stopped:
	default:
		close(s.stopped)
	}
	return map[string]bool{"stopped": true}, nil
}
func (s *server) closeBindings(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	var result error
	for id, b := range s.bindings {
		b.mu.Lock()
		_, err := b.stop(ctx)
		err = errors.Join(err, b.abort(ctx))
		if b.transport != nil {
			b.transport.CloseIdleConnections()
		}
		b.mu.Unlock()
		if err != nil {
			result = errors.Join(result, fmt.Errorf("session %s cleanup unresolved", id))
		} else {
			delete(s.bindings, id)
		}
	}
	return result
}
func decode(r *http.Request, out any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON")
	}
	return nil
}
