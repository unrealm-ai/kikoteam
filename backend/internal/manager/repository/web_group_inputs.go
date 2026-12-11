package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type webGroupJob struct {
	id, group, message, agent, actor, workspace string
	seq, groupEpoch, agentEpoch                 int64
}

const webGroupQueueLimit = 100

type webGroupInboxCursor struct {
	createdAt *time.Time
	id        string
}

const webGroupInboxAuthorized = `EXISTS(
 SELECT FROM platform_web_group_agents ga JOIN platform_web_group_members gm ON gm.group_id=ga.group_id
 WHERE ga.group_id=n.group_id AND ga.agent_id=n.agent_id AND gm.user_id=n.sender_id
   AND g.admission_epoch=n.group_epoch AND ga.admission_epoch=n.agent_epoch AND gm.admission_epoch=n.member_epoch
   AND platform_web_group_agent_allowed(g.workspace_id,n.group_id,n.agent_id,n.sender_id)
)`

// A full live queue cannot accept its next message. The eligibility check is
// only a scheduling hint: the transaction below still checks auth and capacity
// under their original locks. A revoked head remains eligible for rejection.
const webGroupInboxCandidate = `SELECT n.id,n.group_id,m.workspace_id,m.created_at
 FROM manager_web_group_inbox n
 JOIN manager_web_group_messages m ON m.id=n.message_id
 JOIN platform_web_groups g ON g.id=n.group_id
 WHERE n.status='pending'
 AND ($1::timestamptz IS NULL OR (m.created_at,n.id)>($1,NULLIF($2,'')::uuid))
 AND NOT EXISTS(SELECT FROM manager_web_group_inbox p
  WHERE p.group_id=n.group_id AND p.agent_id=n.agent_id AND p.status='pending' AND p.message_seq<n.message_seq)
 AND CASE WHEN EXISTS(
  SELECT FROM manager_conversations c
  JOIN manager_sessions s ON s.conversation_id=c.id AND s.mode='chat'
  JOIN manager_inputs i ON i.session_id=s.id AND i.status='queued'
  WHERE c.web_group_id=n.group_id AND c.agent_id=n.agent_id
    AND c.web_group_epoch=n.group_epoch AND c.web_group_agent_epoch=n.agent_epoch
  LIMIT 1 OFFSET $3
 ) THEN NOT ` + webGroupInboxAuthorized + ` ELSE true END
 ORDER BY m.created_at,n.id LIMIT 1 FOR SHARE OF g SKIP LOCKED`

func (s *Store) ProcessWebGroupInbox(ctx context.Context) error {
	var after webGroupInboxCursor
	// Capacity is screened across all lanes in SQL. Bound race/lock retries
	// within this call, walking past the skipped heads rather than busy looping.
	for range 8 {
		next, processed, err := s.tryWebGroupInbox(ctx, after)
		var pg *pgconn.PgError
		if err != nil {
			if next.createdAt == nil || !errors.As(err, &pg) || pg.Code != "55P03" {
				return err
			}
		} else if processed || next.createdAt == nil {
			return nil
		}
		after = next
	}
	return nil
}

