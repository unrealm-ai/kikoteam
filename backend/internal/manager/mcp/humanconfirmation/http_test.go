package humanconfirmation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/toolrecovery"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type humanMCPStore struct {
	calls  []string
	scope  service.HumanRuntimeScope
	query  service.HumanListQuery
	values []service.HumanModelAnswerItem
	answer service.HumanAnswer
	result any
	err    error
}

func (s *humanMCPStore) check(name string, scope service.HumanRuntimeScope) (any, error) {
	s.calls = append(s.calls, name)
	s.scope = scope
	if s.result != nil || s.err != nil {
		return s.result, s.err
	}
	return map[string]bool{"called": true}, nil
}

func (s *humanMCPStore) HumanChatList(_ context.Context, scope service.HumanRuntimeScope, args service.HumanListQuery) (any, error) {
	s.query = args
	return s.check("list", scope)
}

func (s *humanMCPStore) HumanTaskTool(_ context.Context, scope service.HumanRuntimeScope, op, _ string, _ *service.HumanQuestion) (any, error) {
	return s.check(op, scope)
}

func (s *humanMCPStore) HumanChatSubmission(_ context.Context, scope service.HumanRuntimeScope, _, _ string, answer *service.HumanAnswer) (any, error) {
	if answer == nil {
		return s.check("receipt", scope)
	}
	return s.check("submit", scope)
}

func (s *humanMCPStore) HumanChatSubmitValues(_ context.Context, scope service.HumanRuntimeScope, _, _ string, answer service.HumanAnswer, values []service.HumanModelAnswerItem) (any, error) {
	s.values = values
	s.answer = answer
	return s.check("submit", scope)
}

type humanMCPFixture struct {
	mux                *http.ServeMux
	store              *humanMCPStore
	input, catalog     string
	chatAuth, taskAuth string
	delegationCatalog  string
	identity           service.DelegationIdentity
}

func newHumanMCPFixture(t *testing.T) humanMCPFixture {
	t.Helper()
	secret := strings.Repeat("t", 40)
	f := humanMCPFixture{
		mux: http.NewServeMux(), store: &humanMCPStore{}, input: service.NewID(),
		identity: service.DelegationIdentity{
			SessionID: service.NewID(), EngineID: service.NewID(),
			AssignmentID: service.NewID(), Generation: 1,
		},
	}
	if err := Register(f.mux, f.store, secret); err != nil {
		t.Fatal(err)
	}
	var err error
	f.chatAuth, err = service.SignHumanMCP(secret, "chat", f.input, f.identity)
	if err != nil {
		t.Fatal(err)
	}
	f.taskAuth, err = service.SignHumanMCP(secret, "task", f.input, f.identity)
	if err != nil {
		t.Fatal(err)
	}
	grant := service.ChatToolCatalogGrant{Identity: f.identity, InputID: f.input, Family: service.ChatToolCatalogHuman}
	f.catalog, err = service.SignChatToolCatalog(secret, grant)
	if err != nil {
		t.Fatal(err)
	}
	grant.Family = service.ChatToolCatalogDelegation
	f.delegationCatalog, err = service.SignChatToolCatalog(secret, grant)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f humanMCPFixture) request(path, payload string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

const listMCP = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
const chatMCP = "/mcp/human-confirmations/chat"
const taskMCP = "/mcp/human-confirmations/task"
const stableMCP = chatMCP + "?catalog=stable"

func (f humanMCPFixture) catalogHeaders() map[string]string {
	return map[string]string{"X-Kiko-Chat-Catalog": f.catalog, "X-Kiko-Catalog-Input": f.input}
}

func (f humanMCPFixture) authHeaders(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token, "X-Kiko-Human-Input": f.input}
}

func TestStableHumanMCPCatalogAdvertisesExactlyTheAuthorizedSchemas(t *testing.T) {
	f := newHumanMCPFixture(t)
	tools := func(response *httptest.ResponseRecorder) []json.RawMessage {
		t.Helper()
		var reply struct {
			Result struct {
				Tools []json.RawMessage
			}
		}
		if err := json.Unmarshal(response.Body.Bytes(), &reply); response.Code != http.StatusOK || err != nil || len(reply.Result.Tools) != 3 {
			t.Fatalf("invalid catalog response HTTP %d: %s (%v)", response.Code, response.Body, err)
		}
		return reply.Result.Tools
	}
	authorized := tools(f.request(chatMCP, listMCP, f.authHeaders(f.chatAuth)))
	advertised := tools(f.request(stableMCP, listMCP, f.catalogHeaders()))
	stableAuthorized := tools(f.request(stableMCP, listMCP, f.authHeaders(f.chatAuth)))
	if !reflect.DeepEqual(authorized, advertised) || !reflect.DeepEqual(authorized, stableAuthorized) {
		t.Fatal("catalog-only tool schemas differ from authorized chat schemas")
	}
	if len(f.store.calls) != 0 {
		t.Fatal("discovery touched the confirmation store")
	}
}

