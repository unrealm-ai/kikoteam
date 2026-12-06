package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func (t *pluginTx) ListWechatAccounts(ctx context.Context, agent string) (result []service.WechatAccount, err error) {
	rows, e := t.model.tx.QueryContext(ctx, `SELECT id,app_id,name FROM platform_wechat_employee_accounts WHERE workspace_id=$1 AND agent_id=$2 ORDER BY name,id`, t.model.workspace, agent)
	if e != nil {
		return nil, e
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out := []service.WechatAccount{}
	for rows.Next() {
		var a service.WechatAccount
		if e = rows.Scan(&a.ID, &a.AppID, &a.Name); e != nil {
			return nil, e
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (t *pluginTx) WechatAccount(ctx context.Context, agent, id string) (service.WechatAccount, error) {
	var a service.WechatAccount
	err := t.model.tx.QueryRowContext(ctx, `SELECT id,app_id,name,plugin_version_id,credential FROM platform_wechat_employee_accounts WHERE workspace_id=$1 AND agent_id=$2 AND id=$3`, t.model.workspace, agent, id).Scan(&a.ID, &a.AppID, &a.Name, &a.VersionID, &a.Credential)
	return a, workspaceDBError(err)
}

func (t *pluginTx) SaveWechatAccount(ctx context.Context, agent string, a service.WechatAccount) error {
	var id string
	err := t.model.tx.QueryRowContext(ctx, `INSERT INTO platform_wechat_employee_accounts(id,workspace_id,agent_id,app_id,name,plugin_version_id,credential) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (workspace_id,agent_id,app_id) DO NOTHING RETURNING id`, a.ID, t.model.workspace, agent, a.AppID, a.Name, a.VersionID, a.Credential).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.Fail("wechat_account_exists", 409, "此 AppID 已配置，请从已有公众号中选择")
	}
	return err
}

func (t *pluginTx) RenameWechatAccount(ctx context.Context, agent, id, name string) (service.WechatAccount, error) {
	var out service.WechatAccount
	err := t.model.tx.QueryRowContext(ctx, `UPDATE platform_wechat_employee_accounts SET name=$4 WHERE workspace_id=$1 AND agent_id=$2 AND id=$3 RETURNING id,app_id,name`, t.model.workspace, agent, id, name).Scan(&out.ID, &out.AppID, &out.Name)
	return out, workspaceDBError(err)
}

func (t *packageTx) loadWechatBindings(ctx context.Context, p *service.CapabilityPackage) (err error) {
	if p.AgentID == "" {
		return nil
	}
	rows, e := t.model.tx.QueryContext(ctx, `SELECT binding_id FROM platform_wechat_package_bindings WHERE workspace_id=$1 AND agent_id=$2 AND package_id=$3 ORDER BY binding_id`, t.model.workspace, p.AgentID, p.ID)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return e
		}
		p.WechatBindingIDs = append(p.WechatBindingIDs, id)
	}
	return rows.Err()
}

func (t *packageTx) saveWechatBindings(ctx context.Context, p service.CapabilityPackage) error {
	if p.AgentID == "" {
		return nil
	}
	if _, err := t.model.tx.ExecContext(ctx, `DELETE FROM platform_wechat_package_bindings WHERE workspace_id=$1 AND agent_id=$2 AND package_id=$3`, t.model.workspace, p.AgentID, p.ID); err != nil {
		return err
	}
	for _, id := range p.WechatBindingIDs {
		var bound string
		err := t.model.tx.QueryRowContext(ctx, `INSERT INTO platform_wechat_package_bindings(workspace_id,agent_id,package_id,binding_id) SELECT $1,$2,$3,id FROM platform_wechat_employee_accounts WHERE workspace_id=$1 AND agent_id=$2 AND id=$4 RETURNING binding_id`, t.model.workspace, p.AgentID, p.ID, id).Scan(&bound)
		if errors.Is(err, sql.ErrNoRows) {
			return service.Fail("wechat_binding_invalid", 409, "所选公众号不属于当前员工")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *pluginTx) ImportWechatAccount(ctx context.Context, agent string, a service.WechatAccount) (service.WechatAccount, error) {
	var out service.WechatAccount
	err := t.model.tx.QueryRowContext(ctx, `INSERT INTO platform_wechat_employee_accounts(id,workspace_id,agent_id,app_id,name,plugin_version_id,credential) VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (workspace_id,agent_id,app_id) DO UPDATE SET app_id=excluded.app_id RETURNING id,app_id,name`, a.ID, t.model.workspace, agent, a.AppID, a.Name, a.VersionID, a.Credential).Scan(&out.ID, &out.AppID, &out.Name)
	return out, err
}

func (t *pluginTx) UpdateWechatNameIfCurrent(ctx context.Context, agent, id, before, name string) (service.WechatAccount, error) {
	var out service.WechatAccount
	err := t.model.tx.QueryRowContext(ctx, `UPDATE platform_wechat_employee_accounts SET name=$5 WHERE workspace_id=$1 AND agent_id=$2 AND id=$3 AND name=$4 RETURNING id,app_id,name`, t.model.workspace, agent, id, before, name).Scan(&out.ID, &out.AppID, &out.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return out, service.Fail("wechat_name_changed", 409, "账号名称已变化，请刷新后重试")
	}
	return out, err
}
