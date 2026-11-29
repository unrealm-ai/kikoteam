package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type XiaohongshuBindingStore struct{ DB *sql.DB }

func (s *XiaohongshuBindingStore) authorized(ctx context.Context, w, agent, actor string, write bool, fn func(*sql.Tx) error) error {
	if !service.ValidWorkspaceSubject(w) || !service.ValidWorkspaceSubject(agent) {
		return service.Fail("workspace_forbidden", 403, "没有此员工的管理权限")
	}
	return (&ModelStore{DB: s.DB}).WithWorkspace(ctx, w, func(t service.ModelTx) error {
		tx := t.(*modelTx).tx
		auth := AuthorizeEmployeeManagement
		if write {
			auth = LockEmployeeManagement
		}
		if err := auth(ctx, tx, w, agent, actor); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s *XiaohongshuBindingStore) List(ctx context.Context, w, agent, actor string) ([]service.XiaohongshuBinding, error) {
	out := []service.XiaohongshuBinding{}
	err := s.authorized(ctx, w, agent, actor, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,account_id,account_name FROM platform_xiaohongshu_employee_bindings WHERE workspace_id=$1 AND agent_id=$2 ORDER BY bound_at,id`, w, agent)
		if err != nil {
			return err
		}
		defer rows.Close() //nolint:errcheck // Rows.Err reports iteration errors.
		for rows.Next() {
			var b service.XiaohongshuBinding
			if err := rows.Scan(&b.ID, &b.AccountID, &b.AccountName); err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

func (s *XiaohongshuBindingStore) BeginScan(ctx context.Context, w, agent, actor, id string) error {
	return s.authorized(ctx, w, agent, actor, true, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM platform_xiaohongshu_scan_drafts WHERE workspace_id=$1 AND agent_id=$2 AND expires_at>now()`, w, agent).Scan(&count); err != nil {
			return err
		}
		if count >= 3 {
			return service.Fail("xhs_scan_limit", 429, "有多次扫码正在进行，请完成或稍后重试")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO platform_xiaohongshu_scan_drafts(id,workspace_id,agent_id,actor_id,expires_at) VALUES($1,$2,$3,$4,now()+interval '6 minutes')`, id, w, agent, actor)
		return err
	})
}

func (s *XiaohongshuBindingStore) CheckScan(ctx context.Context, w, agent, actor, id string) error {
	if !service.ValidWorkspaceSubject(id) {
		return service.Fail("xhs_scan_invalid", 400, "扫码已失效，请重新扫码")
	}
	return s.authorized(ctx, w, agent, actor, false, func(tx *sql.Tx) error {
		var found string
		err := tx.QueryRowContext(ctx, `SELECT id FROM platform_xiaohongshu_scan_drafts WHERE id=$1 AND workspace_id=$2 AND agent_id=$3 AND actor_id=$4 AND expires_at>now()`, id, w, agent, actor).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return service.Fail("xhs_scan_invalid", 409, "扫码已失效，请重新扫码")
		}
		return err
	})
}

func (t *packageTx) loadXiaohongshuBindings(ctx context.Context, pkg *service.CapabilityPackage) error {
	if pkg.AgentID == "" {
		return nil
	}
	rows, err := t.model.tx.QueryContext(ctx, `SELECT binding_id FROM platform_xiaohongshu_package_bindings WHERE workspace_id=$1 AND agent_id=$2 AND package_id=$3 ORDER BY binding_id`, t.model.workspace, pkg.AgentID, pkg.ID)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // Rows.Err reports iteration errors.
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		pkg.XiaohongshuBindingIDs = append(pkg.XiaohongshuBindingIDs, id)
	}
	return rows.Err()
}

func (t *packageTx) persistXiaohongshuBinding(ctx context.Context, pkg service.CapabilityPackage) error {
	v, ok := service.XiaohongshuPackageBindingFrom(ctx)
	if !ok {
		return nil
	}
	if pkg.AgentID != v.Employee || v.Workspace != t.model.workspace || pkg.AssistantToolSet != "" {
		return service.Fail("xhs_plugin_not_selected", 409, "此能力包不能选择小红书账号")
	}
	if err := LockEmployeeManagement(ctx, t.model.tx, v.Workspace, v.Employee, v.Actor); err != nil {
		return err
	}
	ids := append([]string(nil), v.Existing...)
	for _, b := range v.New {
		var scanned string
		err := t.model.tx.QueryRowContext(ctx, `DELETE FROM platform_xiaohongshu_scan_drafts WHERE id=$1 AND workspace_id=$2 AND agent_id=$3 AND actor_id=$4 AND expires_at>now() RETURNING id`, b.ID, v.Workspace, v.Employee, v.Actor).Scan(&scanned)
		if errors.Is(err, sql.ErrNoRows) {
			return service.Fail("xhs_scan_invalid", 409, "扫码已失效，请重新扫码")
		}
		if err != nil {
			return err
		}
		err = t.model.tx.QueryRowContext(ctx, `INSERT INTO platform_xiaohongshu_employee_bindings(id,workspace_id,agent_id,account_id,account_name,bound_by)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT (workspace_id,agent_id,account_id) DO NOTHING RETURNING id`,
			b.ID, v.Workspace, v.Employee, b.AccountID, b.AccountName, v.Actor).Scan(&scanned)
		if errors.Is(err, sql.ErrNoRows) {
			return service.Fail("xhs_account_exists", 409, "此账号已绑定，请从已有账号选择")
		}
		if err != nil {
			return err
		}
		ids = append(ids, scanned)
	}
	if _, err := t.model.tx.ExecContext(ctx, `DELETE FROM platform_xiaohongshu_package_bindings WHERE workspace_id=$1 AND agent_id=$2 AND package_id=$3`, v.Workspace, v.Employee, pkg.ID); err != nil {
		return err
	}
	for _, id := range ids {
		res, err := t.model.tx.ExecContext(ctx, `INSERT INTO platform_xiaohongshu_package_bindings(workspace_id,agent_id,package_id,binding_id)
			SELECT $1,$2,$3,id FROM platform_xiaohongshu_employee_bindings WHERE workspace_id=$1 AND agent_id=$2 AND id=$4`, v.Workspace, v.Employee, pkg.ID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return service.Fail("xhs_selection_invalid", 409, "所选小红书账号已不可用")
		}
	}
	return nil
}

// RuntimeAccounts must receive package references from RuntimeService.Effective,
// never from the model. Keep the immutable container key separate from the
// internal Xiaohongshu user ID that the tools display.
func (s *XiaohongshuBindingStore) RuntimeAccounts(ctx context.Context, workspace, employee string, ids []string) ([]service.XiaohongshuBinding, error) {
	out := []service.XiaohongshuBinding{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,account_id,account_name
		FROM platform_xiaohongshu_employee_bindings
		WHERE workspace_id=$1 AND agent_id=$2 AND id=ANY($3::uuid[])
		ORDER BY account_name,account_id`, workspace, employee, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Rows.Err reports iteration errors.
	for rows.Next() {
		var row service.XiaohongshuBinding
		if err := rows.Scan(&row.ID, &row.AccountID, &row.AccountName); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
