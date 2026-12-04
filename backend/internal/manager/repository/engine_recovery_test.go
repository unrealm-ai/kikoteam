package repository

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestEngineStoppedRequiresExistingUnlockedEvidence(t *testing.T) {
	store := &Store{RuntimeRoot: t.TempDir()}
	const id = "old-instance"
	check := func(want bool) {
		t.Helper()
		got, err := store.engineStopped(id)
		if got != want || err != nil {
			t.Fatalf("engineStopped = %v, %v; want %v", got, err, want)
		}
	}
	check(false)
	for _, dir := range []string{"temp/runtime", "state/engines/instances"} {
		dir = filepath.Join(store.RuntimeRoot, dir)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(dir, id+".lock"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		check(false)
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		check(true)
	}
}
