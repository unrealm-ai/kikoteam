package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

func (d *Delegation) subSession(ctx context.Context, scope DelegationScope, name string, a DelegationArgs) (any, error) {
	if scope.WebGroup != nil || scope.Group && scope.Channel == nil {
		return nil, Fail("resource_not_found", 404, "子会话不可见")
	}
	scope.CardOnly = true
	if name == "start_sub_session" {
		if !ValidID(a.TaskID) || !validText(a.Instruction) {
			return nil, Fail("invalid_argument", 400, "请指定原任务和交接要求")
		}
		if err := d.filterSharedFiles(ctx, scope, a.TaskID, &a); err != nil {
			return nil, err
		}
		// createSession rechecks input focus and ownership inside the transaction.
		out, createErr := d.createTask(ctx, scope, a)
		if createErr == nil {
			return map[string]any{"accepted": true, "task_id": a.TaskID, "sub_session_id": out["session_id"]}, nil
		}
		var conflict *Error
		if !errors.As(createErr, &conflict) || conflict.Code != "card_changed" && conflict.Code != "idempotency_conflict" {
			return nil, createErr
		}
		v, err := d.delegatedTaskTarget(ctx, scope, a)
		if err != nil {
			return nil, createErr
		}
		return map[string]any{"already_started": true, "task_id": v.TaskID, "sub_session_id": v.ID}, nil
	}
	if !ValidID(a.SubSessionID) {
		return nil, Fail("invalid_argument", 400, "子会话标识无效")
	}
	v, err := d.Store.DelegatedSession(ctx, scope, a.SubSessionID)
	if err != nil {
		return nil, err
	}
	switch name {
	case "send_to_sub_session":
		if v.TaskID != nil {
			if err := d.filterSharedFiles(ctx, scope, *v.TaskID, &a); err != nil {
				return nil, err
			}
		}
		return d.supplementTask(ctx, scope, v, a)
	case "stop_sub_session":
		return d.Manager.controlTarget(ctx, Target{Workspace: scope.WorkspaceID, Actor: scope.ActorID, Session: v.ID, Source: &scope.Identity, SourceInputID: scope.InputID, Control: true, StopExecutionOnly: true}, false, false)
	default:
		if a.AfterCursor != "" && (a.Cursor != "" || a.TurnID != "" || a.IncludeMessages || a.Limit != 0) {
			return nil, Fail("invalid_argument", 400, "活动游标和结果查询请分开使用")
		}
		activity, err := d.inspectSubSession(ctx, scope, v, a.AfterCursor)
		if err != nil {
			return nil, err
		}
		if a.AfterCursor == "" {
			// Keep the old bounded result and supplement projection in the new query.
			result, err := d.modelTaskResult(ctx, scope, v, a)
			if err != nil {
				return nil, err
			}
			if report, ok := activity.(map[string]any); ok {
				report["latest_result"] = result
			}
		}
		return activity, nil
	}
}

func (d *Delegation) filterSharedFiles(ctx context.Context, scope DelegationScope, task string, a *DelegationArgs) error {
	if len(a.AttachmentIDs)+len(a.AttachmentPaths) == 0 {
		return nil
	}
	var err error
	a.AttachmentIDs, a.AttachmentPaths, err = d.Store.CardSourceAttachments(ctx, scope, task, a.AttachmentIDs, a.AttachmentPaths)
	return err
}

// Expose execution facts and committed replies, never raw tool arguments,
// outputs, model reasoning, or transient credentials.
type observedActivity struct {
	Seq    string `json:"seq"`
	Type   string `json:"type"`
	At     string `json:"occurred_at"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	Call   string `json:"tool_use_id,omitempty"`
	Text   string `json:"text,omitempty"`
}

func (d *Delegation) inspectSubSession(ctx context.Context, scope DelegationScope, v Session, after string) (any, error) {
	return d.Manager.observeActivity(ctx, scope.WorkspaceID, scope.ActorID, "sub-session-observation:"+scope.WorkspaceID+":"+scope.ActorID+":"+scope.Identity.SessionID+":"+v.ID, v, after)
}
func (s *Service) ObserveWorkspaceSession(ctx context.Context, w, actor, id, after string) (any, error) {
	v, err := s.Store.Session(ctx, w, actor, id)
	if err != nil {
		return nil, err
	}
	return s.observeActivity(ctx, w, actor, "workspace-mcp:"+w+":"+actor+":"+id, v, after)
}
func (s *Service) observeActivity(ctx context.Context, w, actor, key string, v Session, after string) (any, error) {
	const size = 16
	filter := EventFilter{High: -1, Limit: size, Backward: after == "", Type: "agent.message,agent.tool_use,agent.tool_result,turn.updated,input.updated,session.requires_action,session.error"}
	if after != "" {
		c, err := s.decodeCursor(after, key)
		if err != nil || c.Kind != "activity" || c.Seq < 0 {
			return nil, Fail("invalid_cursor", 400, "观察游标无效")
		}
		filter.After = c.Seq
	}
	rows, high, err := s.Store.Events(ctx, w, actor, v.ID, filter)
	if err != nil {
		return nil, err
	}
	if filter.Backward {
		slices.Reverse(rows)
	}
	items := make([]observedActivity, 0, len(rows))
	for _, raw := range rows {
		var item observedActivity
		if err = json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		item.Text = ""
		if item.Type == "agent.message" && item.Status == "completed" {
			var msg struct{ Content []struct{ Type, Text string } }
			if err = json.Unmarshal(raw, &msg); err != nil {
				return nil, err
			}
			for _, block := range msg.Content {
				if block.Type == "text" {
					chars := []rune(block.Text)
					item.Text = string(chars[:min(len(chars), 500)])
					break
				}
			}
		}
		items = append(items, item)
	}
	if !filter.Backward && len(items) == size {
		high, err = strconv.ParseInt(items[len(items)-1].Seq, 10, 64)
		if err != nil {
			return nil, err
		}
	}
	next, err := s.encodeCursor(cursor{Scope: key, Kind: "activity", Seq: high})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"sub_session_id": v.ID, "task_id": v.TaskID, "state": v.Execution.State,
		"queued_inputs": v.Execution.QueuedInputCount, "background_process_count": v.Execution.BackgroundProcessCount,
		"block_reason": v.Execution.BlockReason, "activity": items, "after_cursor": next,
	}, nil
}
