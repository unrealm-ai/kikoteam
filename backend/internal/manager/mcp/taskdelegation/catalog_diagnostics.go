package taskdelegation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type catalogTraceKey struct{}

type catalogTrace struct {
	requestID string
	started   time.Time
	auth      time.Duration
	access    toolAccess
}

func catalogAudience(a toolAccess) string {
	switch {
	case a.schemaOnly:
		return "schema"
	case a.report:
		return "report"
	case a.channel && a.group:
		return "channel_group"
	case a.channel:
		return "channel_private"
	case a.group:
		return "web_group"
	default:
		return "web_private"
	}
}

func catalogAuthResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	default:
		var typed *manager.Error
		if errors.As(err, &typed) {
			switch typed.Status { // Log only a fixed reason, never text or arbitrary error codes.
			case http.StatusNotFound, http.StatusForbidden:
				return "scope_unavailable"
			case http.StatusUnauthorized:
				return "rejected"
			}
		}
		return "lookup_or_auth_error"
	}
}

func (tr catalogTrace) fields() []any {
	a := tr.access
	return []any{"trace_id", tr.requestID, "session_id", a.scope.Identity.SessionID, "input_id", a.scope.InputID,
		"audience", catalogAudience(a), "task_cards", a.taskCards, "auth_ms", tr.auth.Milliseconds()}
}

func noteCatalogAuthorization(log *slog.Logger, ctx context.Context, tr catalogTrace, err error) {
	if log == nil || err == nil && tr.auth < 250*time.Millisecond {
		return
	}
	level := slog.LevelInfo
	if err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		level = slog.LevelWarn
	}
	log.Log(ctx, level, "Task delegation MCP authorization", append(tr.fields(),
		"event", "mcp.task_delegation.auth", "outcome", catalogAuthResult(err))...)
}

func catalogDiagnostics(log *slog.Logger) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method != "initialize" && method != "tools/list" {
				return next(ctx, method, req)
			}
			tr, ok := ctx.Value(catalogTraceKey{}).(catalogTrace)
			if !ok {
				return next(ctx, method, req)
			}
			at := time.Now()
			result, err := next(ctx, method, req)
			n, legacy, card := 0, false, false
			if v, ok := result.(*sdk.ListToolsResult); ok && v != nil {
				n = len(v.Tools)
				for _, t := range v.Tools {
					if t == nil {
						continue
					}
					legacy = legacy || t.Name == "task_delegation_create_session"
					card = card || t.Name == "task_card_start_sub_session"
				}
			}
			outcome := "ok"
			if err != nil {
				outcome = "catalog_error"
			}
			log.InfoContext(ctx, "Task delegation MCP catalog", append(tr.fields(),
				"event", "mcp.task_delegation.catalog", "stage", method, "catalog_ms", time.Since(at).Milliseconds(),
				"elapsed_ms", time.Since(tr.started).Milliseconds(), "tools_count", n, "has_legacy_create", legacy,
				"has_card_start", card, "outcome", outcome)...)
			return result, err
		}
	}
}
