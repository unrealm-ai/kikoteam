-- +goose Up
-- Run only in a maintenance window with legacy writers and send workers stopped.
-- Preserve referenced Session/Input/Turn history; retire scheduler authority instead
-- of reattributing legacy work to a real user.
SET LOCAL lock_timeout = '10s';
LOCK TABLE manager_sessions, manager_inputs, manager_turns, manager_capability_calls,
 manager_work_items, manager_work_assignments, manager_work_boundaries,
 manager_human_requests, manager_human_notices, manager_channel_deliveries,
 manager_trigger_notifications IN SHARE ROW EXCLUSIVE MODE;

CREATE TEMP TABLE legacy_assignee_sessions ON COMMIT DROP AS
SELECT DISTINCT session_id AS id FROM manager_work_assignments;

CREATE TEMP TABLE legacy_work_inputs ON COMMIT DROP AS
SELECT i.id FROM manager_inputs i
WHERE i.work_assignment_id IS NOT NULL OR i.work_submission_id IS NOT NULL;
CREATE UNIQUE INDEX ON legacy_work_inputs(id);

CREATE TEMP TABLE legacy_confirmations ON COMMIT DROP AS
SELECT id,session_id FROM manager_human_requests WHERE card_task_id IS NULL;
CREATE UNIQUE INDEX ON legacy_confirmations(id);

CREATE TEMP TABLE legacy_sessions_to_drain ON COMMIT DROP AS
SELECT id FROM legacy_assignee_sessions
UNION SELECT session_id FROM legacy_confirmations
UNION SELECT root_session_id FROM manager_work_items
UNION SELECT session_id FROM manager_work_boundaries;

-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (
  SELECT FROM manager_human_requests r
  WHERE r.card_task_id IS NOT NULL AND (
   EXISTS(SELECT FROM legacy_assignee_sessions s WHERE s.id=r.session_id)
   OR EXISTS(SELECT FROM legacy_work_inputs i WHERE i.id IN (r.input_id,r.authority_input_id,r.resume_input_id)))
 ) OR EXISTS(
  SELECT FROM manager_sessions s JOIN legacy_assignee_sessions a ON a.id=s.id
  JOIN manager_tasks k ON k.id=s.task_id WHERE k.card_title IS NOT NULL
 ) THEN
  RAISE EXCEPTION 'Legacy work overlaps live task-card data; reconcile the overlap before migration 135';
 END IF;
 IF EXISTS (
  SELECT FROM manager_sessions s JOIN legacy_sessions_to_drain a ON a.id=s.id
  WHERE s.active_turn_id IS NOT NULL OR s.background_process_count<>0
   OR s.stop_revision<>s.applied_stop_revision OR s.block_reason IS NOT NULL
 ) OR EXISTS (
  SELECT FROM manager_inputs i JOIN legacy_sessions_to_drain a ON a.id=i.session_id
  WHERE i.status='started'
 ) OR EXISTS (
  SELECT FROM manager_capability_calls c JOIN legacy_sessions_to_drain a ON a.id=c.session_id
  WHERE c.status='authorized'
 ) OR EXISTS (
  SELECT FROM manager_turns t JOIN manager_work_boundaries w ON w.turn_id=t.id
  WHERE t.has_unknown_tool_results OR w.state IN ('preparing','safe','blocked')
 ) OR EXISTS (
  SELECT FROM manager_human_requests r JOIN legacy_confirmations old ON old.id=r.id
  JOIN manager_turns t ON t.id=r.turn_id WHERE t.has_unknown_tool_results OR r.state='preparing'
 ) OR EXISTS (
  SELECT FROM manager_human_notices n JOIN legacy_confirmations r ON r.id=n.request_id
  WHERE n.status IN ('leased','sending','accepted','unknown') OR n.card_refresh_until>now()
 ) OR EXISTS (
  SELECT FROM manager_channel_deliveries d
  WHERE d.status IN ('leased','sending','accepted','unknown')
   AND (d.kind LIKE 'work_item:%'
    OR EXISTS(SELECT FROM manager_work_notice_targets nt WHERE nt.channel_delivery_id=d.id)
    OR EXISTS(SELECT FROM legacy_confirmations r WHERE r.id=ANY(d.human_request_ids) OR d.kind='human_rejection:'||r.id::text))
 ) OR EXISTS (
  SELECT FROM manager_trigger_notifications n JOIN manager_work_notice_targets nt ON nt.trigger_notice_id=n.id
  WHERE n.status IN ('leased','sending','accepted','unknown')
 ) THEN
  RAISE EXCEPTION 'Legacy work or delivery has not settled; drain and reconcile it before migration 135';
 END IF;
END
$$;
-- +goose StatementEnd

-- Retain immutable history without leaving a runnable legacy input or inventing
-- account ownership when the assignment was the input's only authority.
ALTER TABLE manager_inputs ADD COLUMN IF NOT EXISTS retired_legacy_work boolean NOT NULL DEFAULT false;
ALTER TABLE manager_inputs DROP CONSTRAINT manager_input_actor;
ALTER TABLE manager_inputs ADD CONSTRAINT manager_input_actor CHECK (
 num_nonnulls(submitted_by,channel_principal_id,trigger_event_id,notification_id,work_assignment_id,card_handoff_id)+retired_legacy_work::integer=1
 AND (channel_principal_id IS NULL)=(channel_generation IS NULL));
