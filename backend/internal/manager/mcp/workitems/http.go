package workitems

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	contract "github.com/unrealm-ai/kikoteam/backend/contracts/workitems"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

type scopeKey struct{}

const saveToolName = "save_artifact_to_task_card"
const oldSaveToolName = "save_artifact"

// Calls from a cached catalogue can still use the old name. Discovery
// only shows the new name, and both spellings run the same scoped tool.
func acceptOldSaveToolName(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		if call, ok := req.(*sdk.CallToolRequest); ok && method == "tools/call" && call.Params != nil && call.Params.Name == oldSaveToolName {
			call.Params.Name = saveToolName
		}
		return next(ctx, method, req)
	}
}

func Register(mux *http.ServeMux, store service.WorkToolStore, secret string) error {
	return RegisterWithLogger(mux, store, secret, nil)
}

func RegisterWithLogger(mux *http.ServeMux, store service.WorkToolStore, secret string, log *slog.Logger) error {
	var specs map[string]*sdk.Tool
	if err := json.Unmarshal(contract.Tools, &specs); err != nil {
		return err
	}
	artifacts := sdk.NewServer(&sdk.Implementation{Name: "artifacts", Version: "1.0.0"}, nil)
	artifacts.AddReceivingMiddleware(acceptOldSaveToolName)
	chatSave, err := loadCardTool(saveToolName, false)
	if err != nil {
		return err
	}
	addTool(artifacts, chatSave, store, "artifact_publish")
	mux.Handle("/mcp/work-items/chat-artifacts", stableChatWorkCatalog(handler(artifacts, secret, "chat-artifacts"), artifacts, secret, false))
	cards, err := taskCardServer(store, log, false)
	if err != nil {
		return err
	}
	taskCards, err := taskCardServer(store, log, true)
	if err != nil {
		return err
	}
	chat := stableChatWorkCatalog(cardHandler(cards, secret, log, 5*time.Second), cards, secret, true)
	task := cardHandler(taskCards, secret, log, 5*time.Second)
	mux.HandleFunc("/mcp/work-items/task-cards", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("profile") == "task" {
			task.ServeHTTP(w, r)
			return
		}
		chat.ServeHTTP(w, r)
	})
	for _, role := range []string{"ordinary", "assignee", "review"} {
		server := sdk.NewServer(&sdk.Implementation{Name: "work_items", Version: "1.0.0"}, nil)
		server.AddReceivingMiddleware(acceptOldSaveToolName)
		addTool(server, chatSave, store, "artifact_publish")
		if role != "ordinary" {
			addTool(server, specs["work_item_list_handoff_employees"], store, "employees")
			addTool(server, specs["work_item_get_current"], store, "get")
			addTool(server, specs["work_item_read_file"], store, "file")
		}
		if role == "review" {
			addTool(server, specs["work_item_accept"], store, "accept")
		}
		mux.Handle("/mcp/work-items/"+role, handler(server, secret, role))
	}
	return nil
}

func loadCardTool(name string, task bool) (*sdk.Tool, error) {
	spec, err := toolcontract.Load(name, task)
	if err != nil {
		return nil, err
	}
	return &sdk.Tool{Name: spec.Name, Description: spec.Description, InputSchema: spec.InputSchema}, nil
}

func taskCardServer(store service.WorkToolStore, log *slog.Logger, task bool) (*sdk.Server, error) {
	server := sdk.NewServer(&sdk.Implementation{Name: "task_cards", Version: "1.0.0"}, nil)
	server.AddReceivingMiddleware(acceptOldSaveToolName)
	for name, op := range map[string]string{
		"task_card_create": "create_task", "task_card_get": "get_card", "task_card_supplement": "supplement_card", "task_card_stop": "stop_card", "task_card_list": "list_task_cards",
		"task_card_submit_result": "finish_task", saveToolName: "artifact_publish", "file_materialize": "file_materialize",
	} {
		spec, err := loadCardTool(name, task)
		if err != nil {
			return nil, err
		}
		addCardTool(server, spec, store, op, log, cardBusinessBudget)
	}
	return server, nil
}

func addTool(server *sdk.Server, spec *sdk.Tool, store service.WorkToolStore, op string) {
	sdk.AddTool(server, spec, func(ctx context.Context, _ *sdk.CallToolRequest, args service.WorkArguments) (*sdk.CallToolResult, any, error) {
		scope, ok := ctx.Value(scopeKey{}).(service.WorkScope)
		if !ok {
			return nil, nil, errors.New("unauthenticated")
		}
		out, err := store.WorkTool(ctx, scope, op, args)
		if err == nil {
			return nil, withFileReference(op, out), nil
		}
		code, message := "dependency_unavailable", "事项服务暂不可用"
		var failure *service.Error
		if errors.As(err, &failure) {
			code, message = failure.Code, failure.Message
		}
		return &sdk.CallToolResult{IsError: true}, map[string]any{"error": map[string]string{"code": code, "message": message}}, nil
	})
}

func withFileReference(op string, out any) any {
	if a, ok := out.(service.Artifact); ok && op == "artifact_publish" {
		return struct {
			service.Artifact
			File service.FileRef `json:"file"`
		}{a, service.FileRef{Kind: service.FileArtifact, ID: a.ID}}
	}
	return out
}

func handler(server *sdk.Server, secret, role string) http.Handler {
	return scopedHandler(server, secret, "mcp-"+role, service.WorkInputHeader)
}

func scopedHandler(server *sdk.Server, secret, audience, header string) http.Handler {
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Request-ID", service.NewID())
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		input := r.Header.Get(header)
		id, err := service.VerifyWorkTool(secret, audience, input, token)
		if !bearer || err != nil || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		scope := service.WorkScope{Identity: id, InputID: input}
		transport.ServeHTTP(w, r.WithContext(context.WithValue(ctx, scopeKey{}, scope)))
	})
}
