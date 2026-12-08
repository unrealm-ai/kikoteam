package workitems

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestWorkMCPRejectsCredentialFromAnotherInput(t *testing.T) {
	secret := strings.Repeat("t", 40)
	id := service.DelegationIdentity{
		SessionID: service.NewID(), EngineID: service.NewID(),
		AssignmentID: service.NewID(), Generation: 1,
	}
	previousInput, currentInput := service.NewID(), service.NewID()
	mux := http.NewServeMux()
	// Only initialize the stateless MCP transport; no storage is used.
	if err := Register(mux, nil, secret); err != nil {
		t.Fatal(err)
	}
	status := func(signedInput, headerInput string) int {
		t.Helper()
		token, err := service.SignWorkTool(secret, "mcp-ordinary", signedInput, id)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp/work-items/ordinary", strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(service.WorkInputHeader, headerInput)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res.Code
	}
	if got := status(previousInput, currentInput); got != http.StatusUnauthorized {
		t.Fatalf("previous credential for current input: HTTP %d, want 401", got)
	}
	if got := status(currentInput, currentInput); got != http.StatusOK {
		t.Fatalf("matching current input credential: HTTP %d, want 200", got)
	}
}

type taskControlStub struct{}

func (taskControlStub) WorkTool(_ context.Context, scope service.WorkScope, op string, args service.WorkArguments) (any, error) {
	return map[string]any{"operation": op, "task_id": args.TaskID, "input_id": scope.InputID, "changes": args.Changes,
		"replace_deliverables": args.Deliverables != nil, "needs_acceptance": args.NeedsAcceptance}, nil
}

func TestUnifiedCardControlsMCP(t *testing.T) {
	mux := http.NewServeMux()
	secret := strings.Repeat("s", 40)
	if err := Register(mux, taskControlStub{}, secret); err != nil {
		t.Fatal(err)
	}
	id := service.DelegationIdentity{SessionID: service.NewID(), EngineID: service.NewID(), AssignmentID: service.NewID(), Generation: 1}
	input, task := service.NewID(), service.NewID()
	token, err := service.SignWorkTool(secret, "mcp-task-cards", input, id)
	if err != nil {
		t.Fatal(err)
	}
	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/mcp/work-items/task-cards", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(service.WorkInputHeader, input)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	listed := call(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`).Body.String()
	if !strings.Contains(listed, `"task_card_supplement"`) || strings.Contains(listed, `"task_card_revise"`) {
		t.Fatalf("unexpected card tools: %s", listed)
	}
	for name, op := range map[string]string{"task_card_get": "get_card", "task_card_stop": "stop_card", "task_card_supplement": "supplement_card"} {
		t.Run(name, func(t *testing.T) {
			extra := ""
			if name == "task_card_supplement" {
				extra = `,"changes":"revised length","files":[{"kind":"input_attachment","id":"` + service.NewID() + `"}]`
			}
			body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"task_id":"` + task + `"` + extra + `}}}`
			res := call(body)
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), op) || !strings.Contains(res.Body.String(), task) || !strings.Contains(res.Body.String(), input) {
				t.Fatalf("control not dispatched: %d %s", res.Code, res.Body.String())
			}
			if name == "task_card_supplement" && !strings.Contains(res.Body.String(), `"changes":"revised length"`) {
				t.Fatalf("changes not passed to Manager: %s", res.Body.String())
			}
		})
	}
	old := call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_supplement","arguments":{"task_id":"` + task + `","goal":"old field"}}}`)
	if strings.Contains(old.Body.String(), `"operation":"supplement_card"`) {
		t.Fatalf("obsolete field still routed: %s", old.Body.String())
	}
	metadata := call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_supplement","arguments":{"task_id":"` + task + `","deliverables":[],"needs_acceptance":true}}}`)
	if body := metadata.Body.String(); !strings.Contains(body, `"replace_deliverables":true`) || !strings.Contains(body, `"needs_acceptance":true`) {
		t.Fatalf("metadata-only supplement not routed: %s", body)
	}
}

