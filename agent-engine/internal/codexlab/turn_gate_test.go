package codexlab

import (
	"context"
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
	if _, release, ok := g.admit(boundaryServer, "task_card_handoff"); ok {
		release() // Redirect, timeout, disconnect or missing trusted receipt.
	} else {
		t.Fatal("boundary not admitted")
	}
	if _, _, ok := g.admit("external_plugin", "write"); ok {
		t.Fatal("side-effect route admitted after ambiguous commit")
	}
	receipt, unknown, err := g.Seal(context.Background())
	if err != nil || receipt.ID != "" || unknown != "handoff" {
		t.Fatalf("unknown handoff not preserved: %+v %s %v", receipt, unknown, err)
	}
}

func TestDefiniteBoundaryRejectionLeavesTurnUsable(t *testing.T) {
	g := &TurnGate{}
	b, done, ok := g.admit(boundaryServer, "task_card_confirmation_request")
	if !ok {
		t.Fatal("not admitted")
	}
	b.rejected = true
	done()
	if _, release, ok := g.admit("kiko_runner", "read"); ok {
		release()
	} else {
		t.Fatal("known-rejected operation incorrectly gated the turn")
	}
}
