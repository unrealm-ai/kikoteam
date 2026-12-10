package service

import (
	"context"
	"strings"
)

type LocalCodexModel struct {
	ID        string          `json:"id"`
	IsDefault bool            `json:"is_default,omitempty"`
	Reasoning *CodexReasoning `json:"reasoning,omitempty"`
}

type LocalCodexCatalog interface {
	Models(context.Context) ([]LocalCodexModel, error)
	VerifyCatalog(context.Context, string) (*CodexReasoning, error)
}

type DiscoveredLocalCodexModel struct {
	ModelID            string `json:"model_id"`
	Name               string `json:"name,omitempty"`
	Description        string `json:"description,omitempty"`
	CodexDefaultEffort string `json:"codex_default_effort,omitempty"`
}

// DiscoverLocalCodex is scoped to model management, independent of the local
// installation's first-run account and consent workflow.
func (s *ModelService) DiscoverLocalCodex(ctx context.Context, workspace, actor string) ([]LocalCodexModel, error) {
	var allowed bool
	if err := s.Store.WithWorkspace(ctx, workspace, func(t ModelTx) error {
		if err := modelAuthorize(ctx, t, actor, true); err != nil {
			return err
		}
		var err error
		allowed, err = t.DeveloperModeEnabled(ctx, false)
		return err
	}); err != nil {
		return nil, err
	}
	catalog, ok := s.LocalCodex.(LocalCodexCatalog)
	if !ok || !allowed {
		return []LocalCodexModel{}, nil
	}
	if err := s.Store.AllowProbe(ctx, workspace, actor); err != nil {
		return nil, err
	}
	list, err := catalog.Models(ctx)
	if err != nil || len(list) == 0 {
		return []LocalCodexModel{}, nil
	}
	return list, nil
}

func (s *ModelService) SaveDiscoveredLocalCodex(ctx context.Context, workspace, actor string, req DiscoveredLocalCodexModel) (ModelProfile, error) {
	c := ModelConfig{Protocol: LocalCodexProtocol, Name: req.Name, Description: req.Description, ModelID: req.ModelID}
	if strings.TrimSpace(c.Name) == "" {
		c.Name = c.ModelID
	}
	receipt, err := s.test(ctx, workspace, actor, ModelTestRequest{ModelConfig: c}, true)
	if err != nil {
		return ModelProfile{}, err
	}
	if receipt.Receipt == "" {
		return ModelProfile{}, Fail("local_codex_catalog_unavailable", 422, receipt.Text.Issue)
	}
	return s.Save(ctx, workspace, actor, "", ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt, CodexDefaultEffort: req.CodexDefaultEffort})
}

func (s *ModelService) verifyLocalCodex(ctx context.Context, model string, catalogOnly bool) (*CodexReasoning, error) {
	if catalogOnly {
		catalog, ok := s.LocalCodex.(LocalCodexCatalog)
		if !ok {
			return nil, Fail("local_codex_unavailable", 503, "部署尚未配置本地 Codex 模型目录")
		}
		return catalog.VerifyCatalog(ctx, model)
	}
	return s.LocalCodex.Verify(ctx, model)
}
