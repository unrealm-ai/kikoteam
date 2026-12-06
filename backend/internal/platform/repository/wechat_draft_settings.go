package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type WechatDraftSettingsStore struct{ DB *sql.DB }

func (s *WechatDraftSettingsStore) Current(ctx context.Context) (out service.WechatDraftSettings, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT version,egress_ip FROM platform_wechat_draft_settings WHERE singleton`).Scan(&out.Version, &out.EgressIP)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func (s *WechatDraftSettingsStore) Admin(ctx context.Context, actor string) (out service.WechatDraftSettings, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COALESCE(s.version,0),COALESCE(s.egress_ip,'')
 FROM platform_accounts a LEFT JOIN platform_wechat_draft_settings s ON s.singleton
 WHERE a.id=$1 AND a.is_platform_admin`, actor).Scan(&out.Version, &out.EgressIP)
	if errors.Is(err, sql.ErrNoRows) {
		err = service.Fail("platform_admin_required", 403, "需要平台管理员权限")
	}
	return
}

func (s *WechatDraftSettingsStore) Save(ctx context.Context, actor string, patch service.WechatDraftSettingsPatch) (out service.WechatDraftSettings, err error) {
	if patch.Version == nil || *patch.Version < 0 || patch.EgressIP == nil {
		return out, service.Fail("invalid_request", 400, "请提供当前版本及公众号出口 IP")
	}
	ip, err := service.NormalizeWechatEgressIP(*patch.EgressIP)
	if err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit owns success.
	if err = requireSettingsAdmin(ctx, tx, actor, true); err != nil {
		return out, err
	}
	var row *sql.Row
	if *patch.Version == 0 {
		row = tx.QueryRowContext(ctx, `INSERT INTO platform_wechat_draft_settings(version,egress_ip,updated_by)
   VALUES(1,$1,$2) ON CONFLICT DO NOTHING RETURNING version,egress_ip`, ip, actor)
	} else {
		row = tx.QueryRowContext(ctx, `UPDATE platform_wechat_draft_settings SET version=version+1,egress_ip=$1,
   updated_by=$2,updated_at=now() WHERE singleton AND version=$3 RETURNING version,egress_ip`, ip, actor, *patch.Version)
	}
	if err = row.Scan(&out.Version, &out.EgressIP); errors.Is(err, sql.ErrNoRows) {
		return out, service.Fail("wechat_settings_version_conflict", 409, "公众号出口 IP 已更新，请刷新后重试")
	}
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
