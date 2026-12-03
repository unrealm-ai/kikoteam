package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type LandingPageSettingsStore struct{ DB *sql.DB }

func (s *LandingPageSettingsStore) ReadAdmin(ctx context.Context, actor string) (service.LandingPageSettings, error) {
	var out service.LandingPageSettings
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(settings.version,0),COALESCE(settings.enabled,false),COALESCE(settings.serve_at_root,false),COALESCE(settings.path_suffix,''),COALESCE(settings.html,'')
 FROM platform_accounts a LEFT JOIN platform_landing_page_settings settings ON settings.singleton
 WHERE a.id=$1 AND a.is_platform_admin`, actor).Scan(&out.Version, &out.Enabled, &out.ServeAtRoot, &out.PathSuffix, &out.HTML)
	if errors.Is(err, sql.ErrNoRows) {
		return out, service.Fail("platform_admin_required", 403, "需要平台管理员权限")
	}
	return out, err
}

func (s *LandingPageSettingsStore) SaveAdmin(ctx context.Context, actor string, version int64, enabled bool, serveAtRoot *bool, pathSuffix, html string) (service.LandingPageSettings, error) {
	var out service.LandingPageSettings
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	if err = requireSettingsAdmin(ctx, tx, actor, true); err != nil {
		return out, err
	}
	var row *sql.Row
	if version == 0 {
		root := false
		if serveAtRoot != nil {
			root = *serveAtRoot
		}
		row = tx.QueryRowContext(ctx, `INSERT INTO platform_landing_page_settings(singleton,version,enabled,serve_at_root,path_suffix,html,updated_by)
 VALUES(true,1,$1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING version,enabled,serve_at_root,path_suffix,html`, enabled, root, pathSuffix, html, actor)
	} else {
		row = tx.QueryRowContext(ctx, `UPDATE platform_landing_page_settings
 SET version=version+1,enabled=$1,serve_at_root=COALESCE($2,serve_at_root),path_suffix=$3,html=$4,updated_by=$5,updated_at=now()
 WHERE singleton AND version=$6 RETURNING version,enabled,serve_at_root,path_suffix,html`, enabled, serveAtRoot, pathSuffix, html, actor, version)
	}
	err = row.Scan(&out.Version, &out.Enabled, &out.ServeAtRoot, &out.PathSuffix, &out.HTML)
	if errors.Is(err, sql.ErrNoRows) {
		return out, service.Fail("landing_page_settings_version_conflict", 409, "落地页设置已更新，请刷新后重试")
	}
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *LandingPageSettingsStore) ResolvePublic(ctx context.Context, pathSuffix string) (service.PublicLandingPage, bool, error) {
	var out service.PublicLandingPage
	err := s.DB.QueryRowContext(ctx, `SELECT version,path_suffix,html,updated_at
 FROM platform_landing_page_settings
 WHERE singleton AND enabled AND path_suffix=$1`, pathSuffix).Scan(&out.Version, &out.PathSuffix, &out.HTML, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return service.PublicLandingPage{}, false, nil
	}
	if err != nil {
		return service.PublicLandingPage{}, false, err
	}
	return out, true, nil
}

func (s *LandingPageSettingsStore) ResolveRoot(ctx context.Context) (service.PublicLandingPage, bool, error) {
	var out service.PublicLandingPage
	err := s.DB.QueryRowContext(ctx, `SELECT version,path_suffix,html,updated_at
 FROM platform_landing_page_settings
 WHERE singleton AND enabled AND serve_at_root`).Scan(&out.Version, &out.PathSuffix, &out.HTML, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return service.PublicLandingPage{}, false, nil
	}
	if err != nil {
		return service.PublicLandingPage{}, false, err
	}
	return out, true, nil
}
