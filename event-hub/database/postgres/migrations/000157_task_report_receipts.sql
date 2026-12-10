-- +goose Up
-- Plans can be explicitly reauthorized with a new business instruction
-- without changing the immutable source message used for the return route.
ALTER TABLE manager_chat_schedules ADD COLUMN authorization_input_id uuid REFERENCES manager_inputs(id);

ALTER TABLE manager_task_reports
 ADD COLUMN origin_chat_input_id uuid REFERENCES manager_inputs(id),
 DROP CONSTRAINT manager_task_reports_status_check,
 ADD CONSTRAINT manager_task_reports_status_check CHECK (status IN ('received','admitted','suppressed'));
CREATE INDEX manager_task_reports_received ON manager_task_reports(created_at,id) WHERE status='received';

-- NULL means this report predates recorded chat admission. A pinned
-- destination cannot fall back to a newly allowed or different recipient.
-- +goose StatementBegin
CREATE FUNCTION manager_task_report_origin_live(report_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN origin.chat_admission_snapshot IS NULL THEN NULL ELSE
 manager_admitted_chat_input_live(origin.id) AND origin.session_id=r.target_session_id
  AND origin.workspace_id=r.workspace_id AND dst.mode='chat'
  AND dst.workspace_id=r.workspace_id AND dst.conversation_id=k.conversation_id
  AND src.session_id=execution.id AND src.workspace_id=r.workspace_id AND execution.mode='task'
  AND k.workspace_id=r.workspace_id AND k.source_chat_input_id=origin.id AND k.source_chat_session_id=dst.id
 END
 FROM manager_task_reports r JOIN manager_sessions dst ON dst.id=r.target_session_id
 LEFT JOIN manager_inputs origin ON origin.id=r.origin_chat_input_id
 JOIN manager_inputs src ON src.id=r.source_input_id
 JOIN manager_sessions execution ON execution.id=src.session_id
 JOIN manager_tasks k ON k.id=execution.task_id
 WHERE r.id=$1;
$$;
-- +goose StatementEnd

-- Once a receipt has safely admitted a report in the original main chat,
-- later stages verify that same destination. They do not re-admit the task.
-- +goose StatementBegin
CREATE FUNCTION manager_admitted_task_report_live(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN origin.chat_admission_snapshot IS NULL THEN NULL ELSE
 COALESCE(manager_task_report_origin_live(r.id),false)
  AND r.status='admitted' AND r.target_input_id=i.id AND r.target_session_id=i.session_id AND r.workspace_id=i.workspace_id
  AND i.status NOT IN ('canceled','rejected')
  AND i.submitted_by IS NOT DISTINCT FROM origin.submitted_by
  AND i.channel_principal_id IS NOT DISTINCT FROM origin.channel_principal_id
  AND i.channel_generation IS NOT DISTINCT FROM origin.channel_generation
  AND i.web_group_member_epoch IS NOT DISTINCT FROM origin.web_group_member_epoch
 END
 FROM manager_inputs i JOIN manager_task_reports r ON r.id=i.report_id
 LEFT JOIN manager_inputs origin ON origin.id=r.origin_chat_input_id
 WHERE i.id=$1 AND i.source_kind='task_report';
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM manager_task_reports WHERE status='received' OR origin_chat_input_id IS NOT NULL)
  OR EXISTS(SELECT 1 FROM manager_chat_schedules WHERE authorization_input_id IS NOT NULL
    AND authorization_input_id IS DISTINCT FROM source_input_id) THEN
  RAISE EXCEPTION 'preserve accepted report and schedule authorization; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE manager_chat_schedules DROP COLUMN authorization_input_id;
DROP FUNCTION manager_admitted_task_report_live(uuid);
DROP FUNCTION manager_task_report_origin_live(uuid);
DROP INDEX manager_task_reports_received;
ALTER TABLE manager_task_reports
 DROP CONSTRAINT manager_task_reports_status_check,
 ADD CONSTRAINT manager_task_reports_status_check CHECK (status IN ('admitted','suppressed')),
 DROP COLUMN origin_chat_input_id;
