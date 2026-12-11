package channel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReplyClaimFailureCarriesSafeStopDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/internal/v1/channel-deliveries/claim":
			http.Error(w, "redact-response-body", http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"items":[]}`))
		}
	}))
	defer server.Close()
	b, err := NewBackend(server.URL, "redact-authorization")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	err = RunDeliveries(ctx, b, func(string) (Binding, bool) { return Binding{}, false })
	var failure *WorkerFailure
	if !errors.As(err, &failure) || failure.Worker != "reply" || failure.Operation != "claim" {
		t.Fatalf("missing claim failure details: %v", err)
	}
	if code, status := BackendFailureAttrs(err); code != "backend_http_error" || status != 503 {
		t.Fatalf("missing HTTP failure details: %s %d", code, status)
	}
	if strings.Contains(err.Error(), "redact-") {
		t.Fatal("diagnostics leaked request or response")
	}
}

func TestBackendFailureClassificationOmitsRawNetworkErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{context.DeadlineExceeded, "backend_timeout"},
		{context.Canceled, "backend_canceled"},
		{errors.New("http://user:redact-secret@local.test"), "backend_unavailable"},
	} {
		err := classifyBackendFailure(tc.err)
		code, status := BackendFailureAttrs(err)
		if code != tc.code || status != 0 || strings.Contains(err.Error(), "redact-secret") {
			t.Fatalf("wrong safe diagnosis: %s %d %v", code, status, err)
		}
	}
}
