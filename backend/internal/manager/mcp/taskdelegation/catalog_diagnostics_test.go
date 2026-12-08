package taskdelegation

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestCatalogDiagnosticsCorrelateListAndRedactCredentials(t *testing.T) {
	var dump bytes.Buffer
	secret := strings.Repeat("s", 32)
	id := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	input := manager.NewID()
	store := &catalogDelegationStore{scope: manager.DelegationScope{Identity: id, InputID: input}}
	token, err := manager.SignDelegation(secret, id)
	if err != nil {
		t.Fatal(err)
	}
	h, err := Handler(&manager.Delegation{Secret: secret, Store: store}, slog.New(slog.NewJSONHandler(&dump, nil)))
	if err != nil {
		t.Fatal(err)
	}
	request := func(tok string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/mcp/task-delegation?catalog=stable&task_cards=enabled&probe=PRIVATE_QUERY", strings.NewReader(`{"jsonrpc":"2.0","id":"PRIVATE_RPC","method":"tools/list"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+tok)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	ok := request(token)
	if ok.Code != 200 {
		t.Fatal(ok.Code)
	}
	if bad := request("PRIVATE_TOKEN"); bad.Code != 401 {
		t.Fatal(bad.Code)
	}
	out := dump.String()
	for _, expected := range []string{`"event":"mcp.task_delegation.catalog"`, `"stage":"tools/list"`, `"input_id":"` + input + `"`, `"trace_id":"` + ok.Header().Get("X-Request-ID") + `"`, `"has_card_start":true`, `"has_legacy_create":false`, `"event":"mcp.task_delegation.auth"`} {
		if !strings.Contains(out, expected) {
			t.Fatalf("missing %s in %s", expected, out)
		}
	}
	if strings.Contains(out, token) || strings.Contains(out, "PRIVATE_") {
		t.Fatal("diagnostics contained sensitive protocol fields")
	}
}
