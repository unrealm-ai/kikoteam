// Package taskdelegation adapts the internal chat MCP to Manager use cases.
package taskdelegation

import (
	"context"
	"encoding/json"
	"errors"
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
	channel, group, taskDetail, taskCards bool
}

type toolAccess struct {
	scope manager.DelegationScope
	chatAudience
	schemaOnly, report, stable bool
}

func (a toolAccess) canCall(name string) bool {
	if a.schemaOnly || name == "send_task_detail_link" && !a.taskDetail {
		return false
	}
	return !a.report || a.channel && (name == "select_artifacts_for_delivery" || name == "send_task_detail_link")
}

func (a chatAudience) listsTool(name string) bool {
	switch name {
	case "select_artifacts_for_delivery":
		return a.channel
	case "get_trigger_run_result":
		return a.group
	case "send_task_detail_link":
		return a.taskDetail
	case "start_sub_session", "send_to_sub_session", "inspect_sub_session", "stop_sub_session":
		return a.taskCards || !a.channel && !a.group
	case "create_session", "list_sessions", "get_session", "supplement_task", "stop_session":
		return !a.taskCards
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
		catalogs[audience] = sdk.NewServer(&sdk.Implementation{Name: "task_delegation", Version: "1.0.0"}, nil)
		if audience.channel || !audience.group {
			audience.taskCards = true
			catalogs[audience] = sdk.NewServer(&sdk.Implementation{Name: "task_delegation", Version: "1.0.0"}, nil)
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
			if !access.canCall(name) {
				return &sdk.CallToolResult{IsError: true}, failedToolResult(name, "user_authorization_required", "当前输入没有调用此工具的授权", args, nil), nil
			}
			out, err := d.CallModel(ctx, scope, name, args)
			if err == nil && (name == "start_sub_session" || name == "inspect_sub_session") {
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
			return &sdk.CallToolResult{IsError: true}, failedToolResult(name, code, message, args, err), nil
		}
		if name == "select_artifacts_for_delivery" {
			sdk.AddTool[delegationToolArgs, any](report, &spec, call)
		}
		for audience, server := range catalogs {
			if !audience.listsTool(name) {
				continue
			}
			sdk.AddTool[delegationToolArgs, any](server, &spec, call)
		}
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
		w.Header().Set("X-Request-ID", manager.NewID())
		if r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		access, err := authorizeToolAccess(ctx, r, d)
		if err != nil {
			http.Error(w, "execution authority unavailable", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		r = r.WithContext(context.WithValue(ctx, scopeKey{}, access))
		if err = translateLegacyToolCall(r, d, access); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		transport.ServeHTTP(w, r)
	}), nil
}

func authorizeToolAccess(ctx context.Context, r *http.Request, d *manager.Delegation) (toolAccess, error) {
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
