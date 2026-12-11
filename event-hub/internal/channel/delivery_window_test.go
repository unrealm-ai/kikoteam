package channel

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReplyWindowDoesNotWaitForSlowDestinationOrRetryAmbiguity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	started := make(chan string, 4)
	release := make(chan struct{})
	finished := make(chan error, 1)

	pending := []Delivery{{ID: "A-first"}, {ID: "B"}, {ID: "C"}, {ID: "A-next"}}
	var firstClaim bool
	claim := func(_ context.Context, limit int) (replyBatch, error) {
		if !firstClaim {
			firstClaim = true
			if limit != 1 {
				t.Error("must negotiate ordered lanes before taking concurrent leases")
			}
		}
		count := min(limit, len(pending))
		items := append([]Delivery(nil), pending[:count]...)
		pending = pending[count:]
		// The Manager normally does not release A-next while A-first is
		// leased. Simulate that commitment in this fake queue.
		if len(items) > 0 && items[len(items)-1].ID == "A-next" {
			select {
			case <-release:
			default:
				last := items[len(items)-1]
				items = items[:len(items)-1]
				pending = append([]Delivery{last}, pending...)
			}
		}
		return replyBatch{Items: items, OrderedLanes: true}, nil
	}
	go func() {
		finished <- pumpReplyDeliveries(ctx, claim, func(ctx context.Context, d Delivery) error {
			started <- d.ID
			if d.ID == "A-first" {
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				// Unknown external outcome: deliver persisted the receipt
				// successfully. The worker must not reattempt the provider.
			}
			return nil
		}, nil, nil)
	}()
	firstWave := make(map[string]bool)
	for range 3 {
		select {
		case id := <-started:
			if firstWave[id] || id == "A-next" {
				t.Fatalf("unexpected send while A-first leased: %s", id)
			}
			firstWave[id] = true
		case <-ctx.Done():
			t.Fatal("slow A blocked unrelated destinations")
		}
	}
	close(release)
	select {
	case id := <-started:
		if id != "A-next" {
			t.Fatalf("replayed provider send: %s", id)
		}
	case <-ctx.Done():
		t.Fatal("A-next did not drain after A-first receipt")
	}
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestReplyWindowWakesAndOldBackendUsesOneLease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	wake := make(chan struct{}, 1)
	claims := make(chan int, 4)
	started := make(chan string, 4)
	release := make(chan struct{})
	finished := make(chan error, 1)
	ready := false
	go func() {
		finished <- pumpReplyDeliveries(ctx, func(ctx context.Context, limit int) (replyBatch, error) {
			claims <- limit
			if !ready {
				ready = true
				return replyBatch{}, nil
			}
			return replyBatch{Items: []Delivery{{ID: "legacy"}}}, nil
		}, func(ctx context.Context, d Delivery) error {
			started <- d.ID
			select {
			case <-ctx.Done():
			case <-release:
			}
			return nil
		}, wake, nil)
	}()
	if limit := <-claims; limit != 1 {
		t.Fatalf("initial claim: %d", limit)
	}
	wake <- struct{}{}
	select {
	case <-started:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("commit hint did not bypass one-second fallback")
	}
	if limit := <-claims; limit != 1 {
		t.Fatalf("compatibility claim: %d", limit)
	}
	wake <- struct{}{}
	select {
	case limit := <-claims:
		t.Fatalf("leased additional rows before legacy send drained: %d", limit)
	case <-time.After(40 * time.Millisecond):
	}
	cancel()
	close(release)
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestReplyClaimRetryPreservesInFlightSend(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	claims := make(chan int, 8)
	wake := make(chan struct{}, 4)
	release := make(chan struct{})
	sent := make(chan string, 4)
	finished := make(chan error, 1)
	attempt := 0
	go func() {
		finished <- pumpReplyDeliveries(ctx, func(ctx context.Context, _ int) (replyBatch, error) {
			attempt++
			select {
			case claims <- attempt:
			case <-ctx.Done():
				return replyBatch{}, ctx.Err()
			}
			switch attempt {
			case 1:
				return replyBatch{Items: []Delivery{{ID: "A"}}, OrderedLanes: true}, nil
			case 2:
				return replyBatch{}, &BackendError{Status: 503}
			case 3:
				return replyBatch{Items: []Delivery{{ID: "B"}}, OrderedLanes: true}, nil
			default:
				return replyBatch{OrderedLanes: true}, nil
			}
		}, func(ctx context.Context, d Delivery) error {
			if d.ID == "A" {
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			sent <- d.ID
			return nil
		}, wake, nil)
	}()
	for want := 1; want <= 2; want++ {
		select {
		case got := <-claims:
			if got != want {
				t.Fatalf("claim got %d want %d", got, want)
			}
		case <-ctx.Done():
			t.Fatal("initial claims did not run")
		}
	}
	close(release)
	select {
	case err := <-finished:
		t.Fatalf("transient claim canceled the send pump: %v", err)
	case id := <-sent:
		if id != "A" {
			t.Fatalf("retry ran before the in-flight send finished: %s", id)
		}
	case <-ctx.Done():
		t.Fatal("leased send canceled by independent claim")
	}
	for range cap(wake) {
		wake <- struct{}{}
	}
	select {
	case <-claims:
		t.Fatal("wake bypassed claim backoff")
	case <-time.After(80 * time.Millisecond):
	}
	select {
	case id := <-sent:
		if id != "B" {
			t.Fatalf("replayed provider send: %s", id)
		}
	case <-ctx.Done():
		t.Fatal("delivery did not resume after transient claim failure")
	}
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
