package runner

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProcessCompletionManagementIsScopedAndPreservesExitEvidence(t *testing.T) {
	session, other, id, turn := uuid(), uuid(), uuid(), uuid()
	var acks atomic.Int32
	builtin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /state":
			code := 7
			out := activity{Verified: true, Completions: []processCompletion{{ProcessID: id, OriginTurnID: turn, Outcome: "failed", ExitCode: &code}}}
			if err := json.NewEncoder(w).Encode(out); err != nil {
				t.Error(err)
			}
		case "POST /process-completions/ack":
			var in processCompletionAck
			if err := decode(r, &in); err != nil || len(in.ProcessIDs) != 1 || in.ProcessIDs[0] != id {
				t.Errorf("unexpected ack: %v, %v", in, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			acks.Add(1)
			if _, err := io.WriteString(w, "{}"); err != nil {
				t.Error(err)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer builtin.Close()
	// The real binding dials the launcher-owned Unix socket; this stub keeps
	// the same request and response shapes without spawning a Node process.
	client := builtin.Client()
	client.Transport = completionRoundTripper{url: builtin.URL, base: client.Transport}
	s := &server{
		config: Config{ManagementToken: "management-token"},
		bindings: map[string]*binding{session: {
			done: make(chan struct{}), client: client,
		}},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sessions/{session_id}/state", s.handle(s.stateOf))
	mux.HandleFunc("POST /sessions/{session_id}/process-completions/ack", s.handle(s.ackProcessCompletions))
	send := func(method, url, body, credential string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	p := "/sessions/" + session
	got := send(http.MethodGet, p+"/state", "", "management-token")
	var state activity
	if err := json.Unmarshal(got.Body.Bytes(), &state); err != nil || got.Code != http.StatusOK ||
		len(state.Completions) != 1 || state.Completions[0].ProcessID != id ||
		state.Completions[0].OriginTurnID != turn || state.Completions[0].Outcome != "failed" ||
		state.Completions[0].ExitCode == nil || *state.Completions[0].ExitCode != 7 {
		t.Fatalf("unexpected state: %d %s %v", got.Code, got.Body.String(), err)
	}
	payload := `{"process_ids":["` + id + `"]}`
	if got := send(http.MethodPost, p+"/process-completions/ack", payload, "builtin-token"); got.Code != http.StatusUnauthorized {
		t.Fatalf("wrong credential accepted: %d", got.Code)
	}
	if got := send(http.MethodPost, "/sessions/"+other+"/process-completions/ack", payload, "management-token"); got.Code != http.StatusConflict {
		t.Fatalf("unbound session accepted: %d", got.Code)
	}
	if got := send(http.MethodPost, p+"/process-completions/ack", `{"process_ids":["bad"]}`, "management-token"); got.Code != http.StatusConflict {
		t.Fatalf("invalid ID accepted: %d", got.Code)
	}
	if got := send(http.MethodPost, p+"/process-completions/ack", payload, "management-token"); got.Code != http.StatusOK || acks.Load() != 1 {
		t.Fatalf("valid ack did not reach the binding: %d, forwarded=%d", got.Code, acks.Load())
	}
}

type completionRoundTripper struct {
	url  string
	base http.RoundTripper
}

func (r completionRoundTripper) RoundTrip(in *http.Request) (*http.Response, error) {
	out, err := http.NewRequestWithContext(in.Context(), in.Method, r.url+in.URL.Path, in.Body)
	if err != nil {
		return nil, err
	}
	out.Header = in.Header.Clone()
	return r.base.RoundTrip(out)
}
