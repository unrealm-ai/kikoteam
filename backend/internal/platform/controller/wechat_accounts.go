package controller

import (
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"net/http"
)

func (s *Server) wechatAccounts(_ http.ResponseWriter, r *http.Request) (any, int, error) {
	a, e := s.actor(r)
	if e != nil {
		return nil, 0, e
	}
	v, e := s.Plugins.ListWechatAccounts(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID)
	return v, 200, e
}

func (s *Server) createWechatAccount(w http.ResponseWriter, r *http.Request) (any, int, error) {
	a, e := s.actor(r)
	if e != nil {
		return nil, 0, e
	}
	var in service.WechatAccountInput
	if e = decode(r, &in); e != nil {
		return nil, 0, e
	}
	v, e := s.Plugins.CreateWechatAccount(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID, in)
	if e == nil {
		w.Header().Set("Cache-Control", "no-store")
		s.pluginLog(w, r, a.ID, "plugin.account_saved", v.ID)
	}
	return v, 201, e
}

func (s *Server) renameWechatAccount(w http.ResponseWriter, r *http.Request) (any, int, error) {
	a, e := s.actor(r)
	if e != nil {
		return nil, 0, e
	}
	var in struct {
		Name string `json:"name"`
	}
	if e = decode(r, &in); e != nil {
		return nil, 0, e
	}
	v, e := s.Plugins.RenameWechatAccount(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID, r.PathValue("account_id"), in.Name)
	if e == nil {
		s.pluginLog(w, r, a.ID, "plugin.account_renamed", v.ID)
	}
	return v, 200, e
}

func (s *Server) importPrivateWechatAccount(w http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	var req struct {
		Version string `json:"plugin_version_id"`
	}
	if err = decode(r, &req); err != nil {
		return nil, 0, err
	}
	out, err := s.Plugins.ImportPrivateWechatAccount(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID, req.Version)
	if err == nil {
		s.pluginLog(w, r, a.ID, "plugin.account_imported", out.ID)
	}
	return out, 200, err
}

func (s *Server) refreshWechatAccountName(w http.ResponseWriter, r *http.Request) (any, int, error) {
	a, err := s.actor(r)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.Plugins.RefreshWechatAccountName(r.Context(), r.PathValue("workspace_id"), r.PathValue("agent_id"), a.ID, r.PathValue("account_id"))
	if err == nil {
		s.pluginLog(w, r, a.ID, "plugin.account_renamed", out.ID)
	}
	return out, 200, err
}
