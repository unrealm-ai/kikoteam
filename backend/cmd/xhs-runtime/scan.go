package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

const accountVerificationWindow = 30 * time.Second

type scanTracker struct {
	mu   sync.Mutex
	byID map[string]*xiaohongshu.ScanProgress
}

// status starts at most one verifier per draft. A timed-out draft only starts
// a new verification window on explicit retry, never from regular polling.
func (s *scanTracker) status(requestCtx context.Context, id string, hasSignal, retry bool, limit time.Duration, verify func(context.Context) xiaohongshu.Account) (xiaohongshu.ScanProgress, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.byID[id]
	if p == nil && !hasSignal {
		return xiaohongshu.ScanProgress{Phase: xiaohongshu.ScanWaiting}, false
	}
	if p == nil || (retry && p.Phase == xiaohongshu.ScanTimedOut) {
		p = &xiaohongshu.ScanProgress{Phase: xiaohongshu.ScanVerifying}
		if s.byID == nil {
			s.byID = make(map[string]*xiaohongshu.ScanProgress)
		}
		s.byID[id] = p
		// The bounded verifier must outlive the individual polling request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(requestCtx), limit)
		go func() {
			defer cancel()
			a := verify(ctx)
			s.mu.Lock()
			defer s.mu.Unlock()
			if ctx.Err() == nil && a.Verified() {
				*p = xiaohongshu.ScanProgress{Phase: xiaohongshu.ScanReady, Account: a}
			} else {
				p.Phase = xiaohongshu.ScanTimedOut
			}
		}()
		time.AfterFunc(7*time.Minute, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.byID[id] == p {
				delete(s.byID, id)
			}
		})
	}
	return *p, true
}

func (s *runtime) serveScanStatus(w http.ResponseWriter, req *http.Request, id string) {
	verify := func(ctx context.Context) xiaohongshu.Account { return s.verifyScan(ctx, id) }
	retry := req.Method == http.MethodPost
	p, known := s.scans.status(req.Context(), id, false, retry, accountVerificationWindow, verify)
	if !known {
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		defer cancel()
		ready, err := s.scanCompleted(ctx, id)
		if err != nil {
			http.Error(w, "scan progress unavailable", http.StatusBadGateway)
			return
		}
		p, _ = s.scans.status(req.Context(), id, ready, retry, accountVerificationWindow, verify)
	}
	writeRuntimeJSON(w, p)
}

// The pinned upstream creates guest cookies before the QR is even issued.
// Trust only its positive completion event from this instance's current
// process. Each fresh KIKO draft issues just one QR (upstream session #1).
func (s *runtime) scanCompleted(ctx context.Context, id string) (bool, error) {
	name := "kiko-xhs-" + id
	out, err := docker(ctx, "", "inspect", "--format",
		"{{index .Config.Labels \""+managedBy+"\"}}/{{index .Config.Labels \""+managedBy+".network\"}}/{{.State.Running}} {{.State.StartedAt}}", name)
	if err != nil {
		return false, err
	}
	state, started, ok := strings.Cut(strings.TrimSpace(string(out)), " ")
	if !ok || state != "true/"+s.network+"/true" {
		return false, errors.New("scan instance is not running on the configured runtime")
	}
	if _, err := time.Parse(time.RFC3339Nano, started); err != nil {
		return false, errors.New("invalid scan instance start time")
	}
	// Docker streams container logs to both stdout and stderr. Never emit
	// captured output into KIKO logs, and bound how much is fetched.
	cmd := exec.CommandContext(ctx, "docker", "logs", "--since", started, "--tail", "80", name) //nolint:gosec // All arguments are fixed or validated above.
	out, err = cmd.CombinedOutput()
	if err != nil {
		return false, errors.New("scan completion signal unavailable")
	}
	return hasScanCompletion(out), nil
}

func hasScanCompletion(logs []byte) bool {
	const success = ` level=info msg="扫码登录成功，cookies 已保存，会话 #1"`
	for _, line := range strings.Split(string(logs), "\n") {
		if strings.HasPrefix(line, `time="`) && strings.HasSuffix(line, success) {
			return true
		}
	}
	return false
}

func (s *runtime) verifyScan(ctx context.Context, id string) xiaohongshu.Account {
	mu := &s.users[sha256.Sum256([]byte(id))[0]%64]
	for ctx.Err() == nil {
		select {
		case s.slots <- struct{}{}:
			if mu.TryLock() {
				v, err := s.execute(ctx, id, false)
				mu.Unlock()
				<-s.slots
				if a, ok := v.(xiaohongshu.Account); err == nil && ok && a.Verified() && len([]rune(a.ID)) <= 256 {
					return a
				}
			} else {
				<-s.slots
			}
		case <-ctx.Done():
			return xiaohongshu.Account{}
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return xiaohongshu.Account{}
}
