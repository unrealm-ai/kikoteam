package scheduler

import (
	"context"
	"errors"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/channel"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

type scheduleProbe struct {
	batch channel.TriggerSchedules
	seen  []time.Time
	fail  bool
}

func (p *scheduleProbe) PollTriggerSchedules(context.Context) (channel.TriggerSchedules, error) {
	return p.batch, nil
}
func (p *scheduleProbe) TickTriggerSchedule(_ context.Context, _ channel.TriggerSchedule, start time.Time) error {
	p.seen = append(p.seen, start)
	if p.fail {
		return errors.New("retry")
	}
	return nil
}
func TestScheduleRecoveryEpochAndRetry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := &scheduleProbe{batch: channel.TriggerSchedules{ServerTime: now, Items: []channel.TriggerSchedule{{ID: "due", Version: 1, NextDue: now.Add(-time.Minute)}, {ID: "future", Version: 1, NextDue: now.Add(time.Minute)}}}, fail: true}
	w := Triggers{Backend: p}
	var start time.Time
	if err := w.tick(context.Background(), &start); err == nil {
		t.Fatal("failure hidden")
	}
	p.batch.ServerTime = now.Add(time.Second)
	p.fail = false
	if err := w.tick(context.Background(), &start); err != nil {
		t.Fatal(err)
	}
	if len(p.seen) != 2 || !p.seen[0].Equal(now) || !p.seen[1].Equal(now) {
		t.Fatal("restart epoch advanced during retry", p.seen)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.tick(ctx, &start); err == nil {
		t.Fatal("canceled leader ticked")
	}
}

type blockingScheduleProbe struct {
	batch     channel.TriggerSchedules
	entered   chan string
	release   chan struct{}
	blockOnly string
	inFlight  atomic.Int32
	maximum   atomic.Int32
}

func (p *blockingScheduleProbe) PollTriggerSchedules(context.Context) (channel.TriggerSchedules, error) {
	return p.batch, nil
}

func (p *blockingScheduleProbe) TickTriggerSchedule(ctx context.Context, item channel.TriggerSchedule, _ time.Time) error {
	n := p.inFlight.Add(1)
	defer p.inFlight.Add(-1)
	for prior := p.maximum.Load(); n > prior && !p.maximum.CompareAndSwap(prior, n); prior = p.maximum.Load() {
	}
	p.entered <- item.ID
	if p.blockOnly != "" && p.blockOnly != item.ID {
		return nil
	}
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestTriggersDispatchDifferentDueSchedulesInBoundedParallel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	now := time.Now()
	probe := &blockingScheduleProbe{batch: channel.TriggerSchedules{ServerTime: now},
		entered: make(chan string, 8), release: make(chan struct{})}
	for i := range 8 {
		probe.batch.Items = append(probe.batch.Items, channel.TriggerSchedule{ID: strconv.Itoa(i), NextDue: now})
	}
	probe.batch.Items = append(probe.batch.Items, channel.TriggerSchedule{ID: "future", NextDue: now.Add(time.Minute)})
	w := Triggers{Backend: probe}
	finished := make(chan error, 1)
	go func() {
		var started time.Time
		finished <- w.tick(ctx, &started)
	}()
	// First wave must start without waiting for any preceding schedule to finish.
	for range maxConcurrentScheduleTicks {
		select {
		case <-probe.entered:
		case <-ctx.Done():
			t.Fatal("independent due schedules blocked behind the first")
		}
	}
	close(probe.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if peak := probe.maximum.Load(); peak != maxConcurrentScheduleTicks || len(probe.entered) != 8-maxConcurrentScheduleTicks {
		t.Fatal("unexpected concurrency or number of processed occurrences", peak, len(probe.entered))
	}
}

func TestSlowScheduleDoesNotDelayLaterDueSchedules(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	now := time.Now()
	probe := &blockingScheduleProbe{batch: channel.TriggerSchedules{ServerTime: now},
		entered: make(chan string, 8), release: make(chan struct{}), blockOnly: "0"}
	for i := range 8 {
		probe.batch.Items = append(probe.batch.Items, channel.TriggerSchedule{ID: strconv.Itoa(i), NextDue: now})
	}
	w := Triggers{Backend: probe}
	finished := make(chan error, 1)
	go func() {
		var started time.Time
		finished <- w.tick(ctx, &started)
	}()
	for range 8 {
		select {
		case <-probe.entered:
		case <-ctx.Done():
			t.Fatal("one slow schedule prevented another due schedule from starting")
		}
	}
	close(probe.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}
