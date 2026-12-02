package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	modelTaskPageSize     = 20
	modelTaskMessageBytes = 12 << 10
	modelTaskPayloadBytes = 32 << 10
	modelResultCursorKind = "delegated_result"
	modelPlanCursorKind   = "delegated_plan"
)

type modelTaskListItem struct {
	TaskID          *string              `json:"task_id"`
	Title           string               `json:"title,omitempty"`
	Summary         DelegatedTaskSummary `json:"summary"`
	PlanningState   string               `json:"planning_state,omitempty"`
	PlanningVersion string               `json:"planning_version,omitempty"`
	ExecutionState  string               `json:"execution_state"`
	CreatedAt       time.Time            `json:"created_at"`
}

func (d *Delegation) modelTaskList(ctx context.Context, scope DelegationScope, raw string, filter SessionFilter) (Page[modelTaskListItem], error) {
	result := Page[modelTaskListItem]{Items: []modelTaskListItem{}}
	if _, err := pageLimit(filter.Limit); err != nil {
		return result, err
	}
	if filter.Limit == 0 || filter.Limit > modelTaskPageSize {
		filter.Limit = modelTaskPageSize
	}
	page, err := d.Manager.ListSessions(ctx, scope.WorkspaceID, scope.ActorID, raw, filter)
	if err != nil {
		return result, err
	}
	result.NextCursor = page.NextCursor
	for _, task := range page.Items {
		v := modelTaskListItem{TaskID: task.TaskID, Summary: summarizeDelegatedTask(task.PlanningState, task.Lifecycle, task.Execution, nil), PlanningState: task.PlanningState, ExecutionState: task.Execution.State, CreatedAt: task.CreatedAt}
		if task.PlanningVersion != 0 {
			v.PlanningVersion = decimal(task.PlanningVersion)
		}
		if task.Title != nil {
			v.Title = boundedModelText(*task.Title, 384)
		}
		result.Items = append(result.Items, v)
	}
	return result, nil
}

type modelTaskExecution struct {
	ActiveTurnID           *string           `json:"active_turn_id,omitempty"`
	State                  string            `json:"state"`
	QueuedInputCount       int               `json:"queued_input_count"`
	BackgroundProcessCount *int              `json:"background_process_count"`
	BlockReason            string            `json:"block_reason,omitempty"`
	RequiredActions        []modelTaskAction `json:"required_actions,omitempty"`
}
type modelTaskAction struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
}
type modelTaskInputReceipt struct {
	Seq             string        `json:"seq"`
	CancelReason    string        `json:"cancel_reason,omitempty"`
	RejectionReason string        `json:"rejection_reason,omitempty"`
	ID              string        `json:"id"`
	TurnID          *string       `json:"turn_id,omitempty"`
	Status          string        `json:"status"`
	Receipt         *InputReceipt `json:"receipt,omitempty"`
}
type modelTaskResultView struct {
	AvailableActions     map[string]bool              `json:"available_actions,omitempty"`
	TaskID               *string                      `json:"task_id"`
	Title                string                       `json:"title,omitempty"`
	Summary              DelegatedTaskSummary         `json:"summary"`
	PlanningState        string                       `json:"planning_state,omitempty"`
	PlanningVersion      string                       `json:"planning_version,omitempty"`
	Lifecycle            string                       `json:"lifecycle"`
	InputRevision        string                       `json:"input_revision"`
	Input                *modelTaskInputReceipt       `json:"input,omitempty"`
	Execution            modelTaskExecution           `json:"execution"`
	SupplementReceipts   []SupplementReceipt          `json:"supplement_receipts,omitempty"`
	SupplementsTruncated bool                         `json:"supplement_receipts_truncated,omitempty"`
	ArtifactCandidates   []ArtifactSelectionCandidate `json:"artifact_candidates,omitempty"`
	ArtifactsTruncated   bool                         `json:"artifact_candidates_truncated,omitempty"`
	Messages             *[]modelTaskMessage          `json:"messages,omitempty"`
	Instruction          *string                      `json:"instruction,omitempty"`
	InstructionTruncated bool                         `json:"instruction_truncated,omitempty"`
	NextCursor           *string                      `json:"next_cursor,omitempty"`
}
type modelTaskMessage struct {
	Seq       string `json:"seq"`
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	Text      string `json:"text"`
	Continued bool   `json:"continued,omitempty"`
	Continues bool   `json:"continues,omitempty"`
}

