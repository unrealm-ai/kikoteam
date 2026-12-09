package repository

import (
	"context"
	"database/sql"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type DeveloperModeStore struct{ DB *sql.DB }

const developerModeRow = `SELECT version,enabled FROM platform_developer_mode_settings WHERE singleton`

func (s *DeveloperModeStore) ReadAdmin(ctx context.Context, actor string) (out service.DeveloperModeSettings, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback() //nolint:errcheck // Read transaction.
	if err = requireSettingsAdmin(ctx, tx, actor, false); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, developerModeRow).Scan(&out.Version, &out.Enabled); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *DeveloperModeStore) SaveAdmin(ctx context.Context, actor string, version int64, enabled bool) (out service.DeveloperModeSettings, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit owns successful completion.
	if err = requireSettingsAdmin(ctx, tx, actor, true); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, developerModeRow+` FOR UPDATE`).Scan(&out.Version, &out.Enabled); err != nil {
		return out, err
	}
	if out.Version != version {
		return out, service.Fail("developer_mode_version_conflict", 409, "开发者模式已更新，请刷新后重试")
	}
	if out.Enabled != enabled {
		err = tx.QueryRowContext(ctx, `UPDATE platform_developer_mode_settings
 SET enabled=$1,version=version+1,updated_by=$2,updated_at=clock_timestamp()
 WHERE singleton RETURNING version,enabled`, enabled, actor).Scan(&out.Version, &out.Enabled)
		if err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

func (t *modelTx) DeveloperModeEnabled(ctx context.Context, lock bool) (enabled bool, err error) {
	query := `SELECT enabled FROM platform_developer_mode_settings WHERE singleton`
	if lock {
		query += ` FOR SHARE`
	}
	err = t.tx.QueryRowContext(ctx, query).Scan(&enabled)
	return enabled, err
}
