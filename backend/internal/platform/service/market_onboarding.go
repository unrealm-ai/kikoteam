package service

import (
	"context"
	"time"
)

type MarketOnboardingCollapseResult struct {
	Collapsed    bool  `json:"collapsed"`
	ResetVersion int64 `json:"reset_version"`
}

type MarketOnboardingSettings struct {
	ResetVersion int64      `json:"reset_version"`
	ResetAt      *time.Time `json:"reset_at"`
}

type MarketOnboardingResetRequest struct {
	ExpectedVersion *int64 `json:"expected_version"`
}

type MarketOnboardingSettingsRepository interface {
	CollapseAccount(context.Context, string) (MarketOnboardingCollapseResult, error)
	ReadAdmin(context.Context, string) (MarketOnboardingSettings, error)
	ResetAdmin(context.Context, string, int64) (MarketOnboardingSettings, error)
}

type MarketOnboardingSettingsService struct {
	Store MarketOnboardingSettingsRepository
}

func (s *MarketOnboardingSettingsService) Collapse(ctx context.Context, actor string) (MarketOnboardingCollapseResult, error) {
	return s.Store.CollapseAccount(ctx, actor)
}

func (s *MarketOnboardingSettingsService) Get(ctx context.Context, actor string) (MarketOnboardingSettings, error) {
	return s.Store.ReadAdmin(ctx, actor)
}

func (s *MarketOnboardingSettingsService) Reset(ctx context.Context, actor string, req MarketOnboardingResetRequest) (MarketOnboardingSettings, error) {
	if req.ExpectedVersion == nil || *req.ExpectedVersion < 0 {
		return MarketOnboardingSettings{}, Fail("invalid_market_onboarding_version", 400, "缺少有效的当前版本号")
	}
	return s.Store.ResetAdmin(ctx, actor, *req.ExpectedVersion)
}
