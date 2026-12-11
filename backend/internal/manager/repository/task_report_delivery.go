package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// A report-started chat Turn has no new inbound Inbox. Its original delegation
// supplies the immutable channel target. User-started Turns use normal replies.
func (s *Store) materializeTaskReplies(ctx context.Context) (retErr error) {
	// If an old Hub cannot claim body-bearing cards, preserve the report as
	// plain text. Cancel only unsent work under the outbox row lock.
	s.runChannelMaintenance(ctx, "release_task_report_card", `WITH picked AS MATERIALIZED (
 SELECT d.id FROM manager_channel_deliveries d
 JOIN manager_task_detail_deliveries x ON x.delivery_id=d.id JOIN manager_inputs i ON i.id=x.source_input_id
 WHERE i.source_kind='task_report' AND d.kind LIKE 'task_detail:body:%'
 AND d.created_at<now()-interval '1 minute' AND (d.status='pending' OR (d.status='leased' AND d.lease_until<now()))
 ORDER BY d.created_at,d.id LIMIT $1 FOR UPDATE OF d SKIP LOCKED
 ) UPDATE manager_channel_deliveries d SET status='cancelled',error_code='task_detail_report_not_claimed',updated_at=now()
 FROM picked WHERE d.id=picked.id`, channelMaintenanceBatch)
	rows, err := s.DB.QueryContext(ctx, `SELECT n.id,n.binding_id,n.connection_generation,'task_reply:'||t.id::text,b.provider,t.status,COALESCE(t.result_summary,''),COALESCE(card.text,''),r.id,r.source_input_id,COALESCE(r.source_turn_id::text,''),root.id,t.id,t.finished_at,root.session_id
 FROM manager_turns t JOIN manager_inputs root ON root.id=t.input_id JOIN manager_task_reports r ON r.id=root.report_id JOIN manager_sessions src ON src.id=(SELECT session_id FROM manager_inputs WHERE id=r.source_input_id) JOIN manager_tasks k ON k.id=src.task_id JOIN manager_channel_inbox n ON n.input_id=k.source_chat_input_id
 JOIN platform_channel_bindings b ON b.id=n.binding_id
 LEFT JOIN LATERAL (
   SELECT d.status,d.text FROM manager_task_detail_deliveries x JOIN manager_channel_deliveries d ON d.id=x.delivery_id
   WHERE x.source_input_id=root.id AND d.kind LIKE 'task_detail:body:%'
   ORDER BY d.created_at DESC,d.id DESC LIMIT 1
 ) card ON true
 WHERE (card.status IS NULL OR card.status IN ('failed','cancelled')) AND root.source_kind='task_report' AND t.status IN ('completed','failed','canceled','interrupted')
 AND NOT EXISTS(SELECT 1 FROM manager_channel_deliveries d WHERE d.inbox_id=n.id AND d.kind='task_reply:'||t.id::text)
 ORDER BY row_number() OVER (PARTITION BY root.session_id ORDER BY t.finished_at,t.id),t.finished_at,t.id LIMIT 50`)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, rows.Close()) }()
	type reply struct {
		inbox, binding, kind, provider, status, summary, cardText string
		generation                                                int64
		report, sourceInput, sourceTurn, chatInput, chatTurn      string
		session                                                   string
		finishedAt                                                time.Time
	}
	var pending []reply
	for rows.Next() {
		var item reply
		if err := rows.Scan(&item.inbox, &item.binding, &item.generation, &item.kind, &item.provider, &item.status, &item.summary, &item.cardText, &item.report, &item.sourceInput, &item.sourceTurn, &item.chatInput, &item.chatTurn, &item.finishedAt, &item.session); err != nil {
			return err
		}
		pending = append(pending, item)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var result error
	skipped := make(map[string]bool)
	for _, item := range pending {
		if skipped[item.session] {
			continue
		}
		text, format := taskReplyContent(item.provider, item.status, item.summary)
		if item.cardText != "" {
			text, format = item.cardText, "text" // The card was definitively not delivered.
		}
		var delivery string
		err := runChannelMaterializationItem(ctx, func(step context.Context) error {
			return s.DB.QueryRowContext(step, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,content_format)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6) ON CONFLICT(inbox_id,kind) DO NOTHING RETURNING id`, item.inbox, item.binding, item.generation, item.kind, text, format).Scan(&delivery)
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue // Another Backend already materialized the same reply.
		}
		if err != nil {
			s.channelLog(ctx, "channel.materialization_retry", "stage", "task_reply", "inbox_id", item.inbox, "error_code", channelErrorCode(err))
			skipped[item.session] = true
			result = errors.Join(result, err)
			continue
		}
		s.channelLog(ctx, "task.report_reply_materialized", "report_id", item.report, "source_input_id", item.sourceInput,
			"source_turn_id", item.sourceTurn, "target_input_id", item.chatInput, "target_turn_id", item.chatTurn,
			"delivery_id", delivery, "provider", item.provider, "status", item.status,
			"turn_to_outbox_ms", time.Since(item.finishedAt).Milliseconds())
	}
	return result
}

func taskReplyContent(provider, status, summary string) (string, string) {
	if status != "completed" {
		return "任务结果已到达，但主会话回复未成功完成，请查看任务详情。", "text"
	}
	if strings.TrimSpace(summary) == "" {
		return "任务本轮已结束，没有可发送的文字回复。", "text"
	}
	return summary, channelReplyFormat(provider, status, summary)
}