func TestStableHumanMCPCatalogDeniesAllCallsWithoutStore(t *testing.T) {
	f := newHumanMCPFixture(t)
	requestID := service.NewID()
	calls := []struct{ name, args, storeCall string }{
		{"task_card_confirmation_list", "{}", "list"},
		{"task_card_confirmation_answer", fmt.Sprintf(`{"request_id":%q,"operation_id":"fixture","version":"1","decision":"approve","question_digest":%q,"association":"current_message","answers":[]}`, requestID, strings.Repeat("a", 64)), "submit"},
		{"task_card_confirmation_receipt", fmt.Sprintf(`{"request_id":%q,"operation_id":"fixture"}`, requestID), "receipt"},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, c.name, c.args)
			before := len(f.store.calls)
			response := f.request(stableMCP, payload, f.catalogHeaders())
			var reply struct {
				Result struct {
					IsError           bool
					StructuredContent struct {
						Error struct{ Code string }
					}
				}
			}
			if err := json.Unmarshal(response.Body.Bytes(), &reply); response.Code != http.StatusOK || err != nil || !reply.Result.IsError ||
				reply.Result.StructuredContent.Error.Code != "human_tool_forbidden" || len(f.store.calls) != before {
				t.Fatalf("catalog-only call reached authority or failed to produce typed denial: HTTP %d %s (%v)", response.Code, response.Body, err)
			}
			response = f.request(stableMCP, payload, f.authHeaders(f.chatAuth))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"called":true`) ||
				len(f.store.calls) != before+1 || f.store.calls[before] != c.storeCall ||
				f.store.scope.InputID != f.input || f.store.scope.Identity != f.identity {
				t.Fatalf("valid current chat identity did not use original path: HTTP %d %s", response.Code, response.Body)
			}
		})
	}
}

func TestStableHumanMCPCatalogCannotReplaceAuthorization(t *testing.T) {
	f := newHumanMCPFixture(t)
	for _, tc := range []struct {
		name, path string
		override   map[string]string
	}{
		{"legacy chat path", chatMCP, nil},
		{"task path", taskMCP + "?catalog=stable", nil},
		{"wrong input", stableMCP, map[string]string{"X-Kiko-Catalog-Input": service.NewID()}},
		{"wrong family", stableMCP, map[string]string{"X-Kiko-Chat-Catalog": f.delegationCatalog}},
		{"invalid catalog", stableMCP, map[string]string{"X-Kiko-Chat-Catalog": "forged"}},
		{"mixed invalid authorization", stableMCP, map[string]string{"Authorization": "Bearer forged"}},
		{"mixed empty authorization", stableMCP, map[string]string{"Authorization": ""}},
		{"browser origin", stableMCP, map[string]string{"Origin": "https://fixture.example"}},
		{"browser cookie", stableMCP, map[string]string{"Cookie": "fixture=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := f.catalogHeaders()
			for k, v := range tc.override {
				headers[k] = v
			}
			if res := f.request(tc.path, listMCP, headers); res.Code != http.StatusUnauthorized {
				t.Fatalf("unexpected discovery authorization HTTP %d: %s", res.Code, res.Body)
			}
		})
	}
	payload := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_confirmation_list_candidates","arguments":{}}}`
	if res := f.request(taskMCP, payload, f.authHeaders(f.taskAuth)); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"called":true`) || !reflect.DeepEqual(f.store.calls, []string{"recipients"}) {
		t.Fatalf("original task authorization failed HTTP %d: %s", res.Code, res.Body)
	}
}

func TestStableHumanMCPCatalogRejectsDuplicateAuthorization(t *testing.T) {
	f := newHumanMCPFixture(t)
	r := httptest.NewRequest(http.MethodPost, stableMCP, strings.NewReader(listMCP))
	for k, v := range f.authHeaders(f.chatAuth) {
		r.Header.Set(k, v)
	}
	r.Header.Add("Authorization", "Bearer different")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || len(f.store.calls) != 0 {
		t.Fatal("ambiguous Authorization should not gain any human tool authority")
	}
}

func TestHumanMCPPagedResolvedList(t *testing.T) {
	f := newHumanMCPFixture(t)
	const payload = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_confirmation_list","arguments":{"status":"resolved","request_id":"H-123456789ABC","page":2,"page_size":1}}}`
	response := f.request(chatMCP, payload, f.authHeaders(f.chatAuth))
	q := f.store.query
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"called":true`) ||
		q.Status != "resolved" || q.RequestID != "H-123456789ABC" || q.Page == nil || *q.Page != 2 || q.PageSize == nil || *q.PageSize != 1 {
		t.Fatalf("resolved filter and pagination were not forwarded: %s, %+v", response.Body, q)
	}
}

func TestModelSubmitUsesOnlyValues(t *testing.T) {
	f := newHumanMCPFixture(t)
	args := fmt.Sprintf(`"request_id":%q,"operation_id":"submit-1","version":"1","decision":"information","question_digest":%q,"association":"current_message"`, service.NewID(), strings.Repeat("a", 64))
	call := func(answer string) string {
		payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_confirmation_answer","arguments":{%s,"answers":[%s]}}}`, args, answer)
		return f.request(chatMCP, payload, f.authHeaders(f.chatAuth)).Body.String()
	}
	if body := call(`{"question_id":"time_slot","values":["1"]}`); !strings.Contains(body, `"called":true`) ||
		!reflect.DeepEqual(f.store.values, []service.HumanModelAnswerItem{{QuestionID: "time_slot", Values: []string{"1"}}}) ||
		len(f.store.answer.Answers) != 0 {
		t.Fatal("values did not reach the model submission path", body, f.store.values)
	}
	for _, invalid := range []string{`{"question_id":"time_slot","value":"1"}`, `{"question_id":"time_slot","optionIds":["1"]}`, `{"question_id":"time_slot","values":[]}`} {
		if body := call(invalid); len(f.store.calls) != 1 || strings.Contains(body, `"called":true`) {
			t.Fatal("invalid answer reached Manager", body)
		}
	}
}

