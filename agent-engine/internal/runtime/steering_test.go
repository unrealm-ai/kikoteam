package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/pi"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

type steeringStub struct {
	probe    func() (pi.State, error)
	closed   bool
	claim    func(context.Context) (*repository.Input, error)
	send     func(context.Context, string) (string, error)
	removed  []string
	requeued []string
}

func (s *steeringStub) GetState(context.Context) (pi.State, error) {
	if s.probe != nil {
		return s.probe()
	}
	return pi.State{IsStreaming: true}, nil
}
func (s *steeringStub) Alive() bool { return !s.closed }

func (s *steeringStub) ClaimSteering(ctx context.Context, _ repository.Work, _ repository.Turn) (*repository.Input, error) {
	return s.claim(ctx)
}
func (s *steeringStub) ContextReceipt(context.Context, repository.Work, string, string) error {
	return nil
}
func (s *steeringStub) ReturnSteering(ctx context.Context, _ repository.Work, _ repository.Turn, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.requeued = append(s.requeued, id)
	return nil
}
func (s *steeringStub) Steer(ctx context.Context, text string) (string, error) {
	return s.send(ctx, text)
}
func (s *steeringStub) TakeQueue(context.Context) ([]string, error) { return s.removed, nil }

func TestSteerUsesQueueHintAndHonorsTurnDeadline(t *testing.T) {
	w := &Worker{}
	turn := repository.Turn{}
	state := &steering{}
	// Without a supplement the stalled Pi must never be queried.
	probes := 0
	client := &steeringStub{probe: func() (pi.State, error) {
		probes++
		return pi.State{}, context.DeadlineExceeded
	}}
	if err := w.steerOrExpire(t.Context(), repository.Work{}, turn, client, state, time.Now().Add(time.Hour)); err != nil || probes != 0 {
		t.Fatalf("no-supplement probe count=%d: %v", probes, err)
	}
	state.settled.Store(true)
	if err := w.steerOrExpire(t.Context(), repository.Work{SteeringQueued: true}, turn, nil, state, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	err := w.steerOrExpire(t.Context(), repository.Work{}, turn, nil, state, time.Now().Add(-time.Second))
	var failure promptFailureReason
	if !errors.As(err, &failure) || failure.stage != "execution_deadline" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestSteerDistinguishesCheckTimeoutFromUnknownSubmission(t *testing.T) {
	in := &repository.Input{ID: "specific-input", Text: "fixture"}
	for _, tt := range []struct {
		name              string
		claimed           *repository.Input
		claimErr, sendErr error
		stage             string
		sends             int
	}{
		{"pre-claim timeout keeps task running", nil, context.DeadlineExceeded, nil, "", 0},
		{"stale assignment is not ignored", nil, repository.ErrStale, nil, "steer_claim", 0},
		{"unknown claim commit is not replayed", in, context.DeadlineExceeded, nil, "steer_claim", 0},
		{"submission timeout is not replayed", in, nil, context.DeadlineExceeded, "steer_submit", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, state := &Worker{}, &steering{}
			sends := 0
			s := &steeringStub{
				claim: func(context.Context) (*repository.Input, error) { return tt.claimed, tt.claimErr },
				send:  func(context.Context, string) (string, error) { sends++; return "", tt.sendErr },
			}
			err := w.steer(t.Context(), repository.Work{}, repository.Turn{}, s, state, s)
			var failure promptFailureReason
			if tt.stage == "" && err != nil || tt.stage != "" && (!errors.As(err, &failure) || failure.stage != tt.stage) {
				t.Fatalf("unexpected failure: %v", err)
			}
			if sends != tt.sends || len(s.requeued) != 0 || (state.pending.Load() != nil) != (tt.sends == 1) {
				t.Fatalf("sends=%d, requeued=%v, pending=%v", sends, s.requeued, state.pending.Load())
			}
		})
	}
}

func TestSteerSettledDuringClaimReturnsUnsubmittedInput(t *testing.T) {
	w, state := &Worker{}, &steering{}
	in := &repository.Input{ID: "specific-input", Text: "fixture"}
	s := &steeringStub{claim: func(context.Context) (*repository.Input, error) {
		state.settled.Store(true)
		return in, nil
	}}
	if err := w.steer(t.Context(), repository.Work{}, repository.Turn{}, s, state, s); err != nil {
		t.Fatal(err)
	}
	if len(s.requeued) != 1 || s.requeued[0] != in.ID || state.pending.Load() != nil {
		t.Fatalf("bad requeue: %v", s.requeued)
	}
}

func TestSteerSettledAroundSubmissionRequiresNativeClearQueueProof(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removed []string
		want    int
	}{
		{"still queued", []string{"fixture"}, 1},
		{"no matching removal", []string{"unrelated"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &steering{}
			in := &repository.Input{ID: "specific-input", Text: "fixture"}
			s := &steeringStub{removed: tc.removed, claim: func(context.Context) (*repository.Input, error) { return in, nil },
				send: func(context.Context, string) (string, error) { state.settled.Store(true); return "queued", nil }}
			if err := (&Worker{}).steer(t.Context(), repository.Work{}, repository.Turn{}, s, state, s); err != nil {
				t.Fatal(err)
			}
			if err := finishSteering(t.Context(), repository.Work{}, repository.Turn{}, s, state, false, s, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if len(s.requeued) != tc.want {
				t.Fatalf("bad requeue: %v", s.requeued)
			}
		})
	}
}

func TestExecutionBudgets(t *testing.T) {
	if executionBudget("task", false) != time.Hour || executionBudget("task", true) != 10*time.Minute ||
		executionBudget("chat", false) != 10*time.Minute || steeringBudget != 10*time.Second {
		t.Fatal("unexpected execution budgets")
	}
}

func TestSteerReadOnlyProbeTimeoutDoesNotEndHealthyTurn(t *testing.T) {
	w := &Worker{}
	client := &steeringStub{probe: func() (pi.State, error) {
		return pi.State{}, context.DeadlineExceeded
	}}
	work, turn, state := repository.Work{}, repository.Turn{}, &steering{}
	if err := w.steer(t.Context(), work, turn, client, state, client); err != nil {
		t.Fatal(err)
	}
	client.closed = true
	err := w.steer(t.Context(), work, turn, client, state, client)
	var failure promptFailureReason
	if !errors.As(err, &failure) || failure.stage != "steer_state" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
