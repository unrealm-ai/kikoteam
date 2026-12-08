// Package taskdelegation adapts the internal chat MCP to Manager use cases.
package taskdelegation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	contract "github.com/unrealm-ai/kikoteam/backend/contracts/taskdelegation"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type scopeKey struct{}

type delegationToolArgs struct {
	manager.DelegationArgs
	Instructions     string `json:"instructions,omitempty"`
	Message          string `json:"message,omitempty"`
	UserRequirements string `json:"user_requirements,omitempty"`
}

type chatAudience struct {
	channel, group, taskDetail, taskCards, current bool
}

type toolAccess struct {
	scope  manager.DelegationScope
	denial *manager.Error
	chatAudience
	schemaOnly, report, stable bool
	fixed, canStartSubSession  bool
}

func (a toolAccess) canCall(name string) bool {
	if a.schemaOnly || name == "send_task_detail_link" && !a.taskDetail || name == "reply_now" && !a.fixed {
		return false
	}
	if a.fixed && name == "start_sub_session" && !a.canStartSubSession {
		return false
	}
	return !a.report || a.channel && (name == "reply_attach_files" || name == "send_task_detail_link")
}

func (a chatAudience) listsTool(name string) bool {
	switch name {
	case "reply_now":
		return a.current
	case "reply_attach_files":
		return a.channel
	case "get_trigger_run_result":
		return a.group
	case "send_task_detail_link":
		return a.taskDetail
	case "start_sub_session":
		return a.taskCards || !a.channel && !a.group
	case "send_to_sub_session", "inspect_sub_session", "stop_sub_session":
		return !a.current && !a.taskCards && !a.channel && !a.group
	case "create_session", "list_sessions", "get_session", "supplement_task", "stop_session",
		"work_item_get_current", "work_item_amend_requirements":
		return !a.current && !a.taskCards
	default:
		return true
	}
}

var taskCardOperations = map[string]string{
	"task_card_start_sub_session":   "start_sub_session",
	"task_card_inspect_sub_session": "inspect_sub_session",
	"task_card_send_to_sub_session": "send_to_sub_session",
	"task_card_stop_sub_session":    "stop_sub_session",
	"task_card_todo_create":         "create_todo",
	"task_card_todo_list":           "list_todos",
	"task_card_todo_start":          "start_todo",
	"task_card_todo_cancel":         "cancel_todo",
	"task_card_todo_update":         "supplement_todo",
	"task_card_schedule_create":     "create_scheduled_task",
	"task_card_schedule_list":       "list_scheduled_tasks",
	"task_card_schedule_update":     "update_scheduled_task",
	"task_card_schedule_cancel":     "update_scheduled_task",
}

