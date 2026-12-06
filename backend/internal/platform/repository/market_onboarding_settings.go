package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type MarketOnboardingSettingsStore struct {
	DB *sql.DB
}

// CollapseAccount marks the caller's market onboarding section collapsed at the
// current global reset version. Lock order matches ResetAdmin: platform_accounts
// before platform_market_onboarding_settings to avoid deadlocks when an admin
// collapses and resets concurrently.
func (s *MarketOnboardingSettingsStore) CollapseAccount(ctx context.Context, actor string) (service.MarketOnboardingCollapseResult, error) {
	var out service.MarketOnboardingCollapseResult
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM platform_accounts WHERE id=$1 FOR NO KEY UPDATE`, actor).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, service.Fail("unauthenticated", 401, "请先登录")
	}
	if err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT reset_version FROM platform_market_onboarding_settings WHERE singleton FOR SHARE`).Scan(&out.ResetVersion); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE platform_accounts SET market_onboarding_collapsed_version=$2 WHERE id=$1`, actor, out.ResetVersion); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Collapsed = true
	return out, nil
}

func (s *MarketOnboardingSettingsStore) ReadAdmin(ctx context.Context, actor string) (service.MarketOnboardingSettings, error) {
	var out service.MarketOnboardingSettings
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Read transaction.
	if err = requireSettingsAdmin(ctx, tx, actor, false); err != nil {
		return out, err
	}
	var resetAt sql.NullTime
	if err = tx.QueryRowContext(ctx, `SELECT reset_version, reset_at FROM platform_market_onboarding_settings WHERE singleton`).Scan(&out.ResetVersion, &resetAt); err != nil {
		return out, err
	}
	if resetAt.Valid {
		t := resetAt.Time.UTC()
		out.ResetAt = &t
	}
	return out, tx.Commit()
}

func (s *MarketOnboardingSettingsStore) ResetAdmin(ctx context.Context, actor string, expectedVersion int64) (service.MarketOnboardingSettings, error) {
	var out service.MarketOnboardingSettings
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit owns success.
	if err = requireSettingsAdmin(ctx, tx, actor, true); err != nil {
		return out, err
	}
	var currentVersion int64
	if err = tx.QueryRowContext(ctx, `SELECT reset_version FROM platform_market_onboarding_settings WHERE singleton FOR UPDATE`).Scan(&currentVersion); err != nil {
		return out, err
	}
	if currentVersion != expectedVersion {
		return out, service.Fail("market_onboarding_settings_version_conflict", 409, "首页体验引导状态已更新，请刷新后重试")
	}
	var resetAt sql.NullTime
	if err = tx.QueryRowContext(ctx, `UPDATE platform_market_onboarding_settings
 SET reset_version=reset_version+1, reset_at=clock_timestamp(), updated_by=$1
 WHERE singleton RETURNING reset_version, reset_at`, actor).Scan(&out.ResetVersion, &resetAt); err != nil {
		return out, err
	}
	if resetAt.Valid {
		t := resetAt.Time.UTC()
		out.ResetAt = &t
	}
	return out, tx.Commit()
}
