package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type wechatDraftWriter interface {
	CreateWechatDraft(context.Context, platform.RuntimePlugin, platform.WechatDraftInput, []platform.WechatDraftImage) (platform.WechatDraftResult, error)
}

func invalidWechatDraft() error {
	return platform.Fail("invalid_wechat_draft", 400, "请提供 1–32 字标题、正文及项目内封面；正文插图最多 9 张")
}

func (s *Server) callWechatDraft(ctx context.Context, cfg manager.HarnessConfig, p platform.RuntimePlugin, name string, args json.RawMessage) (json.RawMessage, error) {
	var in platform.WechatDraftInput
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if name != platform.WechatDraftTool || dec.Decode(&in) != nil {
		return wechatDraftResponse(nil, invalidWechatDraft())
	}
	in.Title, in.Body = strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)
	if in.Title == "" || strings.ContainsAny(in.Title, "\r\n\x00") || utf8.RuneCountInString(in.Title) > 32 || in.Body == "" ||
		utf8.RuneCountInString(in.Body) > 20000 || len(in.ImagePaths) > 9 || cfg.ConversationID == "" || s.Service == nil {
		return wechatDraftResponse(nil, invalidWechatDraft())
	}
	writer, ok := s.Runtime.Plugins.Probe.(wechatDraftWriter)
	if !ok {
		return nil, errors.New("wechat draft handler unavailable")
	}
	paths := append([]string{in.CoverPath}, in.ImagePaths...)
	images := make([]platform.WechatDraftImage, 0, len(paths))
	for i, path := range paths {
		image, err := s.wechatDraftImage(cfg, path, i == 0)
		if err != nil {
			return wechatDraftResponse(nil, err)
		}
		images = append(images, image)
	}
	out, err := writer.CreateWechatDraft(ctx, p, in, images)
	return wechatDraftResponse(out, err)
}

func (s *Server) wechatDraftImage(cfg manager.HarnessConfig, path string, cover bool) (platform.WechatDraftImage, error) {
	bad := platform.Fail("invalid_wechat_image", 400, "封面须为项目内 PNG 或 JPEG，最大 10 MB；正文插图最大 1 MB")
	if path == "" || len(path) > 512 {
		return platform.WechatDraftImage{}, bad
	}
	file, info, err := s.Service.OpenProjectFile(manager.Conversation{ID: cfg.ConversationID, WorkspaceID: cfg.WorkspaceID}, path)
	if err != nil {
		return platform.WechatDraftImage{}, bad
	}
	defer file.Close() //nolint:errcheck // Read-only descriptor.
	limit := int64(1 << 20)
	if cover {
		limit = 10 << 20
	}
	if info.Size() < 1 || info.Size() > limit {
		return platform.WechatDraftImage{}, bad
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return platform.WechatDraftImage{}, bad
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return platform.WechatDraftImage{Name: "image.png", Data: data}, nil
	case "image/jpeg":
		return platform.WechatDraftImage{Name: "image.jpg", Data: data}, nil
	default:
		return platform.WechatDraftImage{}, bad
	}
}

func wechatDraftResponse(out any, err error) (json.RawMessage, error) {
	failed := err != nil
	if failed {
		var known *platform.Error
		if !errors.As(err, &known) {
			return nil, err
		}
		out = map[string]string{"code": known.Code, "message": known.Message}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"content": []map[string]string{{"type": "text", "text": string(body)}}, "isError": failed})
}
