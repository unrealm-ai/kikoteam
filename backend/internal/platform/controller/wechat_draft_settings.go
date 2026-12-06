package controller

import (
	"context"
	"net/http"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type wechatDraftSettings interface {
	Current(context.Context) (service.WechatDraftSettings, error)
	Admin(context.Context, string) (service.WechatDraftSettings, error)
	Save(context.Context, string, service.WechatDraftSettingsPatch) (service.WechatDraftSettings, error)
}

func (s *Server) wechatDraftSettingsRoutes(m *http.ServeMux) {
	if s.WechatDrafts == nil {
		return
	}
	for path, op := range map[string]operation{
		"GET /api/v1/platform/wechat-draft-settings":   s.readWechatDraftSettings,
		"PATCH /api/v1/platform/wechat-draft-settings": s.saveWechatDraftSettings,
		"GET /api/v1/integrations/wechat-drafts/setup": s.wechatDraftSetup,
	} {
		m.HandleFunc(path, s.wrap(path, op))
	}
}
func (s *Server) readWechatDraftSettings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.WechatDrafts.Admin(r.Context(), a.ID)
	return out, http.StatusOK, err
}
func (s *Server) saveWechatDraftSettings(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	var patch service.WechatDraftSettingsPatch
	if err = decode(r, &patch); err != nil {
		return nil, 0, err
	}
	out, err := s.WechatDrafts.Save(r.Context(), a.ID, patch)
	return out, http.StatusOK, err
}
func (s *Server) wechatDraftSetup(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	if _, err := s.actor(r); err != nil {
		return nil, 0, err
	}
	out, err := s.WechatDrafts.Current(r.Context())
	return struct {
		EgressIP string `json:"egress_ip"`
	}{out.EgressIP}, http.StatusOK, err
}