func newModelTaskResult(task Session) modelTaskResultView {
	v := modelTaskResultView{TaskID: task.TaskID, Lifecycle: task.Lifecycle, PlanningState: task.PlanningState, InputRevision: decimal(task.InputRevision)}
	if task.Title != nil {
		v.Title = boundedModelText(*task.Title, 384)
	}
	if task.PlanningVersion != 0 {
		v.PlanningVersion = decimal(task.PlanningVersion)
	}
	execution := task.Execution
	v.Execution = modelTaskExecution{State: execution.State, ActiveTurnID: execution.ActiveTurnID, QueuedInputCount: execution.QueuedInputCount, BackgroundProcessCount: execution.BackgroundProcessCount}
	if execution.BlockReason != nil {
		v.Execution.BlockReason = boundedModelText(*execution.BlockReason, 256)
	}
	for _, action := range execution.RequiredActions {
		if len(v.Execution.RequiredActions) >= 12 {
			break
		}
		v.Execution.RequiredActions = append(v.Execution.RequiredActions, modelTaskAction{Type: action.Type, RequestID: action.RequestID, TurnID: action.TurnID})
	}
	return v
}

func (d *Delegation) modelTaskResult(ctx context.Context, scope DelegationScope, task Session, args DelegationArgs) (modelTaskResultView, error) {
	v := newModelTaskResult(task)
	cursorScope := "delegated-result:" + scope.WorkspaceID + ":" + scope.ActorID + ":" + scope.Identity.SessionID + ":" + task.ID
	var current cursor
	var err error
	if args.Cursor != "" {
		current, err = d.Manager.decodeCursor(args.Cursor, cursorScope)
		if err != nil {
			return v, err
		}
	}
	if task.PlanningState == "planned" || task.PlanningState == "canceled" {
		return d.modelPlannedTask(ctx, scope, task, args, cursorScope, current, v)
	}
	if args.Cursor != "" && (current.Kind != modelResultCursorKind || !ValidID(current.ID) || args.TurnID != "" && args.TurnID != current.ID) {
		return v, Fail("invalid_cursor", 400, "结果游标范围不匹配")
	}
	turnID := args.TurnID
	if args.Cursor != "" {
		turnID = current.ID
	}
	turn, err := d.modelTaskTurn(ctx, scope, task.ID, turnID)
	if err != nil {
		return v, err
	}
	v.Summary = summarizeDelegatedTask(task.PlanningState, task.Lifecycle, task.Execution, turn)
	if v.Summary.Result != nil {
		// Keep all variable-size data bounded; no copy of the raw Turn/result_summary.
		preview := boundedModelText(v.Summary.Result.Preview, 2048)
		v.Summary.Result.PreviewTruncated = v.Summary.Result.PreviewTruncated || preview != v.Summary.Result.Preview
		v.Summary.Result.Preview = preview
		v.Summary.Result.ErrorCode = modelTaskErrorCode(turn.Error)
	}
	if err := d.loadModelTaskReceipts(ctx, scope, task.ID, args.InputID, turn, &v); err != nil {
		return v, err
	}
	if turn != nil && scope.Channel != nil {
		if err := d.loadModelTaskArtifacts(ctx, scope, turn.ID, &v); err != nil {
			return v, err
		}
	}
	if args.IncludeMessages || args.Cursor != "" {
		messages := []modelTaskMessage{}
		v.Messages = &messages
		if turn != nil {
			messages, v.NextCursor, err = d.modelTaskMessages(ctx, scope, task.ID, turn.ID, cursorScope, current, args.Limit)
		}
		// Full text is already in messages; don't repeat the preview.
		if v.Summary.Result != nil {
			v.Summary.Result.Preview, v.Summary.Result.PreviewTruncated = "", false
		}
	}
	if err != nil {
		return v, err
	}
	return v, checkModelTaskBudget(v)
}

func (d *Delegation) modelTaskTurn(ctx context.Context, scope DelegationScope, session, turn string) (*Turn, error) {
	if turn == "" {
		return d.Store.LatestTurn(ctx, scope.WorkspaceID, scope.ActorID, session)
	}
	if !ValidID(turn) {
		return nil, Fail("invalid_argument", 400, "turn_id 无效")
	}
	out, err := d.Manager.Store.Turn(ctx, scope.WorkspaceID, scope.ActorID, session, turn)
	return &out, err
}

