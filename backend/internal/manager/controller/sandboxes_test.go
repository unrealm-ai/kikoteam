package controller

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

type sandboxTimingStore struct {
	service.EngineStore
	items []environment.Descriptor
	err   error
}

func (s sandboxTimingStore) Sandboxes(context.Context, string, string) ([]environment.Descriptor, error) {
	return s.items, s.err
}

func TestSandboxConfigLogsTimingWithoutPayload(t *testing.T) {
	for _, outcome := range []string{"ready", "not_found", "failed"} {
		t.Run(outcome, func(t *testing.T) {
			id, engine := service.NewID(), service.NewID()
			var logs bytes.Buffer
			store := sandboxTimingStore{}
			if outcome == "ready" {
				store.items = []environment.Descriptor{{ID: id, Generation: 1, ConfigToken: "fixture-secret", Sessions: []environment.Session{{SessionID: service.NewID()}}}}
			}
			if outcome == "failed" {
				store.err = errors.New("fixture-sensitive-error")
			}
			server := Server{Engines: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/sandbox?engine_id="+engine+"&instance_generation=1", nil)
			req.SetPathValue("environment_id", id)
			value, status, err := server.sandboxConfig(req)
			if (outcome == "ready") != (err == nil && status == http.StatusOK && value != nil) {
				t.Fatalf("unexpected result: HTTP %d, %v", status, err)
			}
			log := logs.String()
			for _, want := range []string{`"event":"engine.sandbox_config_stages"`, `"outcome":"` + outcome + `"`, `"scope_ms":`, `"elapsed_ms":`} {
				if !strings.Contains(log, want) {
					t.Errorf("missing diagnostic field %s in %s", want, log)
				}
			}
			if strings.Contains(log, "fixture-secret") || strings.Contains(log, "fixture-sensitive-error") {
				t.Error("diagnostic emitted raw config or error")
			}
		})
	}
}
