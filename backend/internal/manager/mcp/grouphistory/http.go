// Package grouphistory adapts task-only bounded history reads to Manager use cases.
package grouphistory

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	contract "github.com/unrealm-ai/kikoteam/backend/contracts/grouphistory"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/discovery"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type scopeKey struct{}

func Handler(d *manager.GroupHistoryRuntime, log *slog.Logger) (http.Handler, error) {
	var specs []sdk.Tool
	if err := json.Unmarshal(contract.Tools, &specs); err != nil {
		return nil, err
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "group_history", Version: "1.0.0"}, nil)
	for _, spec := range specs {
		name := strings.TrimPrefix(spec.Name, "group_history_")
		sdk.AddTool[manager.GroupHistoryArgs, any](server, &spec, func(ctx context.Context, _ *sdk.CallToolRequest, args manager.GroupHistoryArgs) (*sdk.CallToolResult, any, error) {
			scope, ok := ctx.Value(scopeKey{}).(manager.DelegationIdentity)
			if !ok {
				return nil, nil, errors.New("unauthenticated")
			}
			out, err := d.Call(ctx, scope, name, args)
			if err == nil {
				return nil, out, nil
			}
			code, message := "dependency_unavailable", "群历史服务暂时不可用"
			var e *manager.Error
			if errors.As(err, &e) {
				code = e.Code
				message = e.Message
			}
			if log != nil {
				log.Warn("Group history operation failed", "event", "group_history.failed", "source_session_id", scope.SessionID, "operation", name, "error_code", code)
			}
			return &sdk.CallToolResult{IsError: true}, map[string]any{"error": map[string]string{"code": code, "message": message}}, nil
		})
	}
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Request-ID", manager.NewID())
		if r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		scope, err := manager.VerifyGroupHistory(d.Secret, token)
		if err != nil {
			http.Error(w, "execution authority unavailable", http.StatusUnauthorized)
			return
		}
		metadataOnly, err := discovery.Normalize(w, r, 1<<20)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if metadataOnly {
			transport.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		// All other requests use the existing live turn authorization.
		// Tool handlers also revalidate sharing and any selected query/page.
		if _, err = d.Authorize(ctx, token); err != nil {
			http.Error(w, "execution authority unavailable", http.StatusUnauthorized)
			return
		}
		transport.ServeHTTP(w, r.WithContext(context.WithValue(ctx, scopeKey{}, scope)))
	}), nil
}
