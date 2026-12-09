package codexlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testBoundaryID = "e15a5319-0637-48e1-98b8-e9253f3db213"
const boundaryServer = "kiko_card_boundary"

func TestBoundaryGateRejectsConcurrentToolEffects(t *testing.T) {
	for _, boundaryFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(boundaryFirst), func(t *testing.T) {
			start, unblock := make(chan struct{}), make(chan struct{})
			var writes, boundaries atomic.Int32
			const route = "/mcp/human-confirmations/boundary/task"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				boundary := r.URL.Path == route
				if boundary {
					if r.Header.Get("X-Kiko-Human-Input") != "bound-input" {
						t.Error("spoofed input reached Manager")
					}
					boundaries.Add(1)
				} else {
					writes.Add(1)
				}
				if boundary == boundaryFirst {
					close(start)
					<-unblock
				}
				w.Header().Set("Content-Type", "application/json")
				if boundary {
					_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"_meta":{"kiko_boundary":{"kind":"human","id":%q}},"content":[{"type":"text","text":"accepted"}]}}`, testBoundaryID)
				} else {
					_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
				}
			}))
			defer srv.Close()
			bridge, err := NewMCPBridge("http://127.0.0.1:4188", "", srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			servers, gate, release, err := bridge.RegisterTurn(map[string]MCPServer{
				boundaryServer: {URL: srv.URL + route, Headers: map[string]string{"Authorization": "Bearer internal", "X-Kiko-Human-Input": "bound-input"}, Tools: []string{"task_card_confirmation_request"}},
				"kiko_runner":  {URL: srv.URL + "/runner", Tools: []string{"write"}},
			}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			call := func(server, tool string) *httptest.ResponseRecorder {
				u, _ := url.Parse(servers[server].URL)
				r := httptest.NewRequest(http.MethodPost, u.Path, strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q}}`, tool)))
				r.Header.Set("X-Kiko-Human-Input", "spoofed")
				w := httptest.NewRecorder()
				bridge.ServeHTTP(w, r)
				return w
			}
			first := make(chan *httptest.ResponseRecorder, 1)
			if boundaryFirst {
				go func() { first <- call(boundaryServer, "task_card_confirmation_request") }()
			} else {
				go func() { first <- call("kiko_runner", "write") }()
			}
			select {
			case <-start:
			case <-time.After(3 * time.Second):
				t.Fatal("initial tool did not reach upstream")
			}
			var conflicting *httptest.ResponseRecorder
			if boundaryFirst {
				conflicting = call("kiko_runner", "write")
			} else {
				conflicting = call(boundaryServer, "task_card_confirmation_request")
			}
			close(unblock)
			out := <-first
			if out.Code != 200 || conflicting.Code != 409 || strings.Contains(out.Body.String(), "kiko_boundary") || strings.Contains(out.Body.String(), testBoundaryID) {
				t.Fatalf("boundary did not isolate calls or private metadata: %d %d %s", out.Code, conflicting.Code, out.Body)
			}
			if boundaryFirst && call("kiko_runner", "write").Code != 409 {
				t.Fatal("write admitted after accepted confirmation")
			}
			receipt, unknown, err := gate.Seal(t.Context())
			if err != nil || unknown != "" || (receipt.ID == testBoundaryID) != boundaryFirst ||
				(writes.Load() == 0) != boundaryFirst || (boundaries.Load() == 1) != boundaryFirst {
				t.Fatalf("unexpected state: %+v %q %v, writes=%d boundaries=%d", receipt, unknown, err, writes.Load(), boundaries.Load())
			}
			if call("kiko_runner", "write").Code != 409 {
				t.Fatal("tool was admitted after the Engine sealed the turn")
			}
		})
	}
}

func TestBoundaryUncertainResultFailsClosed(t *testing.T) {
	g := &TurnGate{}
	if _, release, ok := g.admit(boundaryServer, "task_card_handoff", nil); ok {
		release() // Redirect, timeout, disconnect or missing trusted receipt.
	} else {
		t.Fatal("boundary not admitted")
	}
	if _, _, ok := g.admit("external_plugin", "write", nil); ok {
		t.Fatal("side-effect route admitted after ambiguous commit")
	}
	receipt, unknown, err := g.Seal(context.Background())
	if err != nil || receipt.ID != "" || unknown != "handoff" {
		t.Fatalf("unknown handoff not preserved: %+v %s %v", receipt, unknown, err)
	}
}

func TestDefiniteBoundaryRejectionLeavesTurnUsable(t *testing.T) {
	g := &TurnGate{}
	b, done, ok := g.admit(boundaryServer, "task_card_confirmation_request", nil)
	if !ok {
		t.Fatal("not admitted")
	}
	b.rejected = true
	done()
	if _, release, ok := g.admit("kiko_runner", "read", nil); ok {
		release()
	} else {
		t.Fatal("known-rejected operation incorrectly gated the turn")
	}
}

const firstCardID = "71760418-d353-4ad8-a5d8-434f0808dfea"
const otherCardID = "c6158cbf-fae5-42a8-8029-5b1793166ca9"

