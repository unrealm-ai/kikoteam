package xiaohongshu

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalRuntimeWakePrivateCoalescedMarker(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected readiness request")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	runtime, err := NewRuntimeClient(server.URL, "example-token-only")
	if err != nil {
		t.Fatal(err)
	}
	mail := t.TempDir()
	if err := os.Chmod(mail, 0700); err != nil {
		t.Fatal(err)
	}
	wake := NewLocalRuntimeWake(mail, runtime)
	if !wake.Ready(context.Background()) {
		t.Fatal("runtime should report ready")
	}
	if wake.Request() == nil {
		t.Fatal("wake without active local launcher accepted")
	}
	if err := os.Mkdir(filepath.Join(mail, "enabled"), 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := wake.Request(); err != nil {
			t.Fatal(err)
		}
	}
	marker, err := os.Stat(filepath.Join(mail, "requested"))
	if err != nil || marker.Size() != 0 || marker.Mode().Perm() != 0600 {
		t.Fatalf("invalid marker: %v", err)
	}
	if err := os.Mkdir(filepath.Join(mail, "failed"), 0700); err != nil {
		t.Fatal(err)
	}
	if wake.Request() == nil {
		t.Fatal("failure cooldown ignored")
	}
}
