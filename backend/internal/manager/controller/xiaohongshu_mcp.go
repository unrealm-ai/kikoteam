package controller

import (
	"context"
	"errors"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

type xiaohongshuAccountStore interface {
	RuntimeAccounts(context.Context, string, string, []string) ([]platform.XiaohongshuBinding, error)
}

type xiaohongshuPublicAccount struct {
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
}

var xiaohongshuPluginID = platform.CatalogID("plugin", platform.XiaohongshuPluginKey)

var (
	xiaohongshuListAccountsTool   = mustXiaohongshuTool("xhs_list_accounts")
	xiaohongshuProposeCommentTool = mustXiaohongshuTool("xhs_propose_comment")
	xiaohongshuSubmitCommentTool  = mustXiaohongshuTool("xhs_submit_comment")
	xiaohongshuProposeNoteTool    = mustXiaohongshuTool("xhs_propose_note")
	xiaohongshuSubmitNoteTool     = mustXiaohongshuTool("xhs_submit_note")
)

func mustXiaohongshuTool(name string) *sdk.Tool {
	tool, err := toolcontract.Load(name, false)
	if err != nil {
		panic(err)
	}
	return &sdk.Tool{Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema}
}

func (s *Server) effectiveXiaohongshuAccounts(ctx context.Context, cfg manager.HarnessConfig, actor string) ([]platform.XiaohongshuBinding, error) {
	if s.XiaohongshuAccounts == nil || s.Runtime == nil || !xiaohongshuExecution(cfg) {
		return nil, nil
	}
	packs, err := s.Runtime.Effective(ctx, cfg.WorkspaceID, actor, cfg.AgentID, cfg.Configuration.Capabilities)
	if err != nil {
		return nil, err
	}
	ids := xiaohongshuBindingIDs(packs)
	if len(ids) == 0 {
		return nil, nil
	}
	return s.XiaohongshuAccounts.RuntimeAccounts(ctx, cfg.WorkspaceID, cfg.AgentID, ids)
}

func xiaohongshuExecution(cfg manager.HarnessConfig) bool {
	return cfg.EmployeeResourcesAllowed() && !cfg.ReportOnly && !cfg.ConfirmationOnly && cfg.Configuration.Capabilities != nil
}

func xiaohongshuBindingIDs(packs []platform.CapabilityPackage) []string {
	seen := make(map[string]bool)
	var ids []string
	for _, pack := range packs {
		for _, id := range pack.XiaohongshuBindingIDs {
			if !seen[id] && manager.ValidID(id) {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (s *Server) signXiaohongshuCredential(ctx context.Context, cfg *manager.HarnessConfig, actor string, identity manager.DelegationIdentity) error {
	if !xiaohongshuExecution(*cfg) || len(xiaohongshuBindingIDs(cfg.Configuration.Capabilities.Packages)) == 0 {
		return nil
	}
	accounts, err := s.effectiveXiaohongshuAccounts(ctx, *cfg, actor)
	if err != nil || len(accounts) == 0 {
		return err
	}
	cfg.XiaohongshuToken, err = signRelay(s.EngineToken, xiaohongshuPluginID, cfg.InputID, identity)
	return err
}

func (s *Server) xiaohongshuMCP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, input, ok := s.relayIdentity(r, xiaohongshuPluginID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if s.XiaohongshuAccounts == nil || s.Runtime == nil || s.Engines == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(455 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 445*time.Second)
	defer cancel()
	cfg, actor, err := s.Engines.HarnessConfig(ctx, id.EngineID, id.SessionID, id.AssignmentID, id.Generation, input)
	if err != nil || !xiaohongshuExecution(cfg) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	accounts, err := s.effectiveXiaohongshuAccounts(cfg.ExecutionContext(ctx), cfg, actor)
	if err != nil || len(accounts) == 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "xiaohongshu", Version: "1.0.0"}, nil)
	type result struct {
		Accounts []xiaohongshuPublicAccount `json:"accounts"`
	}
	sdk.AddTool(server, xiaohongshuListAccountsTool,
		func(_ context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, result, error) {
			out := result{Accounts: make([]xiaohongshuPublicAccount, 0, len(accounts))}
			for _, a := range accounts {
				out.Accounts = append(out.Accounts, xiaohongshuPublicAccount{AccountID: a.AccountID, Name: a.AccountName})
			}
			return nil, out, nil
		})
	s.registerXiaohongshuActions(server, cfg, manager.HumanRuntimeScope{Identity: id, InputID: input}, accounts)
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	transport.ServeHTTP(w, r.WithContext(ctx))
}
