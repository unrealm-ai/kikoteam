package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeRejectsUnauthenticatedAndMalformedRequestsBeforeProvisioning(t *testing.T) {
	r := &runtime{secret: "local-fixture", slots: make(chan struct{}, 1)}
	const valid = "/v1/employees/01234567-89ab-cdef-0123-456789abcdef/"
	for _, tc := range []struct {
		method string
		path   string
		token  string
		status int
	}{
		{"POST", valid + "scan", "", 401},
		{"GET", valid + "account", "wrong", 401},
		{"GET", "/v1/employees/not-an-employee/account", "local-fixture", 400},
		{"POST", valid + "scan?instance=other", "local-fixture", 400},
		{"GET", valid + "scan", "local-fixture", 405},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		r.handler().ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}

func TestEmployeeInstanceCredentialsAreIsolatedAndStable(t *testing.T) {
	r := &runtime{secret: "local-fixture"}
	a := r.instanceKey("employee-a")
	if a == r.instanceKey("employee-b") || a == r.secret || a != r.instanceKey("employee-a") {
		t.Fatal("employee instance credentials are not isolated and stable")
	}
	other := &runtime{secret: "other-fixture"}
	if a == other.instanceKey("employee-a") {
		t.Fatal("instance credential was not bound to deployment secret")
	}
}

func TestRuntimeLimitsConcurrentOperations(t *testing.T) {
	r := &runtime{secret: "local-fixture", slots: make(chan struct{}, 1)}
	r.slots <- struct{}{}
	req := httptest.NewRequest(http.MethodPost, "/v1/employees/01234567-89ab-cdef-0123-456789abcdef/scan", nil)
	req.Header.Set("Authorization", "Bearer local-fixture")
	w := httptest.NewRecorder()
	r.handler().ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
}

func TestOfflinePinnedImageUsesOnlyExactContentID(t *testing.T) {
	_, digest, _ := strings.Cut(image, "@")
	notFound := errors.New("missing")
	for _, tc := range []struct {
		online bool
		id     string
		want   string
	}{
		{true, digest, image},
		{false, digest, digest},
		{false, "sha256:" + strings.Repeat("a", 64), ""},
	} {
		got, err := pinnedImageReference(func(ref string) (string, error) {
			if ref == image && !tc.online {
				return "", notFound
			}
			return tc.id, nil
		})
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("got %q %v; want %q", got, err, tc.want)
		}
	}
}

func TestProvisionReturnsDockerLaunchErrorBeforeInspectingInstance(t *testing.T) {
	dir := t.TempDir()
	fakeDocker := `#!/bin/sh
case "$1:$2" in
	ps:-a) exit 0 ;;
	image:inspect) echo pinned; exit 0 ;;
	run:-d) exit 42 ;;
	*) exit 43 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	addr, err := provision(t.Context(), "kiko-xhs-test", "fixture", "test-network", true)
	var exitErr *exec.ExitError
	if addr != "" || !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 || !strings.Contains(err.Error(), "docker run failed") {
		t.Fatalf("expected original Docker launch failure, got address %q, error %v", addr, err)
	}
}
