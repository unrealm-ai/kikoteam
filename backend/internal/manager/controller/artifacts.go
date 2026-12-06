package controller

import (
	"bytes"
	"mime"
	"net/http"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type artifactContent struct {
	file service.Artifact
	data []byte
}

func (s *Server) taskArtifact(r *http.Request, actor string) (any, int, error) {
	id, task := r.PathValue("artifact_id"), r.PathValue("task_id")
	if !service.ValidID(id) || !service.ValidID(task) {
		return nil, 400, service.Fail("invalid_argument", 400, "产物标识无效")
	}
	a, data, err := s.Service.TaskArtifact(r.Context(), workspace(r), actor, task, id)
	return artifactContent{a, data}, 200, err
}
func (s *Server) sessionArtifact(r *http.Request, actor string) (any, int, error) {
	id, session := r.PathValue("artifact_id"), sessionID(r)
	if !service.ValidID(id) || !service.ValidID(session) {
		return nil, 400, service.Fail("invalid_argument", 400, "产物标识无效")
	}
	store, ok := s.Service.Store.(service.CardStore)
	if !ok {
		return nil, 503, service.Fail("artifacts_unavailable", 503, "产物暂不可读")
	}
	a, data, err := store.SessionArtifact(r.Context(), workspace(r), actor, session, id)
	return artifactContent{a, data}, 200, err
}
func (s *Server) decideCard(r *http.Request, actor string) (any, int, error) {
	var req struct {
		Edition int    `json:"edition"`
		State   string `json:"state"`
	}
	if err := decode(r, &req); err != nil {
		return nil, 400, err
	}
	id := r.PathValue("task_id")
	if !service.ValidID(id) || req.Edition < 1 || req.State != "delivered" && req.State != "stopped" {
		return nil, 400, service.Fail("invalid_argument", 400, "任务决定无效")
	}
	store, ok := s.Service.Store.(service.CardStore)
	if !ok {
		return nil, 503, service.Fail("dependency_unavailable", 503, "任务服务暂不可用")
	}
	err := store.DecideCard(r.Context(), workspace(r), actor, id, req.Edition, req.State)
	return map[string]string{"state": req.State}, 200, err
}
func (d artifactContent) serve(w http.ResponseWriter, r *http.Request) {
	disposition := "attachment"
	typ := "application/octet-stream"
	if (d.file.MediaType == "image/png" || d.file.MediaType == "image/jpeg" || d.file.MediaType == "video/mp4") && http.DetectContentType(d.data) == d.file.MediaType {
		typ = d.file.MediaType
		if r.URL.Query().Get("download") != "1" {
			disposition = "inline"
		}
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": d.file.Name}))
	http.ServeContent(w, r, d.file.Name, time.Time{}, bytes.NewReader(d.data))
}