ALTER TABLE manager_inputs DROP CONSTRAINT IF EXISTS manager_retired_legacy_work_input;
ALTER TABLE manager_inputs ADD CONSTRAINT manager_retired_legacy_work_input CHECK (
 NOT retired_legacy_work OR (source_kind='system' AND NOT trigger_agent_loop AND NOT report_enabled
  AND work_assignment_id IS NULL AND work_submission_id IS NULL AND status IN ('processed','rejected','canceled')));

UPDATE manager_sessions s SET required_actions=COALESCE((
 SELECT jsonb_agg(a ORDER BY ord) FROM jsonb_array_elements(s.required_actions) WITH ORDINALITY q(a,ord)
 WHERE a->>'type' IS DISTINCT FROM 'work_item'
  AND NOT (a->>'type' IS NOT DISTINCT FROM 'human_confirmation' AND EXISTS(
   SELECT FROM legacy_confirmations r WHERE r.id::text=a->>'request_id'
  ))
),'[]'::jsonb)
WHERE EXISTS(SELECT FROM legacy_sessions_to_drain k WHERE k.id=s.id)
 OR EXISTS(SELECT FROM jsonb_array_elements(s.required_actions) a WHERE a->>'type'='work_item');

UPDATE manager_sessions s SET lifecycle='archived',archived_at=COALESCE(s.archived_at,now())
FROM legacy_assignee_sessions k WHERE k.id=s.id;

UPDATE manager_inputs i SET
 human_request_id=NULL, trigger_agent_loop=false, report_enabled=false,
 status=CASE WHEN i.status='queued' THEN 'canceled' ELSE i.status END,
 cancel_reason=CASE WHEN i.status='queued' THEN 'legacy_human_confirmation_removed' ELSE i.cancel_reason END,
 finished_at=CASE WHEN i.status='queued' THEN now() ELSE i.finished_at END,
 context_state=CASE WHEN i.context_state='pending' THEN 'absent' ELSE i.context_state END
FROM legacy_confirmations r WHERE i.human_request_id=r.id;

UPDATE manager_inputs i SET
 retired_legacy_work=(i.work_assignment_id IS NOT NULL),
 work_assignment_id=NULL, work_submission_id=NULL, source_kind='system',
 trigger_agent_loop=false, report_enabled=false,
 status=CASE WHEN i.status='queued' THEN 'canceled' ELSE i.status END,
 cancel_reason=CASE WHEN i.status='queued' THEN 'legacy_work_removed' ELSE i.cancel_reason END,
 finished_at=CASE WHEN i.status='queued' THEN now() ELSE i.finished_at END,
 context_state=CASE WHEN i.context_state='pending' THEN 'absent' ELSE i.context_state END
FROM legacy_work_inputs k WHERE k.id=i.id;

-- Cancel only unsent legacy notifications. Keep sent receipts/history and do
-- not cancel a shared notification that still carries a current card ID.
UPDATE manager_channel_deliveries d SET
 human_request_ids=ARRAY(SELECT x.id FROM unnest(d.human_request_ids) x(id)
  WHERE NOT EXISTS(SELECT FROM legacy_confirmations r WHERE r.id=x.id)),
 status=CASE WHEN d.status='pending' AND NOT EXISTS(
  SELECT FROM unnest(d.human_request_ids) x(id) WHERE NOT EXISTS(SELECT FROM legacy_confirmations r WHERE r.id=x.id)
 ) THEN 'cancelled' ELSE d.status END
WHERE d.kind='human_confirmation' AND EXISTS(SELECT FROM legacy_confirmations r WHERE r.id=ANY(d.human_request_ids));

UPDATE manager_channel_deliveries d SET status='cancelled'
WHERE d.status='pending' AND (d.kind LIKE 'work_item:%'
 OR EXISTS(SELECT FROM manager_work_notice_targets n WHERE n.channel_delivery_id=d.id)
 OR EXISTS(SELECT FROM legacy_confirmations r WHERE d.kind='human_rejection:'||r.id::text));

UPDATE manager_trigger_notifications n SET status='cancelled'
WHERE n.status='pending' AND EXISTS(SELECT FROM manager_work_notice_targets t WHERE t.trigger_notice_id=n.id);

DELETE FROM manager_human_dm_context d USING manager_human_notices n, legacy_confirmations r
WHERE n.request_id=r.id AND d.source_id=n.id;
DELETE FROM manager_human_notices n USING legacy_confirmations r WHERE n.request_id=r.id;
DELETE FROM manager_human_recovery_audit a USING legacy_confirmations r WHERE a.request_id=r.id;
DELETE FROM manager_human_requests h USING legacy_confirmations r WHERE h.id=r.id;

DELETE FROM manager_work_notice_targets;
DELETE FROM manager_work_events;
DELETE FROM manager_work_amendments;
DELETE FROM manager_work_file_selections;
DELETE FROM manager_work_files;
UPDATE manager_work_items SET current_assignment_id=NULL,current_submission_id=NULL;
DELETE FROM manager_work_assignments;
DELETE FROM manager_work_boundaries;
DELETE FROM manager_work_items;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'Legacy work cleanup cannot be undone; restore from a verified database backup'; END $$;
-- +goose StatementEnd