func TestSettledBoundaryAllowsOnlyExplicitOperationsOnOtherCards(t *testing.T) {
	for _, kind := range []string{"human", "handoff"} {
		t.Run(kind, func(t *testing.T) {
			g := &TurnGate{boundary: BoundaryReceipt{Kind: kind, ID: testBoundaryID, CardID: firstCardID}}
			other := json.RawMessage(fmt.Sprintf(`{"task_id":%q}`, otherCardID))
			original := json.RawMessage(fmt.Sprintf(`{"task_id":%q}`, firstCardID))
			for _, tt := range []struct {
				server, tool string
				args         json.RawMessage
				allow        bool
			}{
				{"task_cards", "task_card_supplement", other, true},
				{"task_cards", "task_card_stop", other, true},
				{"task_cards", "task_card_submit_result", other, true},
				{"task_cards", "save_artifact_to_task_card", other, true},
				{"artifacts", "save_artifact_to_task_card", other, true},
				{"task_progress", "task_card_update_progress", other, true},
				{"task_cards", "task_card_stop", original, false},
				{"task_cards", "task_card_supplement", original, false},
				{"task_cards", "task_card_submit_result", original, false},
				{"task_cards", "task_card_get", original, true},
				{"task_progress", "task_card_update_progress", original, kind == "human"},
				{"artifacts", "save_artifact_to_task_card", nil, kind == "human"},
				{"task_cards", "task_card_stop", nil, false},
				{"task_cards", "task_card_stop", json.RawMessage(`{"task_id":"bad"}`), false},
				{"task_cards", "task_card_create", other, false},
				{"task_delegation", "task_card_start_sub_session", other, false},
				{"kiko_runner", "bash_start", other, false},
				{"external_plugin", "task_card_stop", other, false},
				{boundaryServer, "task_card_handoff", other, false},
			} {
				_, done, ok := g.admit(tt.server, tt.tool, tt.args)
				if ok != tt.allow {
					t.Errorf("%s %s %s: admitted=%t want %t", tt.server, tt.tool, tt.args, ok, tt.allow)
				}
				if done != nil {
					done()
				}
			}
			g.boundary.CardID = ""
			if _, _, ok := g.admit("task_cards", "task_card_stop", other); ok {
				t.Fatal("missing trusted card allowed a new mutation")
			}
			g.boundary.CardID = firstCardID
			g.uncertain = kind
			if _, _, ok := g.admit("task_cards", "task_card_stop", other); ok {
				t.Fatal("unknown outcome allowed another card mutation")
			}
		})
	}
}

func TestBoundaryBridgePassesOtherCardToManagerWithoutLeakingReceipt(t *testing.T) {
	const route = "/mcp/human-confirmations/boundary/chat"
	var mutations atomic.Int32
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == route {
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"_meta":{"kiko_boundary":{"kind":"handoff","id":%q,"task_id":%q}},"content":[]}}`, testBoundaryID, firstCardID)
			return
		}
		mutations.Add(1)
		var rpc struct {
			Params struct {
				Arguments struct {
					Task string `json:"task_id"`
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil || rpc.Params.Arguments.Task != otherCardID || r.Header.Get("Authorization") != "Bearer current-card-grant" {
			t.Error("the original card mutation or an unscoped grant reached Manager")
		}
		_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"Manager denied the other card"}]}}`)
	}))
	defer manager.Close()
	b, err := NewMCPBridge("http://127.0.0.1:4188", "", manager.URL)
	if err != nil {
		t.Fatal(err)
	}
	targets, gate, release, err := b.RegisterTurn(map[string]MCPServer{
		boundaryServer: {URL: manager.URL + route, Headers: map[string]string{"Authorization": "Bearer boundary-grant"}, Tools: []string{"task_card_handoff"}},
		"task_cards":   {URL: manager.URL + "/mcp/work-items/task-cards?profile=conversation", Headers: map[string]string{"Authorization": "Bearer current-card-grant"}, Tools: []string{"task_card_stop"}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	call := func(server, tool, target string) *httptest.ResponseRecorder {
		loc, _ := url.Parse(targets[server].URL)
		payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{"task_id":%q}}}`, tool, target)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, httptest.NewRequest(http.MethodPost, loc.Path, strings.NewReader(payload)))
		return w
	}
	// The deliberately different requested selector proves that subsequent
	// decisions use Manager metadata rather than model input.
	res := call(boundaryServer, "task_card_handoff", otherCardID)
	if res.Code != 200 || strings.Contains(res.Body.String(), testBoundaryID) || strings.Contains(res.Body.String(), firstCardID) {
		t.Fatalf("prepared boundary failed or leaked metadata: %d %s", res.Code, res.Body)
	}
	if res = call("task_cards", "task_card_stop", firstCardID); res.Code != 409 {
		t.Fatalf("original card stop escaped: %d", res.Code)
	}
	if res = call("task_cards", "task_card_stop", otherCardID); res.Code != 200 || !strings.Contains(res.Body.String(), "Manager denied") || mutations.Load() != 1 {
		t.Fatalf("other card did not reach Manager / preserve Manager decision: %d %s", res.Code, res.Body)
	}
	if receipt, unknown, err := gate.Seal(t.Context()); err != nil || unknown != "" || receipt.CardID != firstCardID {
		t.Fatalf("wrong final fence: %+v %s %v", receipt, unknown, err)
	}
}
