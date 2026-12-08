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
		}, nil)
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
		}, wake)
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
