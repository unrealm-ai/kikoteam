-- Run after migration 133, with application traffic/workers drained.
-- Dry run by default. Apply explicitly with psql -X -v apply=on.
\set ON_ERROR_STOP on
\if :{?apply}
\else
\set apply off
\endif

BEGIN;
SET LOCAL lock_timeout = '10s';

\if :apply
LOCK TABLE manager_human_requests, manager_inputs, manager_sessions,
 manager_human_notices, manager_human_recovery_audit, manager_channel_deliveries
 IN SHARE ROW EXCLUSIVE MODE;
\endif

CREATE TEMP TABLE old_confirmations ON COMMIT DROP AS
SELECT id, session_id, version, input_id, answer_input_id, answer_channel_inbox_id, resume_input_id
FROM manager_human_requests WHERE card_task_id IS NULL;
CREATE UNIQUE INDEX ON old_confirmations(id);

SELECT count(*) AS legacy_confirmations FROM old_confirmations;
SELECT count(*) AS card_confirmations_preserved FROM manager_human_requests WHERE card_task_id IS NOT NULL;
SELECT count(*) AS queued_legacy_resumes FROM manager_inputs i
JOIN old_confirmations r ON r.id=i.human_request_id WHERE i.status='queued';

\if :apply
DO $$
BEGIN
 IF EXISTS (
  SELECT FROM manager_sessions s JOIN old_confirmations r ON r.session_id=s.id
  WHERE s.active_turn_id IS NOT NULL
 ) OR EXISTS(
  SELECT FROM manager_human_notices n JOIN old_confirmations r ON r.id=n.request_id
  WHERE n.status IN ('sending','leased')
 ) THEN
  RAISE EXCEPTION 'Legacy execution or delivery still active; drain workers and recheck before correction';
 END IF;
END
$$;

UPDATE manager_sessions s SET required_actions=COALESCE((
 SELECT jsonb_agg(a ORDER BY ord) FROM jsonb_array_elements(s.required_actions) WITH ORDINALITY q(a,ord)
 WHERE NOT (a->>'type'='human_confirmation' AND EXISTS(
  SELECT FROM old_confirmations r WHERE r.id::text=a->>'request_id'
 ))
),'[]'::jsonb)
WHERE EXISTS(SELECT FROM old_confirmations r WHERE r.session_id=s.id);

-- Keep ordinary messages and completed turn history; never schedule a legacy
-- continuation as ordinary work just because its request FK was removed.
UPDATE manager_inputs i SET
 human_request_id=NULL,
 trigger_agent_loop=false,
 status=CASE WHEN i.status='queued' THEN 'canceled' ELSE i.status END,
 cancel_reason=CASE WHEN i.status='queued' THEN 'legacy_human_confirmation_removed' ELSE i.cancel_reason END,
 finished_at=CASE WHEN i.status='queued' THEN now() ELSE i.finished_at END,
 context_state=CASE WHEN i.context_state='pending' THEN 'absent' ELSE i.context_state END
FROM old_confirmations r WHERE i.human_request_id=r.id;

-- Outbound cards already sent cannot be unsent. Remove old references from
-- delivery records and cancel any not-yet-sent delivery containing only old IDs.
UPDATE manager_channel_deliveries d SET
 human_request_ids=ARRAY(SELECT x.request_id FROM unnest(d.human_request_ids) AS x(request_id) WHERE NOT EXISTS(SELECT FROM old_confirmations r WHERE r.id=x.request_id)),
 status=CASE WHEN d.status IN ('pending','leased') AND NOT EXISTS(
  SELECT FROM unnest(d.human_request_ids) AS x(request_id) WHERE NOT EXISTS(SELECT FROM old_confirmations r WHERE r.id=x.request_id)
 ) THEN 'cancelled' ELSE d.status END
WHERE d.kind='human_confirmation' AND EXISTS(SELECT FROM old_confirmations r WHERE r.id=ANY(d.human_request_ids));

DELETE FROM manager_human_dm_context d USING manager_human_notices n, old_confirmations r
WHERE n.request_id=r.id AND d.source_id=n.id;
DELETE FROM manager_human_notices n USING old_confirmations r WHERE n.request_id=r.id;
DELETE FROM manager_human_recovery_audit a USING old_confirmations r WHERE a.request_id=r.id;
DELETE FROM manager_human_requests h USING old_confirmations r WHERE h.id=r.id;

SELECT count(*) AS legacy_confirmations_remaining FROM manager_human_requests WHERE card_task_id IS NULL;
COMMIT;
\else
ROLLBACK;
\endif
