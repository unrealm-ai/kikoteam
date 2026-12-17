package humanconfirmation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type boundaryTestStore struct {
	scope             service.HumanRuntimeScope
	op, receipt, task string
	work              service.WorkArguments
	question          *service.HumanQuestion
	err               error
}

func (s *boundaryTestStore) HumanTaskTool(_ context.Context, scope service.HumanRuntimeScope, op, _ string, q *service.HumanQuestion) (any, error) {
	s.scope, s.op, s.question = scope, op, q
	if op == "recipients" {
		return map[string]string{"version": "1"}, s.err
	}
	return service.HumanRequest{ID: s.receipt, State: "preparing", Question: service.HumanQuestion{TaskID: s.task}}, s.err
}
func (s *boundaryTestStore) ReplaceCardConfirmation(_ context.Context, scope service.HumanRuntimeScope, _ string, version int64, q *service.HumanQuestion) (any, error) {
	s.scope, s.op, s.question = scope, "replace", q
	return service.HumanRequest{ID: s.receipt, State: "pending", Version: version}, s.err
}
func (s *boundaryTestStore) CardHandoffTool(_ context.Context, scope service.HumanRuntimeScope, op string, work service.WorkArguments) (any, error) {
	s.scope, s.op, s.work = scope, op, work
	return map[string]string{"id": s.receipt, "task_id": s.task, "state": "preparing"}, s.err
}

type boundaryMCPResult struct {
	Result struct {
		Meta              map[string]any
		StructuredContent map[string]any
		IsError           bool
		Tools             []struct {
			Name        string
			InputSchema json.RawMessage
		}
	}
}

