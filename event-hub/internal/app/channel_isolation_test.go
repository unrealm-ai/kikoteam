package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/unrealm-ai/kikoteam/event-hub/internal/channel"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/election"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/testpg"
)

type observedChannelTerm struct {
	*channel.Supervisor
	runPID chan int
}

func (w observedChannelTerm) Run(ctx context.Context, s *election.Session) error {
	w.runPID <- s.PID()
	return w.Supervisor.Run(ctx, s)
}

func TestHubChannelClaimFailuresKeepIngressUntilRealLeaderLoss(t *testing.T) {
	dsn, db := testpg.New(t)
	binding := channel.Binding{
		ID: "test-binding", Enabled: true, Provider: "feishu", Revision: 1, Generation: 1, RulesVersion: 1,
		Credentials: channel.Credentials{AppID: "test-app", AppSecret: "not-a-credential"},
	}
	retry := map[string]*atomic.Int32{
		"/api/internal/v1/channel-deliveries/claim": {},
		"/api/internal/v1/channel-history/claim":    {},
		"/api/internal/v1/channel-groups/claim":     {},
	}
	failed := make(chan string, len(retry))
	recovered := make(chan string, len(retry))
	var inboxes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := retry[r.URL.Path]; v != nil {
			switch v.Add(1) {
			case 1:
				http.Error(w, "test-only unavailable", http.StatusServiceUnavailable)
				failed <- r.URL.Path
				return
			case 2:
				recovered <- r.URL.Path
			}
		}
		var body any = map[string]any{"items": []any{}}
		switch r.URL.Path {
		case "/api/internal/v1/channel-bindings":
			body = channel.Snapshot{Revision: 1, Items: []channel.Binding{binding}}
		case "/api/internal/v1/channel-inbox":
			inboxes.Add(1)
			body = map[string]string{"id": "11111111-1111-4111-8111-111111111111", "status": "accepted"}
		}
		if err := json.NewEncoder(w).Encode(body); err != nil && r.Context().Err() == nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	b, err := channel.NewBackend(srv.URL, "test-only")
	if err != nil {
		t.Fatal(err)
	}
	logger := testLogger()
	s := channel.NewSupervisor(b, "127.0.0.1:0", time.Second, logger)
	incoming := make(chan struct{}, 1)
	forwarded := make(chan error, 1)
	disconnected := make(chan struct{}, 1)
	var connected atomic.Int32
	s.Connect = func(ctx context.Context, _ channel.Binding, b *channel.Backend) error {
		connected.Add(1)
		defer func() { disconnected <- struct{}{} }()
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-incoming:
				forwarded <- b.Inbound(ctx, channel.Inbound{BindingID: binding.ID})
			}
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	w := observedChannelTerm{s, make(chan int, 1)}
	files := fstest.MapFS{"000001_init.sql": {Data: []byte("-- +goose Up\nCREATE TABLE migrated (id integer);")}}
	// This integration test is about worker isolation, not subsecond
	// heartbeat deadlines. Leave room for a loaded local Docker database.
	cfg := config(dsn)
	cfg.Election.HeartbeatInterval = 500 * time.Millisecond
	cfg.Election.HeartbeatTimeout = 5 * time.Second
	cfg.ShutdownTimeout = 8 * time.Second
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, files, WorkGroup{w}, logger) }()

	pid := receiveHubTestValue(t, ctx, w.runPID, done)
	for range retry {
		receiveHubTestValue(t, ctx, failed, done)
	}
	incoming <- struct{}{}
	if err := receiveHubTestValue(t, ctx, forwarded, done); err != nil {
		t.Fatalf("ingress did not survive sibling claim errors: %v", err)
	}
	for range retry {
		receiveHubTestValue(t, ctx, recovered, done)
	}
	if connected.Load() != 1 || inboxes.Load() != 1 {
		t.Fatalf("expected the original connection to forward exactly once, connects=%d inboxes=%d", connected.Load(), inboxes.Load())
	}
	var held bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE pid=$1 AND locktype='advisory' AND granted)", pid).Scan(&held); err != nil || !held {
		t.Fatalf("transient channel errors lost the term: held=%v error=%v", held, err)
	}
	if _, err := db.ExecContext(ctx, "SELECT pg_terminate_backend($1)", pid); err != nil {
		t.Fatal(err)
	}
	if err := receiveHubTestValue(t, ctx, done, nil); !errors.Is(err, election.ErrLost) {
		t.Fatalf("real leader loss must stop the term, got %v", err)
	}
	select {
	case <-disconnected:
	default:
		t.Fatal("Hub returned before joining the provider connection")
	}
}

func receiveHubTestValue[T any](t *testing.T, ctx context.Context, in <-chan T, stopped <-chan error) (zero T) {
	t.Helper()
	select {
	case v := <-in:
		return v
	case err := <-stopped:
		t.Fatalf("Hub stopped before the test event: %v", err)
	case <-ctx.Done():
		t.Fatalf("waiting for Hub test event: %v", ctx.Err())
	}
	return zero
}
