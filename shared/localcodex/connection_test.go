package localcodex

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeOffer(t *testing.T, dir, address, token string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, OfferedFile), []byte(AddressEnv+"="+address+"\n"+TokenEnv+"="+token+"\n"), mode); err != nil {
		t.Fatal(err)
	}
}

func TestParseManagedLinuxHostAlias(t *testing.T) {
	valid := Connection{Address: "ws://kiko-local-codex.invalid:4186/", Token: "fixture-token"}
	if u, err := Parse(valid); err != nil || u.Hostname() != "kiko-local-codex.invalid" {
		t.Fatalf("managed Linux host alias: %v", err)
	}
	valid.Address = "ws://other.invalid:4186/"
	if _, err := Parse(valid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("other DNS names must not be accepted, got %v", err)
	}
}

func TestActivationRequiresCurrentPrivateLocalOffer(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const address = "ws://127.0.0.1:4186/"
	old := Connection{address, "old-token"}
	writeOffer(t, dir, old.Address, old.Token, 0600)
	if _, err := Active(dir); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unverified source active: %v", err)
	}
	if err := Activate(dir, old); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, ActiveFile)); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("verified record must be private: %v", err)
	}
	writeOffer(t, dir, address, "new-token", 0600)
	if _, err := Active(dir); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("old credential still active: %v", err)
	}
	if err := Activate(dir, old); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stale probe overwrote rotated credentials: %v", err)
	}
	if err := Activate(dir, Connection{address, "new-token"}); err != nil {
		t.Fatal(err)
	}
	if c, err := Active(dir); err != nil || c.Token != "new-token" {
		t.Fatalf("rotated connection not active: %v", err)
	}
}

func TestInvalidOfferNeverProducesActivation(t *testing.T) {
	for _, tc := range []struct {
		address string
		token   string
		mode    os.FileMode
	}{
		{"ws://outside.example:4186/", "token", 0600},
		{"ws://127.0.0.1:4186/?token=secret", "token", 0600},
		{"ws://127.0.0.1:4186/", "token", 0644},
		{"ws://127.0.0.1:4186/", "token\nOTHER=value", 0600},
		{"ws://127.0.0.1:4186/", "${OTHER}", 0600},
	} {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		writeOffer(t, dir, tc.address, tc.token, tc.mode)
		if _, err := Offered(dir); err == nil {
			t.Fatal("invalid offer accepted")
		}
		if err := Activate(dir, Connection{tc.address, tc.token}); err == nil {
			t.Fatal("invalid offer active")
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(outside, []byte("not deployment config"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, OfferedFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Offered(dir); err == nil {
		t.Fatal("symbolic link offered credential accepted")
	}
}
