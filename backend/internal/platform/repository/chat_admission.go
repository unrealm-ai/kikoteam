package repository

import (
	"context"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (t *modelTx) AuthorizeAdmittedChatRuntime(ctx context.Context, input, actor, employee string) error {
	var ok bool
	err := t.tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 JOIN manager_turns turn ON turn.id=s.active_turn_id
 WHERE i.id=$1 AND i.workspace_id=$2 AND COALESCE(i.submitted_by,i.channel_principal_id)::text=$3
 AND ($4='' OR s.agent_id::text=$4)
 AND manager_admitted_chat_input_live(manager_admitted_chat_source(i.id))
 AND manager_runtime_input_actor_allowed(i.id)
 AND i.status='started' AND s.stop_revision=s.applied_stop_revision AND turn.input_id=i.id
 AND turn.status='running' AND turn.assignment_id=s.assignment_id AND turn.generation=s.generation)`,
		input, t.workspace, actor, employee).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return service.Fail("capability_forbidden", 403, "当前执行窗口或已受理的消息无效")
	}
	return nil
}
func (t *pluginTx) AuthorizeAdmittedChatRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedChatRuntime(ctx, input, actor, employee)
}
func (t *skillTx) AuthorizeAdmittedChatRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedChatRuntime(ctx, input, actor, employee)
}
func (t *packageTx) AuthorizeAdmittedChatRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedChatRuntime(ctx, input, actor, employee)
}

func (t *modelTx) AuthorizeAdmittedTaskRuntime(ctx context.Context, input, actor, employee string) error {
	var ok bool
	err := t.tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN platform_agents a ON a.id=s.agent_id
 JOIN manager_turns turn ON turn.id=s.active_turn_id
 WHERE i.id=$1 AND i.workspace_id=$2 AND COALESCE(i.submitted_by::text,i.channel_principal_id::text,'')=$3
 AND ($4='' OR s.agent_id::text=$4) AND s.mode='task' AND s.lifecycle='active' AND s.card_released_at IS NULL
 AND s.task_execution_epoch IS NOT NULL AND jsonb_typeof(s.configuration->'capabilities')='object'
 AND manager_execution_epoch_matches(i.id,a.admission_epoch) AND manager_runtime_input_actor_allowed(i.id)
 AND i.status='started' AND s.stop_revision=s.applied_stop_revision AND turn.input_id=i.id
 AND turn.status='running' AND turn.assignment_id=s.assignment_id AND turn.generation=s.generation)`,
		input, t.workspace, actor, employee).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return service.Fail("capability_forbidden", 403, "当前执行窗口或任务授权已失效")
	}
	return nil
}

func (t *pluginTx) AuthorizeAdmittedTaskRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedTaskRuntime(ctx, input, actor, employee)
}

func (t *skillTx) AuthorizeAdmittedTaskRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedTaskRuntime(ctx, input, actor, employee)
}

func (t *packageTx) AuthorizeAdmittedTaskRuntime(ctx context.Context, input, actor, employee string) error {
	return t.model.AuthorizeAdmittedTaskRuntime(ctx, input, actor, employee)
}
