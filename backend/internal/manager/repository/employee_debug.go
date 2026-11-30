package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (s *Store) CreateEmployeeDebug(ctx context.Context, w, actor, employee string, q service.EmployeeDebugInput) (service.EmployeeDebugTask, error) {
	var out service.EmployeeDebugTask
	err := retrySessionTransaction(ctx, func() error {
		v, e := s.createEmployeeDebug(ctx, w, actor, employee, q)
		out = v
		return e
	})
	return out, err
}

func (s *Store) createEmployeeDebug(ctx context.Context, w, actor, employee string, q service.EmployeeDebugInput) (service.EmployeeDebugTask, error) {
	out := service.EmployeeDebugTask{ID: service.NewID(), SessionID: service.NewID(), Actor: actor, PackageIDs: q.PackageIDs, Status: "queued", CreatedAt: time.Now().UTC()}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Best effort after commit or failure.
	if err = lockTaskSpaceMember(ctx, tx, w, actor); err != nil {
		return out, err
	}
	space := service.NewID()
	t := &sessionTx{ctx: platform.WithTaskSpaceExecution(ctx, platform.TaskSpaceExecution{TaskSpaceID: space}), tx: tx, store: s,
		target: service.Target{Workspace: w, Actor: actor, AgentID: employee, TaskSpaceID: space},
		state:  service.SessionState{AgentID: employee, TaskSpaceID: &space, OwnerLifecycle: "active"}}
	if err = tx.QueryRowContext(ctx, `SELECT a.enabled,a.admission_epoch,u.name FROM platform_agents a JOIN platform_accounts u ON u.id=$3 WHERE a.workspace_id=$1 AND a.id=$2 AND platform_can_manage_agent($1,a.id,u.id) FOR SHARE OF a`, w, employee, actor).Scan(&t.state.AgentEnabled, &t.state.AdmissionEpoch, &out.ActorName); err != nil {
		return out, visibleError(err)
	}
	if !t.state.AgentEnabled {
		return out, service.Fail("agent_disabled", 409, "员工已停用")
	}
	if err = insertDebugSpace(ctx, tx, w, actor, employee, space, q.PackageIDs); err != nil {
		return out, err
	}
	if err = t.insertDebugTask(out, q.Instruction); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func insertDebugSpace(ctx context.Context, tx *sql.Tx, w, actor, employee, space string, packs []string) error {
	raw, err := json.Marshal(packs)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_spaces(id,workspace_id,created_by,debug_package_ids)
 VALUES($1,$2,$3,ARRAY(SELECT v::uuid FROM jsonb_array_elements_text($4::jsonb) v))`, space, w, actor, raw); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_task_space_agents(task_space_id,workspace_id,agent_id) VALUES($1,$2,$3)`, space, w, employee)
	return err
}

func (t *sessionTx) insertDebugTask(out service.EmployeeDebugTask, instruction string) error {
	cfg, err := t.Configuration("task")
	if err != nil {
		return err
	}
	title := "员工调试"
	v := service.Session{ID: out.SessionID, WorkspaceID: t.target.Workspace, AgentID: t.state.AgentID, TaskSpaceID: t.state.TaskSpaceID, CreatedBy: out.Actor,
		TaskID: &out.ID, Mode: "task", Title: &title, Lifecycle: "active", Revision: 1, Configuration: cfg, CreatedAt: out.CreatedAt}
	if err = t.InsertTask(out.ID, nil); err != nil {
		return err
	}
	if err = t.InsertSession(v); err != nil {
		return err
	}
	i, err := t.InsertInput(service.Input{ID: service.NewID(), SessionID: v.ID, SubmittedBy: out.Actor, Text: instruction, DeliveryMode: "queue", SourceKind: "user", Status: "queued", CreatedAt: out.CreatedAt})
	if err != nil {
		return err
	}
	if err = t.SetInitialInput(i.ID); err != nil {
		return err
	}
	if err = t.Event("user.message", &i.ID, nil, service.InputFields(i)); err != nil {
		return err
	}
	if err = t.Event("input.updated", &i.ID, nil, service.InputFields(i)); err != nil {
		return err
	}
	return t.SnapshotEvent()
}

func (s *Store) EmployeeDebugTasks(ctx context.Context, w, actor, employee string, before time.Time, id string, limit int) ([]service.EmployeeDebugTask, error) {
	var allowed bool
	if err := s.DB.QueryRowContext(ctx, `SELECT platform_can_manage_agent($1,$2,$3)`, w, employee, actor).Scan(&allowed); err != nil {
		return nil, err
	}
	if !allowed {
		return nil, service.Fail("resource_not_found", 404, "员工不存在或不可管理")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT k.id,s.id,p.created_by,u.name,to_jsonb(p.debug_package_ids),
 CASE WHEN s.stop_revision>s.applied_stop_revision THEN 'stopping'
 WHEN EXISTS (SELECT FROM manager_human_requests h WHERE h.session_id=s.id AND h.state IN ('preparing','pending','blocked')) THEN 'awaiting_confirmation'
 WHEN i.status IN ('queued','started','rejected','canceled') THEN i.status
 ELSE COALESCE(t.status,i.status,'pending') END,k.created_at
 FROM manager_task_spaces p JOIN manager_sessions s ON s.task_space_id=p.id JOIN manager_tasks k ON k.id=s.task_id
 JOIN platform_accounts u ON u.id=p.created_by
 LEFT JOIN LATERAL (SELECT status,turn_id FROM manager_inputs i WHERE i.session_id=s.id ORDER BY seq DESC LIMIT 1) i ON true
 LEFT JOIN manager_turns t ON t.id=i.turn_id
 WHERE p.workspace_id=$1 AND p.debug_package_ids IS NOT NULL AND s.agent_id=$2 AND platform_can_manage_agent($1,s.agent_id,$3)
 AND ($4='' OR (k.created_at,k.id)<($5,NULLIF($4,'')::uuid)) ORDER BY k.created_at DESC,k.id DESC LIMIT $6`, w, employee, actor, id, before, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration errors are returned below.
	out := []service.EmployeeDebugTask{}
	for rows.Next() {
		var v service.EmployeeDebugTask
		var raw []byte
		if err = rows.Scan(&v.ID, &v.SessionID, &v.Actor, &v.ActorName, &raw, &v.Status, &v.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v.PackageIDs); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Check the persisted selection again at every run, even when reopening a Turn
// that already has a pinned capability snapshot.
func ensureDebugPackages(ctx context.Context, tx *sql.Tx, w, employee, space string) error {
	var unavailable bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_task_spaces sp
 CROSS JOIN LATERAL unnest(sp.debug_package_ids) selected(id)
 WHERE sp.id=$1 AND sp.workspace_id=$2 AND NOT EXISTS (SELECT FROM platform_capability_packages p
 WHERE p.id=selected.id AND p.workspace_id=$2 AND p.agent_id=$3 AND p.enabled))`, space, w, employee).Scan(&unavailable)
	if err != nil {
		return err
	}
	if unavailable {
		return service.Fail("debug_packages_changed", 409, "所选能力包已停用、移除或不属于此员工")
	}
	return nil
}
