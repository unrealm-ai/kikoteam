package workitems

import (
	"context"
	"errors"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func RegisterProgress(mux *http.ServeMux, store service.ProgressStore, secret string) error {
	chat, err := progressServer(store, false)
	if err != nil {
		return err
	}
	task, err := progressServer(store, true)
	if err != nil {
		return err
	}
	conversation := stableChatWorkCatalog(scopedHandler(chat, secret, service.ProgressAudience, service.ProgressInputHeader), chat, secret, true)
	execution := scopedHandler(task, secret, service.ProgressAudience, service.ProgressInputHeader)
	mux.HandleFunc("/mcp/task-progress", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("profile") == "task" {
			execution.ServeHTTP(w, r)
			return
		}
		conversation.ServeHTTP(w, r)
	})
	return nil
}

func progressServer(store service.ProgressStore, task bool) (*sdk.Server, error) {
	spec, err := loadCardTool("task_card_update_progress", task)
	if err != nil {
		return nil, err
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "task_progress", Version: "1.0.0"}, nil)
	sdk.AddTool(server, spec, func(ctx context.Context, _ *sdk.CallToolRequest, update service.ProgressUpdate) (*sdk.CallToolResult, any, error) {
		scope, ok := ctx.Value(scopeKey{}).(service.WorkScope)
		if !ok {
			return nil, nil, errors.New("unauthenticated")
		}
		current, err := store.UpdateTaskProgress(ctx, scope, update)
		if err == nil {
			receipt := map[string]any{"plan_version": current.PlanVersion, "event_seq": current.Seq, "updated_at": current.UpdatedAt}
			if update.TaskID != "" || current.TaskCardBound {
				receipt["next_action"] = "若本版交付已完成核验，请调用当前任务的交付工具提交后再回复用户；尚有制作工作就继续当前步骤。"
			}
			return nil, receipt, nil
		}
		code, message := "dependency_unavailable", "进展暂时无法保存"
		var failure *service.Error
		if errors.As(err, &failure) {
			code, message = failure.Code, failure.Message
		}
		return &sdk.CallToolResult{IsError: true}, map[string]any{"error": map[string]string{"code": code, "message": message}, "current": current}, nil
	})
	return server, nil
}