func TestChatWorkCatalogueGrantIsDiscoveryOnly(t *testing.T) {
	secret := strings.Repeat("s", 40)
	mux := http.NewServeMux()
	if err := Register(mux, taskControlStub{}, secret); err != nil {
		t.Fatal(err)
	}
	if err := RegisterProgress(mux, nil, secret); err != nil {
		t.Fatal(err)
	}
	id := service.DelegationIdentity{SessionID: service.NewID(), EngineID: service.NewID(), AssignmentID: service.NewID(), Generation: 1}
	input := service.NewID()
	grant, err := service.SignChatToolCatalog(secret, service.ChatToolCatalogGrant{
		Identity: id, InputID: input, Family: service.ChatToolCatalogDelegation, Fixed: true, TaskCards: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, name, audience, inputHeader string }{
		{"/mcp/work-items/task-cards", "task_card_get", "mcp-task-cards", service.WorkInputHeader},
		{"/mcp/work-items/task-cards", saveToolName, "mcp-task-cards", service.WorkInputHeader},
		{"/mcp/task-progress", "task_card_update_progress", service.ProgressAudience, service.ProgressInputHeader},
		{"/mcp/work-items/chat-artifacts", "save_artifact_to_task_card", "mcp-chat-artifacts", service.WorkInputHeader},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bearer, e := service.SignWorkTool(secret, tc.audience, input, id)
			if e != nil {
				t.Fatal(e)
			}
			query := func(body, auth, catalogueInput string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, tc.path+"?profile=conversation", strings.NewReader(body))
				r.Header.Set("Accept", "application/json, text/event-stream")
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-Kiko-Chat-Catalog", grant)
				r.Header.Set("X-Kiko-Catalog-Input", catalogueInput)
				if auth != "" {
					r.Header.Set("Authorization", "Bearer "+auth)
					r.Header.Set(tc.inputHeader, input)
				}
				out := httptest.NewRecorder()
				mux.ServeHTTP(out, r)
				return out
			}
			const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
			read := query(list, "", input)
			write := query(list, bearer, input)
			if read.Code != 200 || write.Code != 200 || read.Body.String() != write.Body.String() || !strings.Contains(read.Body.String(), tc.name) {
				t.Fatalf("schema differs: read=%d %s write=%d %s", read.Code, read.Body, write.Code, write.Body)
			}
			if got := query(list, "", service.NewID()); got.Code != http.StatusUnauthorized {
				t.Fatalf("wrong-input catalogue: %d", got.Code)
			}
			if got := query(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+tc.name+`","arguments":{}}}`, "", input); got.Code != http.StatusForbidden {
				t.Fatalf("schema-only credential could dispatch a call: %d %s", got.Code, got.Body)
			}
		})
	}
}

type artifactSaveStub struct{ id string }

func (s artifactSaveStub) WorkTool(_ context.Context, _ service.WorkScope, op string, args service.WorkArguments) (any, error) {
	if op != "artifact_publish" || args.Path != "outputs/report.txt" {
		return nil, &service.Error{Code: "bad_fixture", Message: "unexpected operation or path"}
	}
	return service.Artifact{ID: s.id, Name: "report.txt"}, nil
}

func TestSaveArtifactUsesOnePublishedToolNameAcrossScopes(t *testing.T) {
	mux := http.NewServeMux()
	secret := strings.Repeat("s", 40)
	artifact := service.NewID()
	if err := Register(mux, artifactSaveStub{artifact}, secret); err != nil {
		t.Fatal(err)
	}
	identity := service.DelegationIdentity{SessionID: service.NewID(), EngineID: service.NewID(), AssignmentID: service.NewID(), Generation: 1}
	input, card := service.NewID(), service.NewID()

	for _, role := range []string{"chat-artifacts", "task-cards", "ordinary"} {
		t.Run(role, func(t *testing.T) {
			token, err := service.SignWorkTool(secret, "mcp-"+role, input, identity)
			if err != nil {
				t.Fatal(err)
			}
			request := func(method, params, inputHeader string) *httptest.ResponseRecorder {
				body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`
				req := httptest.NewRequest(http.MethodPost, "/mcp/work-items/"+role, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set(service.WorkInputHeader, inputHeader)
				req.Header.Set("Accept", "application/json, text/event-stream")
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				mux.ServeHTTP(res, req)
				return res
			}
			list := request("tools/list", "{}", input)
			if body := list.Body.String(); list.Code != http.StatusOK || !strings.Contains(body, `"name":"`+saveToolName+`"`) || strings.Contains(body, `"name":"`+oldSaveToolName+`"`) {
				t.Fatalf("unexpected tools/list: %d %s", list.Code, body)
			}
			for _, name := range []string{saveToolName, oldSaveToolName} {
				args := `{"name":"` + name + `","arguments":{"task_id":"` + card + `","path":"outputs/report.txt"}}`
				ok := request("tools/call", args, input)
				if body := ok.Body.String(); ok.Code != http.StatusOK || !strings.Contains(body, `"file":{"kind":"artifact","id":"`+artifact+`"}`) {
					t.Fatalf("save via %s: %d %s", name, ok.Code, body)
				}
				if got := request("tools/call", args, service.NewID()); got.Code != http.StatusUnauthorized {
					t.Fatalf("save via %s bypassed input authorization: %d", name, got.Code)
				}
				invalid := `{"name":"` + name + `","arguments":{"path":"outputs/report.txt","unexpected":true}}`
				if got := request("tools/call", invalid, input); strings.Contains(got.Body.String(), artifact) {
					t.Fatalf("save via %s bypassed argument validation: %s", name, got.Body)
				}
			}
		})
	}
}