func boundaryFixture(t *testing.T) (*boundaryTestStore, service.DelegationIdentity, string, func(string, string, string, map[string]string) *httptest.ResponseRecorder, func(string, string) string) {
	t.Helper()
	store := &boundaryTestStore{receipt: service.NewID(), task: service.NewID()}
	const secret = "credential-that-is-long-enough-for-test"
	identity := service.DelegationIdentity{SessionID: service.NewID(), AssignmentID: service.NewID(), EngineID: service.NewID(), Generation: 1}
	input := service.NewID()
	mux := http.NewServeMux()
	if err := RegisterCardBoundaries(mux, store, secret); err != nil {
		t.Fatal(err)
	}
	req := func(profile, token, body string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, BoundaryMCPPrefix+profile, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set(humanInputHeader, input)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	token := func(profile, input string) string {
		t.Helper()
		result, err := service.SignCardBoundaryMCP(secret, profile, input, identity)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	return store, identity, input, req, token
}

func boundaryCall(name, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
}

func decodeBoundary(t *testing.T, response *httptest.ResponseRecorder) boundaryMCPResult {
	t.Helper()
	// SDK response has protocol-defined underscore-prefixed metadata.
	var result boundaryMCPResult
	var meta struct {
		Result struct {
			Value map[string]any `json:"_meta"`
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); response.Code != http.StatusOK || err != nil {
		t.Fatalf("HTTP %d: %s (%v)", response.Code, response.Body, err)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	result.Result.Meta = meta.Result.Value
	return result
}

func TestCardBoundaryGrantsAreBoundToProfileAndInput(t *testing.T) {
	store, _, input, call, token := boundaryFixture(t)
	payload := boundaryCall("task_card_confirmation_list_candidates", "{}")
	for _, test := range []struct {
		profile, credential string
		headers             map[string]string
	}{
		{"task", token("chat", input), nil},
		{"chat", token("correction-chat", input), nil},
		{"correction-chat", token("correction-task", input), nil},
		{"correction-task", token("task", input), nil},
		{"task", token("task", service.NewID()), nil},
		{"task", token("task", input), map[string]string{"Origin": "https://example.invalid"}},
		{"task", token("task", input), map[string]string{"Cookie": "kiko_session=test"}},
	} {
		if response := call(test.profile, test.credential, payload, test.headers); response.Code != http.StatusUnauthorized || store.op != "" {
			t.Fatalf("bad grant: %d %s, store %s", response.Code, response.Body, store.op)
		}
	}
	schemas := make(map[string]string)
	for _, profile := range []string{"chat", "task", "correction-chat", "correction-task"} {
		result := decodeBoundary(t, call(profile, token(profile, input), listMCP, nil))
		want := 5
		if strings.HasPrefix(profile, "correction-") {
			want = 2
		}
		if len(result.Result.Tools) != want {
			t.Fatalf("unexpected %s tool list: %+v", profile, result.Result.Tools)
		}
		for _, item := range result.Result.Tools {
			if item.Name == "task_card_confirmation_request" {
				schemas[profile] = string(item.InputSchema)
				if strings.Contains(schemas[profile], `"task_id"`) != (profile == "chat" || profile == "correction-chat") {
					t.Fatalf("wrong %s confirmation projection: %s", profile, item.InputSchema)
				}
			}
		}
	}
	for _, mode := range []string{"chat", "task"} {
		if schemas[mode] == "" || schemas[mode] != schemas["correction-"+mode] {
			t.Fatalf("correction did not reuse the exact %s contract", mode)
		}
		for _, name := range []string{"task_card_handoff", "task_card_confirmation_replace"} {
			profile := "correction-" + mode
			response := call(profile, token(profile, input), boundaryCall(name, "{}"), nil)
			if !strings.Contains(response.Body.String(), `"error"`) || store.op != "" {
				t.Fatalf("correction called a forbidden tool: %s", response.Body)
			}
		}
	}
}

func TestCardBoundaryReturnsTrustedMetadataOnlyForPreparation(t *testing.T) {
	store, identity, input, call, token := boundaryFixture(t)
	cc := token("correction-task", input)
	args := fmt.Sprintf(`{"candidate_id":%q,"rules_version":"1","type":"approval","goal":"核对","background":"示例","known_facts":[],"proposed_action":"继续","impact_scope":"本卡","if_not_confirmed":"等待"}`, service.NewID())
	resp := decodeBoundary(t, call("correction-task", cc, boundaryCall("task_card_confirmation_request", args), nil))
	meta, _ := resp.Result.Meta[boundaryMeta].(map[string]any)
	if resp.Result.IsError || meta["kind"] != "human" || meta["id"] != store.receipt || meta["task_id"] != store.task ||
		store.op != "request" || store.scope.InputID != input || store.scope.Identity != identity || store.scope.CardBoundaryProfile != "correction-task" ||
		store.question.TaskID != "" || store.question.DecisionRequired == nil || !*store.question.DecisionRequired {
		t.Fatalf("incorrect preparation or scope: %+v, %+v", resp.Result, store)
	}
	form := strings.Replace(args, `"approval"`, `"form"`, 1)
	form = strings.TrimSuffix(form, "}") + `,"questions":[{"id":"q1","text":"示例","required":true,"answer_type":"text"}]}`
	store.op = ""
	resp = decodeBoundary(t, call("correction-task", cc, boundaryCall("task_card_confirmation_request", form), nil))
	if !resp.Result.IsError || resp.Result.Meta[rejectedMeta] != true || store.op != "" {
		t.Fatalf("correction accepted a form: %+v", resp.Result)
	}
	chatCorrection := token("correction-chat", input)
	resp = decodeBoundary(t, call("correction-chat", chatCorrection, boundaryCall("task_card_confirmation_request", args), nil))
	if !resp.Result.IsError || resp.Result.Meta[rejectedMeta] != true || store.op != "" {
		t.Fatalf("an SDK predispatch schema rejection is definitely safe: %+v", resp.Result)
	}
	withCard := strings.TrimSuffix(args, "}") + fmt.Sprintf(`,"task_id":%q}`, store.task)
	resp = decodeBoundary(t, call("correction-chat", chatCorrection, boundaryCall("task_card_confirmation_request", withCard), nil))
	meta, _ = resp.Result.Meta[boundaryMeta].(map[string]any)
	if resp.Result.IsError || meta["kind"] != "human" || store.question.TaskID != store.task {
		t.Fatalf("cached normal chat schema was not accepted: %+v", resp.Result)
	}
	tc := token("task", input)
	changed := strings.Replace(args, fmt.Sprintf(`"candidate_id":%q,"rules_version":"1",`, store.question.CandidateID),
		fmt.Sprintf(`"request_id":%q,"request_version":"2",`, service.NewID()), 1)
	resp = decodeBoundary(t, call("task", tc, boundaryCall("task_card_confirmation_replace", changed), nil))
	if resp.Result.IsError || len(resp.Result.Meta) != 0 || resp.Result.StructuredContent["status"] != "waiting_human" ||
		resp.Result.StructuredContent["request_version"] != "2" || store.op != "replace" {
		t.Fatalf("replacement must not initiate another Engine boundary: %+v, %+v", resp.Result, store)
	}
	employee := service.NewID()
	resp = decodeBoundary(t, call("task", tc, boundaryCall("task_card_handoff",
		fmt.Sprintf(`{"target_employee_id":%q,"summary":"核对完毕"}`, employee)), nil))
	meta, _ = resp.Result.Meta[boundaryMeta].(map[string]any)
	if resp.Result.IsError || meta["kind"] != "handoff" || meta["id"] != store.receipt || meta["task_id"] != store.task ||
		store.work.TargetEmployeeID != employee || store.work.OperationID != "card-mcp:"+input {
		t.Fatalf("handoff result / derived operation ID: %+v, %+v", resp.Result, store)
	}
	store.err = errors.New("database connection disappeared after a possible commit")
	unknown := decodeBoundary(t, call("task", tc, boundaryCall("task_card_handoff",
		fmt.Sprintf(`{"target_employee_id":%q,"summary":"核对完毕"}`, employee)), nil))
	if !unknown.Result.IsError || len(unknown.Result.Meta) != 0 {
		t.Fatalf("ambiguous result falsely marked definite: %+v", unknown.Result)
	}
	store.err = service.Fail("card_handoff_unavailable", 409, "不可交接")
	rejected := decodeBoundary(t, call("task", tc, boundaryCall("task_card_handoff",
		fmt.Sprintf(`{"target_employee_id":%q,"summary":"核对完毕"}`, employee)), nil))
	if !rejected.Result.IsError || rejected.Result.Meta[rejectedMeta] != true {
		t.Fatalf("known business rejection didn't mark the safe refusal: %+v", rejected.Result)
	}
}
