package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type humanDMSelection struct {
	id      string
	version int64
}

// A verified quote supplies the question identity. An explicit decision or
// unambiguous form value supplies the answer; other messages remain chat inputs.
func routeQuotedHumanReply(ctx context.Context, tx *sql.Tx, w inboxWork) (bool, error) {
	var quote string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(message_metadata->>'reply_message_id','') FROM manager_channel_inbox WHERE id=$1`, w.ID).Scan(&quote); err != nil || quote == "" {
		return false, err
	}
	viewer := humanViewer{workspace: w.Workspace, actor: w.Principal, agent: w.Agent, inbox: w.ID, channel: true}
	selected, err := quotedHumanTarget(ctx, tx, viewer, quote)
	if err != nil || selected.RequestID == "" {
		return false, err
	}
	items, _, err := readHumanInbox(ctx, tx, viewer, []string{selected.RequestID}, "exact", false, 0, 1)
	if err != nil || len(items) != 1 || !humanReferenceMatches(selected, items[0]) {
		return false, err
	}
	answer, ok := quotedHumanAnswer(items[0], w.Text)
	if !ok {
		return false, nil
	}
	_, err = recordHumanAnswer(ctx, tx, viewer, selected.RequestID, answer)
	if err != nil {
		var issue *service.Error
		if errors.As(err, &issue) && issue.Status < 500 {
			return false, nil // No answer was accepted. Use normal clarification.
		}
		return false, err
	}
	if err = enqueueHumanDMContext(ctx, tx, w.Conversation, w.Principal, w.Generation, w.ID, w.Text, false); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_channel_inbox SET status='accepted',lease_token=NULL,lease_until=NULL,updated_at=now() WHERE id=$1`, w.ID); err != nil {
		return false, err
	}
	if _, err = enqueueFixedChannelReply(ctx, tx, w, "已记录你对这条确认的答复。"); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func quotedHumanTarget(ctx context.Context, tx *sql.Tx, viewer humanViewer, quote string) (humanReplyRef, error) {
	refs, err := visibleHumanClarification(ctx, tx, viewer, viewer.inbox, quote)
	if err != nil || len(refs) > 1 {
		return humanReplyRef{}, err
	}
	if len(refs) == 1 {
		return refs[0], nil
	}
	selected, err := findHumanDMSent(ctx, tx, viewer, quote)
	return humanReplyRef{RequestID: selected.id, Version: selected.version}, err
}

func quotedHumanAnswer(request service.HumanRequest, raw string) (service.HumanAnswer, bool) {
	q := request.Question
	// A quote identifies the task-card question, not the meaning of the reply.
	// Keep the quote as evidence and let the confirmation turn read the reply.
	if q.TaskID != "" {
		return service.HumanAnswer{}, false
	}
	text := strings.TrimSpace(raw)
	answer := service.HumanAnswer{Version: request.Version, Text: raw}
	if q.AnswerType == "decision" && len(q.Questions) == 0 && len(service.NumberedHumanQuestions(q.Question)) == 0 {
		switch text {
		case "同意", "批准":
			answer.Decision = "approve"
		case "不同意", "拒绝":
			answer.Decision = "reject"
		}
		return answer, answer.Decision != ""
	}
	if q.AnswerType != "information" || len(q.Questions) > 1 || text == "" || len(service.NumberedHumanQuestions(q.Question)) != 0 {
		return answer, false
	}
	value, explicit := strings.CutPrefix(text, "答复：")
	answer.Decision = "information"
	if len(q.Questions) == 0 {
		return answer, explicit && strings.TrimSpace(value) != "" && answer.Validate(q.AnswerType) == nil
	}
	item := q.Questions[0]
	field := service.HumanAnswerItem{QuestionID: item.ID, Value: strings.TrimSpace(value)}
	switch item.AnswerType {
	case "number":
	case "choice":
		found := false
		for _, option := range item.Options {
			if option.Label == strings.TrimSpace(value) || option.ID == strings.TrimSpace(value) {
				if found {
					return answer, false
				}
				field.Value = option.ID
				found = true
			}
		}
		if !found {
			return answer, false
		}
	case "text":
		if !explicit {
			return answer, false
		}
	default:
		return answer, false
	}
	answer.Answers = []service.HumanAnswerItem{field}
	missing, err := q.CheckAnswers(answer)
	return answer, err == nil && len(missing) == 0 && answer.Validate(q.AnswerType) == nil
}

// Match only provider-proven original confirmation notices.
func findHumanDMSent(ctx context.Context, tx *sql.Tx, viewer humanViewer, quote string) (humanDMSelection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT r.id,d.request_version FROM manager_human_requests r
 JOIN manager_human_notices d ON d.request_id=r.id AND d.recipient=r.recipient
 JOIN manager_channel_inbox n ON n.id=NULLIF($6,'')::uuid
 JOIN platform_channel_bindings b ON b.id=n.binding_id
 WHERE `+humanAnswerTarget+` AND d.status='sent' AND d.sent_at<=n.created_at
 AND d.workspace_id=r.workspace_id AND d.agent_id=r.agent_id AND d.binding_id=n.binding_id
 AND d.tenant_id=n.external_tenant_id AND d.connection_generation=n.connection_generation
 AND d.config_revision=n.config_revision AND b.config_revision=d.config_revision AND d.identity_epoch=n.identity_epoch
 AND d.provider='feishu' AND d.provider_chat_id=n.external_chat_id AND d.provider_message_id=$7
 LIMIT 2`, append(viewer.queryArgs(), quote)...)
	var selection humanDMSelection
	if err != nil {
		return selection, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit closes report errors below.
	if rows.Next() {
		err = rows.Scan(&selection.id, &selection.version)
		if err == nil && rows.Next() {
			selection = humanDMSelection{}
		}
	}
	return selection, errors.Join(err, rows.Err(), rows.Close())
}
