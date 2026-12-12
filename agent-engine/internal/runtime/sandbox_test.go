package runtime

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

func TestSandboxColdStartDoesNotSerializeUnrelatedSandbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	s := &Sandboxes{}
	entered, release := make(chan struct{}), make(chan struct{})
	slow, fast := make(chan *integration.Runner, 1), make(chan *integration.Runner, 1)
	same := make(chan *integration.Runner, 1)
	var slowStarts atomic.Int32
	launch := func(ctx context.Context, item environment.Descriptor, _ *sandboxSlot) (*runnerInstance, error) {
		if item.ID == "slow" {
			if slowStarts.Add(1) == 1 {
				close(entered)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
			}
		}
		return &runnerInstance{env: item, runner: &integration.Runner{URL: item.ID}, done: make(chan struct{})}, nil
	}
	run := func(id string, out chan<- *integration.Runner) {
		got, _, err := s.forSandbox(ctx, environment.Descriptor{ID: id, Lifecycle: "active", Mode: environment.Process, Generation: 1}, launch, func(_ context.Context, p *runnerInstance) (*integration.Runner, error) {
			return p.runner, nil
		})
		if err != nil {
			t.Errorf("Sandbox %s preparation failed: %v", id, err)
		}
		out <- got
	}
	go run("slow", slow)
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("cold A did not start")
	}
	go run("slow", same)
	go run("fast", fast)
	select {
	case got := <-fast:
		if got == nil || got.URL != "fast" {
			t.Fatalf("B's Runner: %v", got)
		}
	case <-ctx.Done():
		t.Fatal("B's ready Runner was blocked behind A's cold startup")
	}
	select {
	case <-same:
		t.Fatal("same Sandbox returned before readiness")
	default:
	}
	close(release)
	a, b := <-slow, <-same
	if a == nil || a != b || slowStarts.Load() != 1 {
		t.Fatalf("same Sandbox not reused: first=%v second=%v launches=%d", a, b, slowStarts.Load())
	}
}
