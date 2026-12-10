package service

import "context"

type DeveloperModeSettings struct {
	Version int64 `json:"version"`
	Enabled bool  `json:"enabled"`
}

type DeveloperModePatch struct {
	ExpectedVersion *int64 `json:"expected_version"`
	Enabled         *bool  `json:"enabled"`
}

type DeveloperModeRepository interface {
	ReadAdmin(context.Context, string) (DeveloperModeSettings, error)
	SaveAdmin(context.Context, string, int64, bool) (DeveloperModeSettings, error)
}

type DeveloperModeService struct{ Store DeveloperModeRepository }

func (s *DeveloperModeService) Get(ctx context.Context, actor string) (DeveloperModeSettings, error) {
	return s.Store.ReadAdmin(ctx, actor)
}

func (s *DeveloperModeService) Save(ctx context.Context, actor string, patch DeveloperModePatch) (DeveloperModeSettings, error) {
	if patch.ExpectedVersion == nil || *patch.ExpectedVersion < 0 || patch.Enabled == nil {
		return DeveloperModeSettings{}, Fail("invalid_developer_mode_settings", 400, "缺少开发者模式开关或有效版本")
	}
	return s.Store.SaveAdmin(ctx, actor, *patch.ExpectedVersion, *patch.Enabled)
}

func requireModelDeveloperMode(ctx context.Context, t ModelTx, protocol string) error {
	if protocol != LocalCodexProtocol {
		return nil
	}
	enabled, err := t.DeveloperModeEnabled(ctx, true)
	if err != nil {
		return err
	}
	if !enabled {
		return LocalCodexDeveloperModeDisabled()
	}
	return nil
}

func LocalCodexDeveloperModeDisabled() error {
	return Fail("local_codex_developer_mode_disabled", 403, "平台未开启开发者模式，不能使用本地 Codex")
}
