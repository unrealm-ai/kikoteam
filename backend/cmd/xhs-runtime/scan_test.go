package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

func TestScanVerificationWaitsForSignalAndRetriesSameDraft(t *testing.T) {
	var scans scanTracker
	var started atomic.Int32
	verify := func(ctx context.Context) xiaohongshu.Account {
		if started.Add(1) == 1 {
			<-ctx.Done()
			return xiaohongshu.Account{}
		}
		return xiaohongshu.Account{LoggedIn: true, ID: "verified-user"}
	}
	status := func(signal, retry bool) xiaohongshu.ScanProgress {
		p, _ := scans.status(t.Context(), "draft", signal, retry, 25*time.Millisecond, verify)
		return p
	}
	waitFor := func(want xiaohongshu.ScanPhase) xiaohongshu.ScanProgress {
		t.Helper()
		for startedAt := time.Now(); time.Since(startedAt) < time.Second; time.Sleep(time.Millisecond) {
			if p := status(false, false); p.Phase == want {
				return p
			}
		}
		t.Fatalf("did not reach %s", want)
		return xiaohongshu.ScanProgress{}
	}
	if p := status(false, false); p.Phase != xiaohongshu.ScanWaiting || started.Load() != 0 {
		t.Fatal("verified before the original scan signalled")
	}
	if p := status(true, false); p.Phase != xiaohongshu.ScanVerifying || p.ID != "" {
		t.Fatal("did not report verifying without an identity")
	}
	waitFor(xiaohongshu.ScanTimedOut)
	if p := status(true, false); p.Phase != xiaohongshu.ScanTimedOut || started.Load() != 1 {
		t.Fatal("ordinary status polling restarted the timed-out verification")
	}
	status(false, true)
	if p := waitFor(xiaohongshu.ScanReady); p.ID != "verified-user" || started.Load() != 2 {
		t.Fatal("explicit retry did not resolve the same draft")
	}
}

func TestScanVerificationOutlivesPollingRequest(t *testing.T) {
	var scans scanTracker
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	finished := make(chan error, 1)
	verify := func(ctx context.Context) xiaohongshu.Account {
		<-release
		finished <- ctx.Err()
		return xiaohongshu.Account{LoggedIn: true, ID: "verified-user"}
	}
	p, _ := scans.status(request, "draft", true, false, time.Second, verify)
	if p.Phase != xiaohongshu.ScanVerifying {
		t.Fatalf("expected verification, got %s", p.Phase)
	}
	cancel()
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("poll cancellation stopped the verifier: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("verifier did not run")
	}
}

func TestOnlySuccessfulCurrentScanEventSignalsLogin(t *testing.T) {
	const waiting = `time="2026-11-29T15:13:25Z" level=info msg="等待扫码登录，会话 #1，超时 4m0s"`
	for _, noSignal := range []string{
		waiting,
		waiting + "\n" + `time="2026-11-29T15:13:25Z" level=error msg="扫码成功但保存 cookies 失败，会话 #1: error"`,
		`time="2026-11-29T15:14:25Z" level=info msg="扫码登录成功，cookies 已保存，会话 #10"`,
		`time="2026-11-29T15:14:25Z" level=info msg="登录会话 #1 结束，未检测到扫码（超时或已被新的二维码取代）"`,
	} {
		if hasScanCompletion([]byte(noSignal)) {
			t.Fatalf("mistaken login signal for %s", noSignal)
		}
	}
	if !hasScanCompletion([]byte(waiting + "\n" + `time="2026-11-29T15:14:25Z" level=info msg="扫码登录成功，cookies 已保存，会话 #1"` + "\n")) {
		t.Fatal("missed successful scan")
	}
}
