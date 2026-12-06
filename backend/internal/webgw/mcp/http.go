package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

//go:embed catalog.json
var catalog []byte

type operation struct {
	Name, Method, Path, Description string
	Locations                       map[string]string
	Schema                          map[string]any
}
type Gateway struct {
	Plugins  *platform.PluginService
	Links    *platform.WorkspaceMCP
	Business http.Handler
	Manager  *manager.Service
	Logger   *slog.Logger
}

func (g Gateway) Handler() (http.Handler, error) {
	var ops []operation
	if err := json.Unmarshal(catalog, &ops); err != nil {
		return nil, err
	}
	sv := sdk.NewServer(&sdk.Implementation{Name: "kiko-workspace", Version: "1.0"}, &sdk.ServerOptions{Instructions: "此链接操作当前 KIKO 工作区。先查询现有资源，写入时使用当前版本。ask_employee 返回回执，通过 get_question_result 查看对应输入的结果。人工确认与 OAuth 由工作区成员在网页完成。"})
	for _, op := range ops {
		sdk.AddTool(sv, &sdk.Tool{Name: op.Name, Description: op.Description, InputSchema: op.Schema, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: op.Method == http.MethodGet}}, func(ctx context.Context, _ *sdk.CallToolRequest, args map[string]any) (*sdk.CallToolResult, any, error) {
			a, ok := platform.WorkspaceMCPFrom(ctx)
			if !ok {
				return nil, nil, errors.New("缺少工作区身份")
			}
			result, err := op.call(ctx, g.Business, a, args)
			if g.Logger != nil {
				g.Logger.InfoContext(ctx, "Workspace MCP tool", "event", "workspace_mcp.tool", "workspace_id", a.Workspace, "actor_id", a.ID, "link_version", a.Version, "tool", op.Name, "success", err == nil && !result.IsError)
			}
			return result, nil, err
		})
	}
	g.chatTools(sv)
	g.resourceTools(sv)
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return sv }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if origin := r.Header.Get("Origin"); origin != "" && origin != g.Links.Origin {
			http.Error(w, "origin rejected", http.StatusForbidden)
			return
		}
		a, err := g.Links.Authenticate(r.Context(), r.PathValue("token"))
		if err != nil {
			var denied *platform.Error
			if errors.As(err, &denied) {
				http.Error(w, "invalid workspace link", http.StatusUnauthorized)
			} else {
				http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			}
			return
		}
		// A 32 MiB conversation attachment expands to about 43 MiB in JSON Base64.
		r.Body = http.MaxBytesReader(w, r.Body, 44<<20)
		transport.ServeHTTP(w, r.WithContext(platform.WithWorkspaceMCP(r.Context(), a)))
	}), nil
}
