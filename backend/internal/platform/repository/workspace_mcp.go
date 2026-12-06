package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type WorkspaceMCPStore struct{ DB *sql.DB }

func (s *WorkspaceMCPStore) AuthenticateLink(ctx context.Context, hash []byte) (service.WorkspaceMCPActor, error) {
	var a service.WorkspaceMCPActor
	err := s.DB.QueryRowContext(ctx, `UPDATE platform_workspace_mcp_links SET last_used_at=clock_timestamp() WHERE token_hash=$1 RETURNING workspace_id,actor_id,version`, hash).Scan(&a.Workspace, &a.ID, &a.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return a, service.Fail("invalid_mcp_link", 401, "MCP 链接无效")
	}
	return a, err
}
func readMCPLink(ctx context.Context, tx *sql.Tx, w string) (service.WorkspaceMCPLink, error) {
	var l service.WorkspaceMCPLink
	err := tx.QueryRowContext(ctx, `SELECT token_hash IS NOT NULL,version,COALESCE(token_hint,''),issued_at,last_used_at,token_cipher FROM platform_workspace_mcp_links WHERE workspace_id=$1`, w).Scan(&l.Enabled, &l.Version, &l.Hint, &l.IssuedAt, &l.LastUsedAt, &l.Cipher)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return l, err
}
func createMCPIdentity(ctx context.Context, tx *sql.Tx, w string) error {
	id := service.NewID()
	_, err := tx.ExecContext(ctx, `WITH actor AS (
 INSERT INTO platform_accounts(id,name,email,mcp_workspace_id) VALUES ($1,'工作区 MCP','mcp:'||$1::uuid::text,$2) RETURNING id,mcp_workspace_id
 ), member AS (
 INSERT INTO platform_members(workspace_id,user_id,role) SELECT mcp_workspace_id,id,'admin' FROM actor RETURNING workspace_id,user_id
 ) INSERT INTO platform_workspace_mcp_links(workspace_id,actor_id) SELECT workspace_id,user_id FROM member`, id, w)
	return err
}
func (s *WorkspaceMCPStore) Link(ctx context.Context, w, actor, action string, version int64, generate func(int64) (service.WorkspaceMCPWrite, error)) (service.WorkspaceMCPLink, error) {
	var l service.WorkspaceMCPLink
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback() //nolint:errcheck // Preserve the transaction result.
	var role string
	err = tx.QueryRowContext(ctx, `SELECT m.role FROM platform_workspaces w JOIN platform_members m ON m.workspace_id=w.id JOIN platform_accounts a ON a.id=m.user_id
  WHERE w.id=$1 AND m.user_id=$2 AND m.status='active' AND a.mcp_workspace_id IS NULL FOR UPDATE OF w FOR SHARE OF m`, w, actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return l, service.Fail("not_found", 404, "工作区不存在")
	}
	if err != nil {
		return l, err
	}
	if role != "admin" && role != "owner" {
		return l, service.Fail("workspace_admin_required", 403, "仅所有者和管理员可管理 MCP 链接")
	}
	l, err = readMCPLink(ctx, tx, w)
	if err != nil || action == "status" {
		return l, err
	}
	if version != l.Version {
		return l, service.Fail("version_conflict", 409, "链接状态已更新，请刷新")
	}
	if action == "create" && l.Enabled || (action == "delete" || action == "reveal" || action == "rotate") && !l.Enabled {
		return l, service.Fail("link_state_conflict", 409, "链接状态已更新，请刷新")
	}
	switch action {
	case "create", "rotate":
		if l.Version == 0 {
			if err = createMCPIdentity(ctx, tx, w); err != nil {
				return l, err
			}
		}
		v, e := generate(l.Version + 1)
		if e != nil {
			return l, e
		}
		_, err = tx.ExecContext(ctx, `UPDATE platform_workspace_mcp_links SET version=version+1,token_hash=$2,token_cipher=$3,token_hint=$4,issued_at=now(),last_used_at=NULL WHERE workspace_id=$1`, w, v.Hash, v.Cipher, v.Hint)
	case "delete":
		_, err = tx.ExecContext(ctx, `UPDATE platform_workspace_mcp_links SET version=version+1,token_hash=NULL,token_cipher=NULL,token_hint=NULL,issued_at=NULL,last_used_at=NULL WHERE workspace_id=$1`, w)
	case "reveal":
	default:
		return l, service.Fail("invalid_argument", 400, "未知链接操作")
	}
	if err != nil {
		return l, err
	}
	l, err = readMCPLink(ctx, tx, w)
	if err != nil {
		return l, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO platform_workspace_mcp_events(workspace_id,actor_id,version,action) VALUES($1,$2,$3,$4)`, w, actor, l.Version, action); err != nil {
		return l, err
	}
	return l, tx.Commit()
}