func (s *Store) tryWebGroupInbox(ctx context.Context, after webGroupInboxCursor) (webGroupInboxCursor, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return webGroupInboxCursor{}, false, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var job webGroupJob
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, webGroupInboxCandidate, after.createdAt, after.id, webGroupQueueLimit-1).Scan(&job.id, &job.group, &job.workspace, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return webGroupInboxCursor{}, false, nil
	}
	if err != nil {
		return webGroupInboxCursor{}, false, err
	}
	next := webGroupInboxCursor{createdAt: &createdAt, id: job.id}
	// Keep group-first lock order. The group scan skips unavailable group rows;
	// bound waits on subsequent session, conversation and other row locks.
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout = '100ms'`); err != nil {
		return next, false, err
	}
	processed, err := s.processWebGroupJob(ctx, tx, job)
	return next, processed, err
}

func (s *Store) processWebGroupJob(ctx context.Context, tx *sql.Tx, job webGroupJob) (bool, error) {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT n.message_id,n.agent_id,n.sender_id,n.message_seq,n.group_epoch,n.agent_epoch,`+webGroupInboxAuthorized+`
 FROM manager_web_group_inbox n JOIN platform_web_groups g ON g.id=n.group_id
 WHERE n.id=$1 AND n.status='pending' FOR UPDATE OF n SKIP LOCKED`, job.id).Scan(&job.message, &job.agent, &job.actor, &job.seq, &job.groupEpoch, &job.agentEpoch, &allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !allowed {
		_, err = tx.ExecContext(ctx, `UPDATE manager_web_group_inbox SET status='rejected',error_code='authorization_changed',reply_done=true WHERE id=$1`, job.id)
		if err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	t, err := s.webGroupSession(ctx, tx, job)
	if err != nil {
		return false, err
	}
	if t.state.Session.Execution.QueuedInputCount >= webGroupQueueLimit {
		return false, nil
	}
	if err = s.appendWebGroupJob(ctx, tx, t, job, 0); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) webGroupSession(ctx context.Context, tx *sql.Tx, j webGroupJob) (*sessionTx, error) {
	var conversation string
	err := tx.QueryRowContext(ctx, `INSERT INTO manager_conversations(id,workspace_id,agent_id,created_by,web_group_id,web_group_epoch,web_group_agent_epoch) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(web_group_id,agent_id,web_group_epoch,web_group_agent_epoch) WHERE web_group_id IS NOT NULL DO UPDATE SET web_group_id=EXCLUDED.web_group_id RETURNING id`, service.NewID(), j.workspace, j.agent, j.actor, j.group, j.groupEpoch, j.agentEpoch).Scan(&conversation)
	if err != nil {
		return nil, err
	}
	t := &sessionTx{ctx: service.WithWebGroupExecution(ctx, service.WebGroupExecution{ConversationID: conversation}), tx: tx, target: service.Target{Workspace: j.workspace, Actor: j.actor, Conversation: conversation}, store: s}
	t.state.AgentID = j.agent
	t.state.OwnerLifecycle = "active"
	t.state.Conversation, err = scanConversation(tx.QueryRowContext(ctx, `SELECT `+conversationColumns+` FROM manager_conversations c WHERE c.id=$1`, conversation))
	if err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT enabled,admission_epoch FROM platform_agents WHERE id=$1 FOR SHARE`, j.agent).Scan(&t.state.AgentEnabled, &t.state.AdmissionEpoch); err != nil {
		return nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE conversation_id=$1 AND mode='chat' FOR UPDATE`, conversation).Scan(&t.target.Session)
	if err == nil {
		return t, t.refresh()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	cfg, err := t.Configuration("chat")
	if err != nil {
		return nil, err
	}
	v := service.Session{ID: service.NewID(), WorkspaceID: j.workspace, AgentID: j.agent, ConversationID: conversation, CreatedBy: j.actor, Mode: "chat", Lifecycle: "active", Revision: 1, Configuration: cfg, CreatedAt: time.Now().UTC()}
	if err = t.InsertSession(v); err != nil {
		return nil, err
	}
	return t, nil
}
func (s *Store) appendWebGroupJob(ctx context.Context, tx *sql.Tx, t *sessionTx, j webGroupJob, floor int64) error {
	var boundary int64
	if err := tx.QueryRowContext(ctx, `SELECT web_group_boundary FROM manager_conversations WHERE id=$1`, t.target.Conversation).Scan(&boundary); err != nil {
		return err
	}
	if boundary > floor {
		floor = boundary
	}
	var enabled bool
	var limit int
	if err := tx.QueryRowContext(ctx, `SELECT (p.history->>'enabled')::boolean,(p.history->>'limit')::integer FROM platform_agents a CROSS JOIN LATERAL (SELECT platform_agent_usage_projection(a.usage_config,'web',NULL,0)->'history' AS history) p WHERE a.id=$1`, j.agent).Scan(&enabled, &limit); err != nil {
		return err
	}
	if !enabled || limit < 0 {
		limit = 0
	}
	if remaining := webGroupQueueLimit - 1 - t.state.Session.Execution.QueuedInputCount; remaining < limit {
		limit = remaining
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+webMessageColumns+` FROM (SELECT * FROM manager_web_group_messages WHERE group_id=$1 AND seq>$2 AND seq<$3 ORDER BY seq DESC LIMIT $4) recent ORDER BY seq`, j.group, floor, j.seq, limit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit closes report errors.
	items := []service.WebGroupMessage{}
	for rows.Next() {
		v, e := scanWebMessage(rows)
		if e != nil {
			return errors.Join(e, rows.Close())
		}
		items = append(items, v)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	current, err := scanWebMessage(tx.QueryRowContext(ctx, `SELECT `+webMessageColumns+` FROM manager_web_group_messages WHERE id=$1`, j.message))
	if err != nil {
		return err
	}
	items = append(items, current)
	var trigger service.Input
	for index, msg := range items {
		isTrigger := index == len(items)-1
		text, e := webGroupInputText(ctx, tx, msg)
		if e != nil {
			return e
		}
		kind := "user"
		if msg.Kind != "user" {
			kind = "system"
		}
		input, e := t.InsertInput(service.Input{ID: service.NewID(), SessionID: t.target.Session, SubmittedBy: j.actor, Text: text, DeliveryMode: "queue", SourceKind: kind, Status: "queued", TriggerAgentLoop: &isTrigger, CreatedAt: time.Now().UTC()})
		if e != nil {
			return e
		}
		if e = t.Event("input.updated", &input.ID, nil, service.InputFields(input)); e != nil {
			return e
		}
		if isTrigger {
			trigger = input
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_conversations SET web_group_boundary=$2 WHERE id=$1`, t.target.Conversation, j.seq); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_web_group_inbox SET status='accepted',conversation_id=$2,input_id=$3 WHERE id=$1`, j.id, t.target.Conversation, trigger.ID); err != nil {
		return err
	}
	return t.SnapshotEvent()
}
func webGroupInputText(ctx context.Context, tx *sql.Tx, m service.WebGroupMessage) (string, error) {
	name := channelLabel(m.DisplayName)
	if name == "" {
		name = "群成员"
	}
	if m.Kind != "user" {
		return "[系统消息]" + name + "：" + m.Text, nil
	}
	text := "[说话人=" + name + "]"
	names := []string{}
	for _, id := range m.MentionAgentIDs {
		var label string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM platform_agents WHERE id=$1`, id).Scan(&label); err != nil {
			return "", err
		}
		label = strings.ReplaceAll(channelLabel(label), ",", "，")
		if label != "" {
			names = append(names, label)
		}
	}
	if len(names) > 0 {
		text += "[被@人=" + strings.Join(names, ",") + "]"
	}
	return text + m.Text, nil
}

// Every input (including delegated tasks/reports) records the member generation.
func (t *sessionTx) stampWebGroupInput(id string) error {
	if t.target.TaskSpaceID != "" {
		return nil
	}
	var group *string
	if err := t.tx.QueryRowContext(t.ctx, `SELECT web_group_id FROM manager_conversations WHERE id=$1`, t.target.Conversation).Scan(&group); err != nil {
		return err
	}
	if group == nil {
		return nil
	}
	var epoch int64
	if err := t.tx.QueryRowContext(t.ctx, `SELECT gm.admission_epoch FROM platform_web_group_members gm WHERE gm.group_id=$1 AND gm.user_id=$2
 AND COALESCE((
  SELECT manager_task_report_origin_live(r.id) AND i.session_id=chat.id AND i.submitted_by=gm.user_id
   AND origin.submitted_by=gm.user_id AND origin.web_group_member_epoch=gm.admission_epoch AND chat.conversation_id=$3
  FROM manager_inputs i JOIN manager_task_reports r ON r.id=i.report_id
  JOIN manager_inputs origin ON origin.id=r.origin_chat_input_id
  JOIN manager_sessions chat ON chat.id=r.target_session_id
  WHERE i.id=$4 AND i.source_kind='task_report'),manager_web_group_actor_allowed($3,$2))`, *group, t.target.Actor, t.target.Conversation, id).Scan(&epoch); err != nil {
		return visibleError(err)
	}
	_, err := t.tx.ExecContext(t.ctx, `UPDATE manager_inputs SET web_group_member_epoch=$2 WHERE id=$1`, id, epoch)
	return err
}
