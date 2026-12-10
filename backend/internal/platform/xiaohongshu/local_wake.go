package xiaohongshu

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// LocalRuntimeWake is wired only by the local Compose launcher. Backend can
// deposit one fixed wake marker; it never gets the Docker socket or a command
// channel. The launcher owns the optional service and its startup budget.
type LocalRuntimeWake struct {
	dir     string
	runtime *RuntimeClient
}

func NewLocalRuntimeWake(dir string, runtime *RuntimeClient) *LocalRuntimeWake {
	if !filepath.IsAbs(dir) || runtime == nil {
		return nil
	}
	return &LocalRuntimeWake{dir: dir, runtime: runtime}
}

func (w *LocalRuntimeWake) Ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.runtime.transport.origin+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := w.runtime.transport.http.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (w *LocalRuntimeWake) Request() error {
	root, err := os.OpenRoot(w.dir)
	if err != nil {
		return ErrUpstream
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm() != 0700 {
		return ErrUpstream
	}
	if enabled, err := root.Lstat("enabled"); err != nil || !enabled.IsDir() {
		return ErrUpstream
	}
	if failed, err := root.Lstat("failed"); err == nil && failed.IsDir() &&
		time.Since(failed.ModTime()) < 8*time.Second {
		return ErrUpstream
	}
	if working, err := root.Lstat("starting"); err == nil && working.IsDir() {
		return nil
	}
	f, err := root.OpenFile("requested", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return ErrUpstream
	}
	return f.Close()
}
