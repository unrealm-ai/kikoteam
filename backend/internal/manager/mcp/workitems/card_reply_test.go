package workitems

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	contract "github.com/unrealm-ai/kikoteam/backend/contracts/workitems"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type cardDeadlineStore func(context.Context, service.WorkScope, string, service.WorkArguments) (any, error)

func (f cardDeadlineStore) WorkTool(ctx context.Context, s service.WorkScope, o string, a service.WorkArguments) (any, error) {
	return f(ctx, s, o, a)
}

func TestCardReplyTimeoutAndIdempotentRecovery(t *testing.T) {
	secret := strings.Repeat("q", 40)
	ids := service.DelegationIdentity{SessionID: service.NewID(), EngineID: service.NewID(), AssignmentID: service.NewID(), Generation: 1}
	input := service.NewID()
	token, err := service.SignWorkTool(secret, "mcp-task-cards", input, ids)
	if err != nil {
		t.Fatal(err)
	}
	var specs map[string]*sdk.Tool
	if err = json.Unmarshal(contract.Tools, &specs); err != nil {
		t.Fatal(err)
	}
	handler := func(f cardDeadlineStore) http.Handler {
		server := sdk.NewServer(&sdk.Implementation{Name: "task_cards", Version: "1.0.0"}, nil)
		addCardTool(server, specs["task_card_create"], f, "create_task", nil, 40*time.Millisecond)
		return cardHandler(server, secret, nil, 180*time.Millisecond)
	}
	call := func(h http.Handler, m string, hasID bool) map[string]json.RawMessage {
		t.Helper()
		id := ""
		if hasID {
			id = `"id":"qa-correlation",`
		}
		req := httptest.NewRequest("POST", "/mcp/work-items/task-cards", strings.NewReader(`{"jsonrpc":"2.0",`+id+`"method":"`+m+`","params":{"name":"task_card_create","arguments":{"title":"QA","goal":"QA","request_key":"same-key"}}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(service.WorkInputHeader, input)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if !hasID {
			if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
				t.Fatalf("notification contract changed: %d %s", rec.Code, rec.Body.String())
			}
			return nil
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || rec.Code != http.StatusOK || string(payload["id"]) != "\"qa-correlation\"" {
			t.Fatalf("bad acknowledgement: %d %s %v", rec.Code, rec.Body.String(), err)
		}
		return payload
	}
	t.Run("before commit returns a structured timeout", func(t *testing.T) {
		res := call(handler(func(ctx context.Context, _ service.WorkScope, _ string, _ service.WorkArguments) (any, error) {
			service.TaskCardTimingFrom(ctx).TransactionObserved = true
			<-ctx.Done()
			return nil, ctx.Err()
		}), "tools/call", true)
		if !strings.Contains(string(res["result"]), "task_card_timeout") {
			t.Fatal(string(res["result"]))
		}
	})
	t.Run("already committed and missed response remains recoverable", func(t *testing.T) {
		var count atomic.Int32
		release := make(chan struct{})
		h := handler(func(_ context.Context, _ service.WorkScope, _ string, a service.WorkArguments) (any, error) {
			if a.RequestKey != "same-key" {
				t.Error("retry changed key")
			}
			if count.CompareAndSwap(0, 1) {
				<-release
			}
			return map[string]string{"task_id": "one-committed-card"}, nil
		})
		first := call(h, "tools/call", true)
		close(release)
		if !strings.Contains(string(first["result"]), "task_card_outcome_unknown") {
			t.Fatal(string(first["result"]))
		}
		again := call(h, "tools/call", true)
		if count.Load() != 1 || !strings.Contains(string(again["result"]), "one-committed-card") {
			t.Fatalf("bad recovery: %d %s", count.Load(), again["result"])
		}
		call(h, "notifications/initialized", false)
	})
}
