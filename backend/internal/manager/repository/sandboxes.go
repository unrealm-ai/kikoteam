package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// The membership predicate is shared by enumeration, reclaim and restart. A
// standalone task must never acquire its sibling task's runtime or sessions.
const sandboxMembers = `(s.conversation_id=b.conversation_id OR s.id=b.session_id)`
const sandboxUnsettled = `(s.engine_id IS NOT NULL OR s.active_turn_id IS NOT NULL OR COALESCE(s.background_process_count,1)<>0 OR s.block_reason IS NOT NULL OR s.stop_revision<>s.applied_stop_revision)`
const sandboxLifecycle = `CASE WHEN b.conversation_id IS NOT NULL THEN c.lifecycle WHEN p.lifecycle='active' AND owner.card_released_at IS NULL THEN owner.lifecycle ELSE 'archived' END`

var podmanResourceID = regexp.MustCompile("^[a-f0-9]{64}$")

func (s *Store) Sandboxes(ctx context.Context, engine, id string) ([]environment.Descriptor, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id,b.workspace_id,COALESCE(c.agent_id,owner.agent_id,legacy.agent_id),COALESCE(b.conversation_id::text,''),COALESCE(owner.task_space_id::text,legacy.task_space_id::text,''),COALESCE(owner.task_id::text,b.task_id::text,''),COALESCE(b.session_id::text,''),b.task_id IS NOT NULL,b.manager_engine_id,`+sandboxLifecycle+`,b.state,b.sandbox_mode,b.instance_generation,COALESCE(i.provider_instance_id,''),
 EXISTS(SELECT 1 FROM manager_environment_instances h WHERE h.environment_id=b.id AND h.provider_instance_id IS NOT NULL),
 (`+sandboxLifecycle+`)='archived' AND NOT EXISTS(SELECT 1 FROM manager_sessions s WHERE `+sandboxMembers+` AND `+sandboxUnsettled+`),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('chat',s.mode='chat','chat_turn_id',(SELECT t.id FROM manager_turns t JOIN manager_inputs i ON i.id=t.input_id WHERE t.id=s.active_turn_id AND t.status='running' AND t.assignment_id=s.assignment_id AND t.generation=s.generation AND s.stop_revision=s.applied_stop_revision AND `+cardChatExecutionInput+`),'session_id',s.id,'assignment_id',s.assignment_id,'generation',s.generation::text,'engine_id',s.engine_id,'lifecycle',s.lifecycle,'conversation_id',COALESCE(s.conversation_id::text,''),'task_space_id',COALESCE(s.task_space_id::text,''),'task_id',COALESCE(s.task_id::text,'')) ORDER BY s.created_at) FROM manager_sessions s WHERE `+sandboxMembers+`),'[]'::jsonb)
 FROM manager_conversation_sandboxes b
 LEFT JOIN manager_environment_instances i ON (i.environment_id,i.instance_generation)=(b.id,b.instance_generation)
 LEFT JOIN manager_conversations c ON c.id=b.conversation_id LEFT JOIN manager_sessions owner ON owner.id=b.session_id LEFT JOIN manager_tasks legacy ON legacy.id=b.task_id LEFT JOIN manager_task_spaces p ON p.id=owner.task_space_id
 WHERE b.manager_engine_id=$1 AND ($2::uuid IS NULL OR b.id=$2) ORDER BY b.created_at,b.id`, engine, nullID(id))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration failures are returned below.
	out := []environment.Descriptor{}
	for rows.Next() {
		var v environment.Descriptor
		var data []byte
		if err = rows.Scan(&v.ID, &v.WorkspaceID, &v.AgentID, &v.ConversationID, &v.TaskSpaceID, &v.TaskID, &v.SessionID, &v.LegacyTaskDirectory, &v.EngineID, &v.Lifecycle, &v.State, &v.Mode, &v.Generation, &v.ProviderID, &v.Restore, &v.ReclaimAllowed, &data); err != nil {
			return nil, err
		}
		v.LegacyID = v.ID
		if err = json.Unmarshal(data, &v.Sessions); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) SandboxState(ctx context.Context, engine, id, state string) error {
	return s.ReportEnvironment(ctx, id, environment.Report{EngineID: engine, State: state})
}

func environmentConflict() error {
	return service.Fail("sandbox_unresolved", 409, "环境代次、资源身份或收尾状态不匹配")
}

func (s *Store) ReportEnvironment(ctx context.Context, id string, in environment.Report) error {
	if in.State == "lost" {
		n, err := s.releaseLostPodman(ctx, `b.id=$1 AND b.manager_engine_id=$2 AND b.instance_generation=$3`, id, in.EngineID, in.Generation)
		if err == nil && n != 1 {
			return environmentConflict()
		}
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var owner, mode, state string
	var generation int64
	var unsettled bool
	err = tx.QueryRowContext(ctx, `SELECT b.manager_engine_id,b.sandbox_mode,b.instance_generation,b.state,
		EXISTS(SELECT 1 FROM manager_sessions s WHERE `+sandboxMembers+` AND `+sandboxUnsettled+`)
		FROM manager_conversation_sandboxes b WHERE b.id=$1 FOR UPDATE OF b`, id).Scan(&owner, &mode, &generation, &state, &unsettled)
	if errors.Is(err, sql.ErrNoRows) {
		return environmentConflict()
	}
	if err != nil {
		return err
	}
	if in.Generation == 0 && mode == "process" && in.EngineID == owner {
		in.Generation = generation
	}
	if in.Generation != generation {
		// Late exit evidence may settle its historical row, never the current environment.
		if in.State != "stopped" || in.Generation < 1 {
			return environmentConflict()
		}
		result, err := tx.ExecContext(ctx, `UPDATE manager_environment_instances SET state='stopped' WHERE environment_id=$1 AND instance_generation=$2 AND manager_engine_id=$3 AND provider_instance_id IS NOT DISTINCT FROM NULLIF($4,'')`, id, in.Generation, in.EngineID, in.ProviderID)
		if err = environmentUpdated(result, err); err != nil {
			return err
		}
		return tx.Commit()
	}
	if in.EngineID != owner || (in.State == "stopped" && unsettled) {
		return environmentConflict()
	}
	if (state == "stopped" && in.State != "stopped") || (mode == environment.Podman && (state == "unknown" || in.State == "unknown")) {
		return environmentConflict()
	}
	if mode == environment.Podman && in.ProviderID != "" && !podmanResourceID.MatchString(in.ProviderID) {
		return environmentConflict()
	}
	if mode == environment.Podman && (in.State == "ready" || in.State == "preparing") && in.ProviderID == "" {
		return environmentConflict()
	}
	if mode == "process" && in.ProviderID != "" {
		return environmentConflict()
	}
	if in.State == "preparing" && state == "ready" {
		in.State = state
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO manager_environment_instances
		(environment_id,instance_generation,manager_engine_id,sandbox_mode,provider_instance_id,state) VALUES($1,$2,$3,$4,NULLIF($5,''),$6)
		ON CONFLICT(environment_id,instance_generation) DO UPDATE SET provider_instance_id=COALESCE(manager_environment_instances.provider_instance_id,EXCLUDED.provider_instance_id),state=EXCLUDED.state
		WHERE manager_environment_instances.manager_engine_id=EXCLUDED.manager_engine_id AND
		(manager_environment_instances.provider_instance_id IS NULL OR manager_environment_instances.provider_instance_id=EXCLUDED.provider_instance_id)
		AND (EXCLUDED.sandbox_mode<>'podman' OR EXCLUDED.state<>'ready' OR manager_environment_instances.provider_instance_id=EXCLUDED.provider_instance_id)`, id, generation, owner, mode, in.ProviderID, in.State)
	if err = environmentUpdated(result, err); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_conversation_sandboxes SET state=$2 WHERE id=$1`, id, in.State); err != nil {
		return err
	}
	return tx.Commit()
}

func environmentUpdated(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return environmentConflict()
	}
	return err
}