func TestHumanRecoveryUsesOriginalReceiptAndPreservesExistingResult(t *testing.T) {
	requestID := service.NewID()
	submitArgs := fmt.Sprintf(`{"request_id":%q,"operation_id":"one","version":"1","decision":"approve","question_digest":%q,"association":"current_message","answers":[]}`, requestID, strings.Repeat("a", 64))
	receiptArgs := fmt.Sprintf(`{"request_id":%q,"operation_id":"one"}`, requestID)
	for _, tc := range []struct {
		name, op, args                          string
		out                                     any
		err                                     error
		action, tool, outcome, key, state, code string
	}{
		{"unknown submit", submitTool, submitArgs, nil, errors.New("private-detail"), "query", receiptTool, "unknown", "request_id", "", "dependency_unavailable"},
		{"unknown receipt", receiptTool, receiptArgs, map[string]any{"state": "unknown", "operationId": "one"}, nil, "reply_text", "", "unknown", "", "unknown", ""},
		{"conflicted known receipt", receiptTool, receiptArgs, map[string]any{"state": "not_recorded", "reason": "human_request_changed", "nextAction": "preserved"}, nil, "query", listTool, "not_applied", "request_id", "not_recorded", ""},
		{"ambiguous answer", submitTool, submitArgs, map[string]any{"state": "not_recorded", "reason": "human_request_ambiguous", "nextAction": "preserved"}, nil, "clarify", "", "not_applied", "", "not_recorded", ""},
		{"denied submit", submitTool, submitArgs, nil, service.Fail("human_tool_forbidden", 403, "not allowed"), "stop", "", "", "", "", "human_tool_forbidden"},
		{"known success", submitTool, submitArgs, map[string]any{"state": "approved", "continuation": map[string]any{"inputId": "resume-fixture"}}, nil, "", "", "", "", "approved", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHumanMCPFixture(t)
			f.store.result, f.store.err = tc.out, tc.err
			payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.op, tc.args)
			res := f.request(chatMCP, payload, f.authHeaders(f.chatAuth))
			var reply struct {
				Result struct {
					IsError           bool
					StructuredContent struct {
						Error             struct{ Code string }
						State, NextAction string
						Continuation      map[string]any
						Recovery          *toolrecovery.Hint
					}
				}
			}
			if err := json.Unmarshal(res.Body.Bytes(), &reply); err != nil || res.Code != http.StatusOK || strings.Contains(res.Body.String(), "private-detail") {
				t.Fatalf("unexpected HTTP result: %d %s (%v)", res.Code, res.Body, err)
			}
			got := reply.Result.StructuredContent
			if reply.Result.IsError != (tc.err != nil) || got.Error.Code != tc.code || got.State != tc.state || len(f.store.calls) != 1 {
				t.Fatalf("original receipt changed, or another store call was made: %s", res.Body)
			}
			if tc.state == "not_recorded" && got.NextAction != "preserved" || tc.state == "approved" && got.Continuation["inputId"] != "resume-fixture" {
				t.Fatalf("known fields omitted: %s", res.Body)
			}
			if tc.action == "" {
				if got.Recovery != nil {
					t.Fatalf("unexpected success advice: %s", res.Body)
				}
				return
			}
			h := got.Recovery
			if h == nil || h.Action != tc.action || h.Tool != tc.tool || h.Outcome != tc.outcome ||
				(tc.key != "" && h.Arguments[tc.key] != requestID) || (tc.key == "" && len(h.Arguments) > 0) ||
				(h.Tool == receiptTool && h.Arguments["operation_id"] != "one") {
				t.Fatalf("unexpected recovery: %s", res.Body)
			}
		})
	}
}
