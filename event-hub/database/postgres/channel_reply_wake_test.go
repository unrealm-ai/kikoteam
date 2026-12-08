package postgres

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/testpg"
)

func TestChannelReplyWakeIsCommitOnlyAndExcludesNonChannelTurns(t *testing.T) {
	dsn, db := testpg.New(t)
	conn, ctx := borrowed(t, db)
	body, err := fs.ReadFile(Files(), "000143_channel_reply_wake.sql")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{
		"000001_fixture.sql": {Data: []byte(`-- +goose Up
CREATE TABLE manager_conversations (id integer PRIMARY KEY, channel_binding_id integer);
CREATE TABLE manager_sessions (id integer PRIMARY KEY, mode text, conversation_id integer);
CREATE TABLE manager_turns (id integer PRIMARY KEY, session_id integer, status text);
CREATE TABLE manager_channel_deliveries (id integer PRIMARY KEY);
INSERT INTO manager_conversations VALUES (1, 5),(2,NULL);
INSERT INTO manager_sessions VALUES (1,'chat',1),(2,'chat',2),(3,'task',1);
INSERT INTO manager_turns VALUES (1,1,'running'),(2,2,'running'),(3,3,'running');
`)},
		"000143_channel_reply_wake.sql": {Data: body},
	}
	if err = Migrate(ctx, conn, files, quiet()); err != nil {
		t.Fatal(err)
	}
	listener, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close(context.Background()) }() //nolint:errcheck // Test cleanup only.
	for _, name := range []string{"kiko_channel_materialize_v1", "kiko_channel_delivery_v1"} {
		if _, err = listener.Exec(ctx, "LISTEN "+name); err != nil {
			t.Fatal(err)
		}
	}
	assertQuiet := func() {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
		defer cancel()
		if msg, waitErr := listener.WaitForNotification(short); !errors.Is(waitErr, context.DeadlineExceeded) {
			t.Fatalf("wake outside its committed edge: %+v, %v", msg, waitErr)
		}
	}
	expect := func(name string) {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		msg, waitErr := listener.WaitForNotification(short)
		if waitErr != nil || msg.Channel != name || msg.Payload != "" {
			t.Fatalf("did not receive content-free %s: %+v, %v", name, msg, waitErr)
		}
	}

	if _, err = db.ExecContext(ctx, `UPDATE manager_turns SET status='completed' WHERE id IN (2,3)`); err != nil {
		t.Fatal(err)
	}
	assertQuiet()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	if _, err = tx.ExecContext(ctx, `UPDATE manager_turns SET status='completed' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_channel_deliveries VALUES (1),(2)`); err != nil {
		t.Fatal(err)
	}
	assertQuiet()
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	expect("kiko_channel_materialize_v1")
	expect("kiko_channel_delivery_v1")

	if _, err = db.ExecContext(ctx, `UPDATE manager_turns SET status='completed' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO manager_channel_deliveries VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	assertQuiet()
}
