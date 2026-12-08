package runtime

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

func TestProcessCompletionRelayAcknowledgesOnlyDurableReceipts(t *testing.T) {
	var mu sync.Mutex
	var responses = []string{"", `{"acked":["a"]}`, `{"acked":["unrelated"]}`, `{"acked":["b"]}`}
	var received [][]string
	var requests int

	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.Method != "POST" || req.URL.Path != "/api/internal/v1/sessions/session/process-completions" || req.Header.Get("Authorization") != "Bearer manager-token" {
			t.Errorf("wrong manager receiver: %s %s", req.Method, req.URL.Path)
		}
		var body struct {
			EngineID     string                          `json:"engine_id"`
			AssignmentID string                          `json:"assignment_id"`
			Generation   int                             `json:"generation"`
			Completions  []integration.ProcessCompletion `json:"completions"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.EngineID != "engine" || body.AssignmentID != "assignment" || body.Generation != 2 {
			t.Errorf("manager request is not assignment-bound: %+v %v", body, err)
		}
		if len(body.Completions) == 0 || body.Completions[0].OriginTurnID != "original-turn" {
			t.Error("missing original turn")
		}
		response := responses[requests]
		requests++
		if response == "" {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		if _, err := io.WriteString(w, response); err != nil {
			t.Error(err)
		}
	}))
	defer manager.Close()

	runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.Method != "POST" || req.URL.Path != "/sessions/session/process-completions/ack" || req.Header.Get("Authorization") != "Bearer runner-token" {
			t.Errorf("wrong runner receiver: %s %s", req.Method, req.URL.Path)
		}
		var body struct {
			ProcessIDs []string `json:"process_ids"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		received = append(received, body.ProcessIDs)
		if _, err := io.WriteString(w, "{}"); err != nil {
			t.Error(err)
		}
	}))
	defer runner.Close()
	client := &integration.Runner{URL: runner.URL, Token: "runner-token", HTTP: runner.Client()}
	relay := processCompletionRelay{
		backend: &integration.Backend{URL: manager.URL, Token: "manager-token", EngineID: "engine", HTTP: manager.Client()},
		log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	work := repository.Work{Assignment: repository.Assignment{SessionID: "session", AssignmentID: "assignment", Generation: 2}}
	items := []integration.ProcessCompletion{{ProcessID: "a", OriginTurnID: "original-turn", Outcome: "failed"}, {ProcessID: "b", OriginTurnID: "original-turn", Outcome: "unknown"}}
	flush := func(reset bool, pending []integration.ProcessCompletion) bool {
		if reset {
			relay.retryAt = time.Time{}
		}
		return relay.flush(t.Context(), work, client, pending)
	}
	if flush(true, items) || flush(false, items) || flush(true, items) || flush(true, items[1:]) || !flush(true, items[1:]) || !flush(false, nil) {
		t.Fatal("failed, deferred, or invalid receipts must not settle the pending batch")
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 4 || !reflect.DeepEqual(received, [][]string{{"a"}, {"b"}}) {
		t.Fatalf("manager requests=%d, runner acknowledgements=%v", requests, received)
	}
}
