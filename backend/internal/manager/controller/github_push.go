package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path"
	"strings"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type githubCommitPusher interface {
	PushGitHubCommit(context.Context, platform.RuntimePlugin, platform.GitHubPushInput, io.Reader) (json.RawMessage, error)
}

func (s *Server) callGitHubPush(ctx context.Context, cfg manager.HarnessConfig, plugin platform.RuntimePlugin, args json.RawMessage) (json.RawMessage, error) {
	var in platform.GitHubPushInput
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.BundlePath) > 1024 || !strings.HasSuffix(path.Base(in.BundlePath), ".bundle") {
		return githubPushError("github_bundle_required", "Provide a Git bundle from the current sandbox.")
	}
	pusher, ok := s.Runtime.Plugins.Probe.(githubCommitPusher)
	if !ok || s.Service == nil {
		return githubPushError("github_push_unavailable", "GitHub push is unavailable.")
	}
	f, info, err := s.Service.OpenCurrentWorkProjectFile(cfg, in.BundlePath)
	if err != nil {
		return githubPushError("github_bundle_required", "Git bundle not found in the current sandbox.")
	}
	defer f.Close() //nolint:errcheck // Read-only descriptor.
	if info.Size() < 1 || info.Size() > platform.GitHubBundleMaxBytes {
		return githubPushError("github_bundle_size", "The Git bundle must be at most 64 MiB.")
	}
	return pusher.PushGitHubCommit(ctx, plugin, in, f)
}

func githubPushError(code, message string) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]string{"code": code, "message": message})
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": string(body)}}})
}
