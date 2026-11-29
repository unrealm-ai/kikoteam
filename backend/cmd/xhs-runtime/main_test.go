package main

import (
	"net/http"
	"net/http/httptest"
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
