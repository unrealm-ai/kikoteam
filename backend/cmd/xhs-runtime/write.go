package main

import (
	"archive/tar"
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

func decodeWrite(w http.ResponseWriter, req *http.Request) (xiaohongshu.Write, error) {
	var action xiaohongshu.Write
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, xiaohongshu.MaxWriteBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&action); err != nil {
		return action, err
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return action, errors.New("unexpected trailing write data")
	}
	if action.AccountID == "" || action.Comment == nil || !action.Comment.Valid() {
		return action, errors.New("invalid comment")
	}
	return action, nil
}

func decodeMedia(w http.ResponseWriter, req *http.Request) (xiaohongshu.MediaRequest, io.Reader, error) {
	var m xiaohongshu.MediaRequest
	h := req.Header.Get(xiaohongshu.MediaMetadataHeader)
	if len(h) == 0 || len(h) > xiaohongshu.MaxMediaMetadata || req.Header.Get("Content-Type") != "application/octet-stream" {
		return m, nil, xiaohongshu.ErrUpstream
	}
	raw, err := base64.RawURLEncoding.DecodeString(h)
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return m, nil, xiaohongshu.ErrUpstream
	}
	size, valid := m.Size()
	if !valid || req.ContentLength != size {
		return m, nil, xiaohongshu.ErrUpstream
	}
	return m, http.MaxBytesReader(w, req.Body, size), nil
}

func (s *runtime) writeClient(ctx context.Context, id, accountID string) (*xiaohongshu.Client, string, error) {
	token := s.instanceKey(id)
	name := "kiko-xhs-" + id
	addr, err := provision(ctx, name, token, s.network, false)
	if err != nil || addr == "" {
		return nil, "", xiaohongshu.ErrUpstream
	}
	client, err := xiaohongshu.NewClient("http://"+addr, token)
	if err != nil {
		return nil, "", err
	}
	acct, err := client.Account(ctx)
	if err != nil || !acct.Verified() || acct.ID != accountID {
		client.CloseIdleConnections()
		return nil, "", xiaohongshu.ErrUpstream
	}
	return client, name, nil
}

func (s *runtime) write(ctx context.Context, id string, action xiaohongshu.Write) error {
	client, _, err := s.writeClient(ctx, id, action.AccountID)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	return client.SendComment(ctx, *action.Comment)
}

func (s *runtime) writeMedia(ctx context.Context, id string, metadata xiaohongshu.MediaRequest, body io.Reader) error {
	client, container, err := s.writeClient(ctx, id, metadata.AccountID)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	files, err := publicationPaths(metadata.Files)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		args := append([]string{"exec", container, "rm", "-f", "--"}, files...)
		_, _ = docker(cleanup, "", args...) //nolint:errcheck // Best-effort cleanup of generated instance-local paths.
	}()
	stageCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(stageCtx, "docker", "cp", "-", container+":/tmp/") //nolint:gosec // Container name is derived from a validated UUID.
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		pipe.Close() //nolint:errcheck // Preserve the original process start failure.
		return err
	}
	stageErr := streamPublicationArchive(pipe, body, metadata.Files, files)
	if stageErr != nil {
		cancel()
	}
	closeErr := pipe.Close()
	waitErr := cmd.Wait()
	if stageErr != nil || closeErr != nil || waitErr != nil {
		return xiaohongshu.ErrUpstream
	}
	// No REST publish call can happen before the exact staged bytes and
	// their signatures have been checked.
	if metadata.Files[0].Extension == ".mp4" {
		return client.SendStagedVideo(ctx, metadata.Title, metadata.Content, files[0])
	}
	return client.SendStagedPublish(ctx, xiaohongshu.StagedPublish{Title: metadata.Title, Content: metadata.Content, Paths: files})
}

func publicationPaths(specs []xiaohongshu.MediaSpec) ([]string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(specs))
	for i, spec := range specs {
		switch spec.Extension {
		case ".png", ".jpg", ".webp", ".mp4":
		default:
			return nil, xiaohongshu.ErrUpstream
		}
		name := fmt.Sprintf("kiko-publication-%s-%d%s", hex.EncodeToString(nonce[:]), i, spec.Extension)
		paths = append(paths, path.Join("/tmp", name))
	}
	return paths, nil
}

func streamPublicationArchive(dst io.Writer, src io.Reader, files []xiaohongshu.MediaSpec, paths []string) error {
	in := bufio.NewReader(src)
	out := tar.NewWriter(dst)
	for i, f := range files {
		prefix, err := in.Peek(int(min(f.Size, 512)))
		if err != nil || (f.Extension == ".mp4" && !xiaohongshu.ValidVideo(prefix)) ||
			(f.Extension != ".mp4" && xiaohongshu.ImageExtension(prefix) != f.Extension) {
			return xiaohongshu.ErrUpstream
		}
		name := strings.TrimPrefix(paths[i], "/tmp/")
		if err := out.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: f.Size}); err != nil {
			return err
		}
		hash := sha256.New()
		if _, err := io.CopyN(io.MultiWriter(out, hash), in, f.Size); err != nil || hex.EncodeToString(hash.Sum(nil)) != f.SHA256 {
			return xiaohongshu.ErrUpstream
		}
	}
	if _, err := in.Peek(1); !errors.Is(err, io.EOF) {
		return xiaohongshu.ErrUpstream
	}
	return out.Close()
}
