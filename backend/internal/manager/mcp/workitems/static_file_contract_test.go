package workitems

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/inputattachments"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type staticFileReader struct{ calls int }

func (r *staticFileReader) ReadInputAttachment(context.Context, service.DelegationIdentity, string) (service.InputAttachmentStatus, service.Conversation, error) {
	r.calls++
	return service.InputAttachmentStatus{Status: "downloading"}, service.Conversation{}, nil
}

func TestMaterializerStaticProfilesKeepOriginalAuthority(t *testing.T) {
	const secret = "static file MCP fixture token signing key"
	id := service.DelegationIdentity{SessionID: service.NewID(), EngineID: service.NewID(), AssignmentID: service.NewID(), Generation: 1}
	input := service.NewID()
	cardToken, err := service.SignWorkTool(secret, "mcp-task-cards", input, id)
	if err != nil {
		t.Fatal(err)
	}
	attachmentToken, err := service.SignInputAttachment(secret, id)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	reader := new(staticFileReader)
	var cardCalls int
	store := cardDeadlineStore(func(_ context.Context, _ service.WorkScope, op string, args service.WorkArguments) (any, error) {
		cardCalls++
		if op != "file_materialize" || args.File == nil || args.TaskID != "" {
			t.Fatalf("unexpected card dispatch: %s", op)
		}
		return service.MaterializedFile{Status: "ready", Path: "scoped/example.txt"}, nil
	})
	inputattachments.Register(mux, reader, &service.Service{}, secret)
	if err := Register(mux, store, secret); err != nil {
		t.Fatal(err)
	}
	rpc := func(path, token, method, args string) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + args + `}`
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(service.WorkInputHeader, input)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	catalog := func(path, token string) sdk.Tool {
		t.Helper()
		response := rpc(path, token, "tools/list", "{}")
		var data struct{ Result sdk.ListToolsResult }
		if err := json.Unmarshal(response.Body.Bytes(), &data); response.Code != 200 || err != nil {
			t.Fatalf("invalid catalog %s: %d %s", path, response.Code, response.Body)
		}
		for _, tool := range data.Result.Tools {
			if tool.Name == "file_materialize" {
				return *tool
			}
		}
		t.Fatal("file_materialize missing")
		return sdk.Tool{}
	}
	const cardPath = "/mcp/work-items/task-cards"
	const inputPath = "/mcp/input-attachments"
	for _, profile := range []string{"", "?profile=task"} {
		card, fallback := catalog(cardPath+profile, cardToken), catalog(inputPath+profile, attachmentToken)
		if card.Description != fallback.Description || !bytes.Equal(asFileSchema(t, card), asFileSchema(t, fallback)) {
			t.Fatal("schema differs between the task card and attachment-only entry points")
		}
		if bytes.Contains(asFileSchema(t, card), []byte(`"task_id":`)) == (profile != "") {
			t.Fatalf("unexpected task_id for profile %q", profile)
		}
	}
	call := func(kind string) string {
		return `{"name":"file_materialize","arguments":{"file":{"kind":"` + kind + `","id":"` + service.NewID() + `"}}}`
	}
	if rec := rpc(inputPath, attachmentToken, "tools/call", call("handoff_file")); rec.Code != 200 || !strings.Contains(rec.Body.String(), "invalid_file_ref") {
		t.Fatalf("attachment-only scope failed to reject card files: %s", rec.Body)
	}
	if rec := rpc(cardPath, attachmentToken, "tools/call", call("handoff_file")); rec.Code != 401 {
		t.Fatalf("attachment token was accepted as a card token: %s", rec.Body)
	}
	if rec := rpc(inputPath, attachmentToken, "tools/call", call("input_attachment")); !strings.Contains(rec.Body.String(), "downloading") {
		t.Fatalf("attachment-only scope lost allowed user attachments: %s", rec.Body)
	}
	if rec := rpc(cardPath+"?profile=task", cardToken, "tools/call", call("handoff_file")); !strings.Contains(rec.Body.String(), "scoped/example.txt") {
		t.Fatalf("task contract did not send card file to the owned execution: %s", rec.Body)
	}
	if cardCalls != 1 || reader.calls != 1 {
		t.Fatalf("denied operations reached a store: %d %d", cardCalls, reader.calls)
	}
}

func asFileSchema(t *testing.T, tool sdk.Tool) []byte {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