func (d *Delegation) loadModelTaskReceipts(ctx context.Context, scope DelegationScope, session, inputID string, turn *Turn, v *modelTaskResultView) error {
	if turn != nil {
		supplements, err := d.Store.DelegatedTurnSupplements(ctx, scope, session, turn.ID)
		if err != nil {
			return err
		}
		v.SupplementReceipts, v.SupplementsTruncated = supplements.Receipts, supplements.Truncated
	}
	if store, ok := d.Store.(DelegationReceiptStore); ok {
		input, err := store.DelegatedInputReceipt(ctx, scope, session, inputID)
		if err != nil {
			return err
		}
		if input.ID != "" {
			v.Input = &modelTaskInputReceipt{ID: input.ID, Seq: decimal(input.Seq), TurnID: input.TurnID, Status: input.Status, Receipt: input.Receipt}
			if input.CancelReason != nil {
				v.Input.CancelReason = boundedModelText(*input.CancelReason, 256)
			}
			if input.RejectionReason != nil {
				v.Input.RejectionReason = boundedModelText(*input.RejectionReason, 256)
			}
		}
	}
	return nil
}

func (d *Delegation) loadModelTaskArtifacts(ctx context.Context, scope DelegationScope, turn string, v *modelTaskResultView) error {
	if assets, ok := d.Store.(ArtifactStore); ok {
		candidates, err := assets.OfferArtifacts(ctx, scope, turn)
		if err != nil {
			return err
		}
		for i, candidate := range candidates {
			if i >= 32 {
				v.ArtifactsTruncated = true
				break
			}
			v.ArtifactCandidates = append(v.ArtifactCandidates, ArtifactSelectionCandidate{ID: candidate.ID, Name: boundedModelText(candidate.Name, 120)})
		}
	}
	return nil
}

func (d *Delegation) modelPlannedTask(ctx context.Context, scope DelegationScope, task Session, args DelegationArgs, cursorScope string, cur cursor, v modelTaskResultView) (modelTaskResultView, error) {
	store, ok := d.Store.(PlannedTaskStore)
	if !ok {
		return v, Fail("dependency_unavailable", 503, "暂时无法查看待办")
	}
	plan, err := store.PlannedTaskRead(ctx, scope, task.ID)
	if err != nil {
		return v, err
	}
	if args.Cursor != "" && (cur.Kind != modelPlanCursorKind || cur.ID != plan.TaskID || cur.High != plan.Version || cur.Seq <= 0) {
		return v, Fail("invalid_cursor", 400, "待办已变更，请重新查询")
	}
	v.Summary = summarizeDelegatedTask(plan.State, plan.Lifecycle, task.Execution, nil)
	v.PlanningState, v.PlanningVersion, v.Lifecycle = plan.State, decimal(plan.Version), plan.Lifecycle
	v.AvailableActions = plan.AvailableActions
	text, next, err := splitModelText(plan.Instruction, cur.Seq, modelTaskMessageBytes)
	if err != nil {
		return v, err
	}
	v.Instruction = &text
	if next != 0 {
		raw, err := d.Manager.encodeCursor(cursor{Scope: cursorScope, Kind: modelPlanCursorKind, ID: plan.TaskID, High: plan.Version, Seq: next})
		if err != nil {
			return v, err
		}
		v.NextCursor, v.InstructionTruncated = &raw, true
	}
	return v, checkModelTaskBudget(v)
}

// Messages are projected from immutable agent.message events. Match old
// cursors wrapping ListEvents' historical watermark; new cursors may also
// carry a byte offset into the next single event without skipping its suffix.
func (d *Delegation) modelTaskMessages(ctx context.Context, scope DelegationScope, session, turn, cursorScope string, cur cursor, limit int) ([]modelTaskMessage, *string, error) {
	const typ = "agent.message"
	eventCursorScope := eventScope(scope.WorkspaceID, scope.ActorID, session, turn, typ)
	history := cursor{Scope: eventCursorScope, Kind: "history", High: -1}
	if cur.Inner != "" {
		var err error
		history, err = d.Manager.decodeCursor(cur.Inner, eventCursorScope)
		if err != nil {
			return nil, nil, err
		}
		if history.Kind != "history" || history.Seq < 0 || history.High < history.Seq {
			return nil, nil, Fail("invalid_cursor", 400, "历史游标无效")
		}
	}
	n, err := pageLimit(limit)
	if err != nil {
		return nil, nil, err
	}
	n = min(n, 20)
	raw, high, err := d.Manager.Store.Events(ctx, scope.WorkspaceID, scope.ActorID, session, EventFilter{Turn: turn, Type: typ, After: history.Seq, High: history.High, Limit: n + 1})
	if err != nil {
		return nil, nil, err
	}
	history.High = high
	messages, offset, after, more, err := projectModelMessages(raw, n, cur.Seq, history.Seq)
	if err != nil || !more {
		return messages, nil, err
	}
	history.Seq = after
	inner, err := d.Manager.encodeCursor(history)
	if err != nil {
		return nil, nil, err
	}
	next, err := d.Manager.encodeCursor(cursor{Scope: cursorScope, ID: turn, Kind: modelResultCursorKind, Inner: inner, Seq: offset})
	return messages, &next, err
}

