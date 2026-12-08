package repository

import (
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestChannelDeliveryOrderedLanesPreserveHeadsAndReleaseAfterAmbiguity(t *testing.T) {
	db, _, store, _, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	enqueue := func(event, sender string, age int) string {
		t.Helper()
		box, err := store.ReceiveChannel(ctx, inboundFixture(binding, event, sender))
		if err != nil {
			t.Fatal(err)
		}
		id := manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,created_at)
 VALUES($1,$2,$3,1,'fixed','fixture',now()-make_interval(secs=>$4))`, id, box.ID, binding, age)
		return id
	}
	first := enqueue("a-first", "alice", 20)
	next := enqueue("a-next", "alice", 10)
	other := enqueue("b-first", "bob", 15)
	claim := func() []manager.ChannelDelivery {
		t.Helper()
		got, err := store.ClaimChannelDeliveries(ctx, 4, true, true, true, true, true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// Holding a live DB lock on first tests the snapshot of a competing
	// claimer: SKIP LOCKED must not allow the next same-destination write.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Closed below after lock test.
	if _, err = tx.ExecContext(ctx, `SELECT id FROM manager_channel_deliveries WHERE id=$1 FOR UPDATE`, first); err != nil {
		t.Fatal(err)
	}
	if got := claim(); len(got) != 1 || got[0].ID != other {
		t.Fatalf("locked head allowed successor or blocked unrelated lane: %+v", got)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	got := claim()
	if len(got) != 1 || got[0].ID != first {
		t.Fatalf("oldest destination row not claimed: %+v", got)
	}
	// Simulate an already authorized send with a live lease. A second
	// claimant must not make progress for that destination.
	reviewExec(t, db, `UPDATE manager_channel_deliveries SET status='sending' WHERE id=$1`, first)
	if got := claim(); len(got) != 0 {
		t.Fatalf("active send did not occupy lane: %+v", got)
	}
	reviewExec(t, db, `UPDATE manager_channel_deliveries SET lease_until=now()-interval '1 second' WHERE id=$1`, first)
	if got := claim(); len(got) != 1 || got[0].ID != next {
		t.Fatalf("unknown outcome got retried or lane failed to release: %+v", got)
	}
	var status string
	var attempts int
	if err = db.QueryRowContext(ctx, `SELECT status,attempts FROM manager_channel_deliveries WHERE id=$1`, first).Scan(&status, &attempts); err != nil || status != "unknown" || attempts != 1 {
		t.Fatalf("original uncertain result did not remain durable: %s %d %v", status, attempts, err)
	}
}
