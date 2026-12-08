package grouphistory

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type stoppedHistory struct {
	manager.SharedHistoryRuntimeStore
	liveChecks int
}

func (s *stoppedHistory) SharedHistoryInput(context.Context, manager.DelegationIdentity) (string, error) {
	s.liveChecks++
	return "", manager.Fail("permission_denied", 403, "fixture input is no longer active")
}

func TestGroupCatalogueDoesNotAuthorizeHistoryReads(t *testing.T) {
	secret := strings.Repeat("s", 40)
	scope := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	token, err := manager.SignGroupHistory(secret, scope)
	if err != nil {
		t.Fatal(err)
	}
	store := &stoppedHistory{}
	h, err := Handler(&manager.GroupHistoryRuntime{Store: store, Secret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	post := func(credential, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp/group-history", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+credential)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, step := range []struct {
		body string
		code int
	}{
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`, 200},
		{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202},
		{`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, 200},
	} {
		if w := post(token, step.body); w.Code != step.code || store.liveChecks != 0 {
			t.Fatal(w.Code, w.Body.String(), store.liveChecks)
		}
	}
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	if w := post("not-signed", list); w.Code != 401 || store.liveChecks != 0 {
		t.Fatal(w.Code, store.liveChecks)
	}
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"group_history_list_contexts","arguments":{}}}`
	if w := post(token, call); w.Code != 401 || store.liveChecks != 1 {
		t.Fatal(w.Code, store.liveChecks)
	}
	if w := post(token, "["+list+","+call+"]"); w.Code != 401 || store.liveChecks != 2 {
		t.Fatal("batch reached metadata path", w.Code, store.liveChecks)
	}
}