func projectModelMessages(events []json.RawMessage, limit int, offset, after int64) ([]modelTaskMessage, int64, int64, bool, error) {
	messages := []modelTaskMessage{}
	remaining := modelTaskMessageBytes
	for i, raw := range events {
		if i == limit || remaining < 512 {
			return messages, offset, after, true, nil
		}
		msg, err := decodeModelMessage(raw)
		if err != nil {
			return nil, 0, 0, false, err
		}
		msg.Continued = offset > 0
		msg.Text, offset, err = splitModelText(msg.Text, offset, remaining-384)
		if err != nil {
			return nil, 0, 0, false, err
		}
		msg.Continues = offset > 0
		messages = append(messages, msg)
		if offset > 0 {
			return messages, offset, after, true, nil
		}
		after, err = strconv.ParseInt(msg.Seq, 10, 64)
		if err != nil {
			return nil, 0, 0, false, err
		}
		size, err := json.Marshal(msg)
		if err != nil {
			return nil, 0, 0, false, err
		}
		remaining -= len(size) + 1
	}
	return messages, 0, after, false, nil
}

func decodeModelMessage(raw json.RawMessage) (modelTaskMessage, error) {
	var msg modelTaskMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return msg, err
	}
	var event struct {
		Content []struct{ Type, Text string }
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return msg, err
	}
	var text strings.Builder
	for _, piece := range event.Content {
		if piece.Type == "text" {
			_, _ = text.WriteString(piece.Text) // strings.Builder never returns an error.
		}
	}
	msg.Text = text.String()
	return msg, nil
}

// Only platform codes are facts. Raw messages and unknown error payloads
// are not part of the model-facing projection.
func modelTaskErrorCode(body json.RawMessage) string {
	var failure struct{ Code string }
	if json.Unmarshal(body, &failure) != nil {
		return ""
	}
	switch failure.Code {
	case "configuration_unusable", "execution_failed", "execution_state_unavailable", "event_persistence_failed", "engine_restarted", "engine_shutdown",
		"awaiting_confirmation", "human_confirmation_unresolved", "human_reapproval_required", "awaiting_work_commit", "work_boundary_unresolved":
		return failure.Code
	default:
		return ""
	}
}

func boundedModelText(text string, budget int) string {
	out, _, err := splitModelText(text, 0, budget)
	if err != nil {
		return ""
	}
	return out
}

// splitModelText is sized for JSON, including control/HTML escaping, not raw
// string bytes. A continuation always starts at a Unicode rune boundary.
func splitModelText(text string, offset int64, budget int) (string, int64, error) {
	if offset < 0 || offset > int64(len(text)) || offset < int64(len(text)) && !utf8.RuneStart(text[offset]) {
		return "", 0, Fail("invalid_cursor", 400, "正文游标无效")
	}
	text = text[offset:]
	remaining := budget - 2
	for i, r := range text {
		size := utf8.RuneLen(r)
		switch r {
		case '\b', '\f', '\n', '\r', '\t', '"', '\\':
			size = 2
		case '<', '>', '&', '\u2028', '\u2029':
			size = 6
		default:
			if r < ' ' {
				size = 6
			}
		}
		if remaining < size {
			return text[:i], offset + int64(i), nil
		}
		remaining -= size
	}
	return text, 0, nil
}

func checkModelTaskBudget(v modelTaskResultView) error {
	data, err := json.Marshal(v)
	if err == nil && len(data) > modelTaskPayloadBytes {
		return Fail("result_too_large", 422, "结果元数据超过可返回范围")
	}
	return err
}