func Handler(d *manager.Delegation, log *slog.Logger) (http.Handler, error) {
	var specs []sdk.Tool
	if err := json.Unmarshal(contract.Tools, &specs); err != nil {
		return nil, err
	}
	catalogs := make(map[chatAudience]*sdk.Server)
	for _, audience := range []chatAudience{{}, {channel: true}, {group: true}, {channel: true, group: true}, {channel: true, taskDetail: true}, {channel: true, group: true, taskDetail: true}} {
		for _, current := range []bool{false, true} {
			audience.current, audience.taskCards = current, false
			catalogs[audience] = sdk.NewServer(&sdk.Implementation{Name: "task_delegation", Version: "1.0.0"}, nil)
			if audience.channel || !audience.group {
				audience.taskCards = true
				catalogs[audience] = sdk.NewServer(&sdk.Implementation{Name: "task_delegation", Version: "1.0.0"}, nil)
			}
		}
	}
	report := sdk.NewServer(&sdk.Implementation{Name: "task_report", Version: "1.0.0"}, nil)
	empty := sdk.NewServer(&sdk.Implementation{Name: "task_report", Version: "1.0.0"}, nil)
	for _, spec := range specs {
		name := strings.TrimPrefix(spec.Name, "task_delegation_")
		if op, ok := taskCardOperations[spec.Name]; ok {
			name = op
		}
		call := func(ctx context.Context, _ *sdk.CallToolRequest, wire delegationToolArgs) (*sdk.CallToolResult, any, error) {
			args := wire.DelegationArgs
			if spec.Name == "task_card_schedule_cancel" {
				args.Cancel = true
			}
			if name == "start_sub_session" {
				args.Instruction = wire.Instructions
			}
			if name == "send_to_sub_session" {
				args.Instruction = wire.Message
			}
			if usesUserRequirements(spec.Name) {
				args.Instruction = wire.UserRequirements
			}
			access, ok := ctx.Value(scopeKey{}).(toolAccess)
			if !ok {
				return nil, nil, errors.New("unauthenticated")
			}
			scope := access.scope
			if access.denial != nil {
				return &sdk.CallToolResult{IsError: true}, failedToolResult(name, access.denial.Code, access.denial.Message, args, nil, access.recoveryCatalog()), nil
			}
			if !access.canCall(name) {
				return &sdk.CallToolResult{IsError: true}, failedToolResult(name, "user_authorization_required", "当前输入没有调用此工具的授权", args, nil, access.recoveryCatalog()), nil
			}
			out, err := d.CallAuthorizedModel(ctx, scope, name, args)
			if err == nil && (name == "start_sub_session" || name == "inspect_sub_session" || name == "reply_attach_files" || name == "reply_now") {
				return nil, out, nil
			}
			if err == nil && name == "create_session" {
				out, err = acceptedCreation(out)
			}
			if err == nil {
				out, err = modelTaskResult(out, args.TaskID)
			}
			if err == nil {
				return nil, out, nil
			}
			code, message := "dependency_unavailable", "委派服务暂时不可用"
			var e *manager.Error
			if errors.As(err, &e) {
				code = e.Code
				message = e.Message
			}
			if log != nil {
				log.Warn("Delegation operation failed", "event", "delegation.failed", "source_session_id", scope.Identity.SessionID, "operation", name, "error_code", code)
			}
			return &sdk.CallToolResult{IsError: true}, failedToolResult(name, code, message, args, err, access.recoveryCatalog()), nil
		}
		if name == "reply_attach_files" {
			sdk.AddTool[delegationToolArgs, any](report, &spec, call)
		}
		for audience, server := range catalogs {
			if !audience.listsTool(name) {
				continue
			}
			sdk.AddTool[delegationToolArgs, any](server, &spec, call)
		}
	}
	if log != nil {
		for _, server := range catalogs {
			server.AddReceivingMiddleware(catalogDiagnostics(log))
		}
		report.AddReceivingMiddleware(catalogDiagnostics(log))
		empty.AddReceivingMiddleware(catalogDiagnostics(log))
	}
	transport := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		a, _ := r.Context().Value(scopeKey{}).(toolAccess)
		if a.report && !a.stable {
			if a.channel {
				return report
			}
			return empty
		}
		return catalogs[a.chatAudience]
	}, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		tr := catalogTrace{requestID: manager.NewID(), started: time.Now()}
		w.Header().Set("X-Request-ID", tr.requestID)
		if r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		authStart := time.Now()
		access, err := authorizeToolAccess(ctx, r, d)
		tr.auth, tr.access = time.Since(authStart), access
		noteCatalogAuthorization(log, ctx, tr, err)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "execution authority unavailable", http.StatusUnauthorized)
			return
		}
		r = r.WithContext(context.WithValue(context.WithValue(ctx, scopeKey{}, access), catalogTraceKey{}, tr))
		if err = translateLegacyToolCall(r, d, access); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		transport.ServeHTTP(w, r)
	}), nil
}

func authorizeToolAccess(ctx context.Context, r *http.Request, d *manager.Delegation) (toolAccess, error) {
	if r.URL.Query().Get("profile") == "conversation" {
		return authorizeConversationCatalog(ctx, r, d)
	}
	a := toolAccess{stable: r.URL.Query().Get("catalog") == "stable", report: r.URL.Query().Get("mode") == "report"}
	if auth := r.Header.Values("Authorization"); len(auth) != 0 {
		token, bearer := strings.CutPrefix(auth[0], "Bearer ")
		if !bearer || len(auth) != 1 {
			return a, errors.New("unauthenticated")
		}
		var err error
		a.scope, err = d.Authorize(ctx, token)
		a.report = a.report || a.scope.ReportOnly
		a.chatAudience = chatAudience{channel: a.scope.Channel != nil, group: a.scope.Group}
		a.taskDetail = a.channel && a.stable && r.URL.Query().Get("task_detail") == "enabled" && a.scope.InputID != ""
		a.taskCards = err == nil && !a.report && (a.channel || !a.group) && r.URL.Query().Get("task_cards") == "enabled"
		return a, err
	}
	if !a.stable {
		return a, errors.New("unauthenticated")
	}
	grant, err := manager.VerifyChatToolCatalog(d.Secret, r.Header.Get("X-Kiko-Catalog-Input"), r.Header.Get("X-Kiko-Chat-Catalog"))
	if err != nil || grant.Family != manager.ChatToolCatalogDelegation {
		return a, errors.New("unauthenticated")
	}
	a.schemaOnly = true
	a.chatAudience = chatAudience{channel: grant.Channel, group: grant.Group}
	return a, nil
}

// Only an immediately created task with durable IDs gets this acceptance receipt.
func acceptedCreation(out any) (any, error) {
	v, _ := out.(map[string]any)
	task, _ := v["task_id"].(*string)
	session, _ := v["session_id"].(string)
	input, _ := v["input_id"].(*string)
	if task == nil || input == nil || !manager.ValidID(*task) || !manager.ValidID(session) || !manager.ValidID(*input) {
		return nil, manager.Fail("dependency_unavailable", 503, "暂未确认任务的受理回执")
	}
	return map[string]any{"accepted": true, "task_id": *task, "input_id": *input}, nil
}

// The signed catalogue describes the conversation; the optional bearer describes
// the current input. Neither can stand in for the other.
func authorizeConversationCatalog(ctx context.Context, r *http.Request, d *manager.Delegation) (toolAccess, error) {
	var a toolAccess
	grant, err := manager.VerifyChatToolCatalog(d.Secret, r.Header.Get("X-Kiko-Catalog-Input"), r.Header.Get("X-Kiko-Chat-Catalog"))
	if err != nil || !grant.Fixed || grant.Family != manager.ChatToolCatalogDelegation {
		return a, errors.New("unauthenticated")
	}
	a.stable, a.schemaOnly, a.fixed = true, true, true
	a.canStartSubSession = grant.CanStartSubSession
	a.chatAudience = chatAudience{channel: grant.Channel, group: grant.Group, taskDetail: grant.Channel && grant.Detail, taskCards: grant.TaskCards, current: true}
	values := r.Header.Values("Authorization")
	if len(values) == 0 {
		return a, nil
	}
	token, ok := strings.CutPrefix(values[0], "Bearer ")
	if len(values) != 1 || !ok {
		return a, errors.New("unauthenticated")
	}
	identity, err := manager.VerifyDelegation(d.Secret, token)
	expected := grant.Identity
	expected.InputID = grant.InputID
	if err != nil || identity != expected {
		return a, errors.New("unauthenticated")
	}
	discovery, operation, err := conversationRequest(r)
	if err != nil {
		return a, err
	}
	if discovery {
		return a, nil // The signed schema grant is sufficient; no execution scope.
	}
	a.scope, err = d.Store.DelegationSource(ctx, identity)
	pinnedInput := identity.InputID
	var failure *manager.Error
	if errors.As(err, &failure) && failure.Code == "delegation_input_changed" {
		// The native catalogue stays fixed. Only reply operations can resolve
		// a new, already committed input in the same live turn. The store
		// independently proves the original and current actor are identical.
		if operation == "reply_attach_files" || operation == "reply_now" {
			if resolver, ok := d.Store.(interface {
				ChatReplyAfterSteer(context.Context, manager.DelegationIdentity) (manager.DelegationScope, error)
			}); ok {
				a.scope, err = resolver.ChatReplyAfterSteer(ctx, identity)
				if err == nil {
					pinnedInput = a.scope.Identity.InputID
				}
			}
		}
		if errors.As(err, &failure) && failure.Code == "delegation_input_changed" {
			// Correctly signed, stale scopes are tool failures, not MCP sign-in.
			a.denial = &manager.Error{Code: "delegation_input_changed", Status: 409, Message: "当前消息授权已变化。本次操作未执行，不需要重新登录渠道。"}
			return a, nil
		}
	}
	if errors.As(err, &failure) && (failure.Code == "resource_not_found" || failure.Code == "access_revoked") {
		a.denial = &manager.Error{Code: "user_authorization_required", Status: 403, Message: "当前消息已不可执行此操作，不需要重新登录渠道。"}
		return a, nil
	}
	a.schemaOnly, a.report = false, a.scope.ReportOnly
	if err != nil || a.scope.InputID != pinnedInput || (a.scope.Channel != nil) != grant.Channel || a.scope.Group != grant.Group {
		return a, errors.New("execution authority unavailable")
	}
	return a, nil
}

func conversationRequest(r *http.Request) (bool, string, error) {
	if r.Method != http.MethodPost {
		return r.Method == http.MethodGet, "", nil
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return false, "", err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var envelope struct {
		Method string
		Params struct{ Name string }
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return false, "", nil
	}
	switch envelope.Method {
	case "initialize", "notifications/initialized", "tools/list", "ping":
		return true, "", nil
	case "tools/call":
		return false, envelope.Params.Name, nil
	default:
		return false, "", nil
	}
}
