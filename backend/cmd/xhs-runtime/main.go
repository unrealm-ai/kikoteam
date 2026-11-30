// xhs-runtime is a private, separately deployed broker for employee XHS
// sessions. The API process and Agent workers do not receive the Docker socket.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

const image = "xpzouying/xiaohongshu-mcp@sha256:4fd9e4d0e8ca0005209df8c88325f31b061e353395b8cf77672902b721734550"
const managedBy = "io.kiko.xhs.runtime"

var networkName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

var employeeID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type runtime struct {
	secret     string
	network    string
	users      [64]sync.Mutex
	slots      chan struct{}
	scans      scanTracker
	mediaWrite sync.Mutex
}

func (s *runtime) handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("GET /v1/employees/{employee}/account", s.serve)
	m.HandleFunc("POST /v1/employees/{employee}/scan", s.serve)
	m.HandleFunc("GET /v1/employees/{employee}/scan-status", s.serve)
	m.HandleFunc("POST /v1/employees/{employee}/scan-retry", s.serve)
	m.HandleFunc("POST /v1/employees/{employee}/write", s.serve)
	m.HandleFunc("POST /v1/employees/{employee}/write-media", s.serve)
	return m
}

func (s *runtime) instanceKey(id string) string {
	h := hmac.New(sha256.New, []byte(s.secret))
	_, _ = h.Write([]byte("kiko-xhs-instance:" + id))
	return hex.EncodeToString(h.Sum(nil))
}

func (s *runtime) serve(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+s.secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := req.PathValue("employee")
	if !employeeID.MatchString(id) || req.URL.RawQuery != "" {
		http.Error(w, "invalid employee", http.StatusBadRequest)
		return
	}
	if strings.HasSuffix(req.Pattern, "/scan-status") || strings.HasSuffix(req.Pattern, "/scan-retry") {
		s.serveScanStatus(w, req, id)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		http.Error(w, "runtime busy", http.StatusServiceUnavailable)
		return
	}
	mu := &s.users[sha256.Sum256([]byte(id))[0]%64]
	if !mu.TryLock() {
		http.Error(w, "employee busy", http.StatusServiceUnavailable)
		return
	}
	defer mu.Unlock()
	media := strings.HasSuffix(req.Pattern, "/write-media")
	timeout := 60 * time.Second
	if media {
		if !s.mediaWrite.TryLock() {
			http.Error(w, "media publication busy", http.StatusServiceUnavailable)
			return
		}
		defer s.mediaWrite.Unlock()
		timeout = xiaohongshu.MediaRuntimeTimeout
		controller := http.NewResponseController(w)
		if err := controller.SetReadDeadline(time.Now().Add(150 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "runtime unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := controller.SetWriteDeadline(time.Now().Add(timeout + 5*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, "runtime unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	ctx, cancel := context.WithTimeout(req.Context(), timeout)
	defer cancel()
	if media || strings.HasSuffix(req.Pattern, "/write") {
		var err error
		if media {
			metadata, body, decodeErr := decodeMedia(w, req)
			if decodeErr != nil {
				http.Error(w, "invalid media write", http.StatusBadRequest)
				return
			}
			err = s.writeMedia(ctx, id, metadata, body)
		} else {
			action, decodeErr := decodeWrite(w, req)
			if decodeErr != nil {
				http.Error(w, "invalid write", http.StatusBadRequest)
				return
			}
			err = s.write(ctx, id, action)
		}
		if err != nil {
			http.Error(w, "write outcome unavailable", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	scan := req.Method == http.MethodPost
	v, err := s.execute(ctx, id, scan)
	if err != nil {
		log.Printf("xhs runtime: %v", err)
		http.Error(w, "xiaohongshu unavailable", http.StatusBadGateway)
		return
	}
	writeRuntimeJSON(w, v)
}

func writeRuntimeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("xhs runtime: unable to write JSON response")
	}
}

func (s *runtime) execute(ctx context.Context, id string, scan bool) (any, error) {
	token := s.instanceKey(id)
	name := "kiko-xhs-" + id
	started := time.Now()
	addr, err := provision(ctx, name, token, s.network, scan)
	if err != nil {
		return nil, err
	}
	if addr == "" {
		return xiaohongshu.Account{}, nil
	}
	client, err := xiaohongshu.NewClient("http://"+addr, token)
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()
	if scan {
		provisionTime := time.Since(started)
		qrStarted := time.Now()
		qr, err := client.NewQRCode(ctx)
		log.Printf("xhs qr timing: prepare_ms=%d upstream_ms=%d ok=%t", provisionTime.Milliseconds(), time.Since(qrStarted).Milliseconds(), err == nil)
		return qr, err
	}
	return client.Account(ctx)
}

func docker(ctx context.Context, token string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // Args come only from code and validated IDs.
	if token != "" {
		cmd.Env = append(os.Environ(), "AUTH_TOKEN="+token)
	}
	out, err := cmd.Output()
	if err != nil {
		// Do not log Docker output: it might contain deployment data.
		return nil, fmt.Errorf("docker %s failed: %w", args[0], err)
	}
	return out, nil
}

// docker load may retain the content ID but not the registry digest alias.
// Offline deployments may use the exact pinned ID; never fall back to a tag.
func pinnedImageReference(inspect func(string) (string, error)) (string, error) {
	if _, err := inspect(image); err == nil {
		return image, nil
	}
	_, digest, _ := strings.Cut(image, "@")
	if got, err := inspect(digest); err == nil && got == digest {
		return digest, nil
	}
	return "", errors.New("pinned xiaohongshu image unavailable")
}

func provision(ctx context.Context, name, token, network string, scan bool) (string, error) {
	listed, err := docker(ctx, "", "ps", "-a", "--filter", "name=^/"+name+"$", "--format", "{{.Names}}")
	if err != nil {
		return "", err
	}
	switch strings.TrimSpace(string(listed)) {
	case "":
		if !scan {
			return "", nil
		}
		args := []string{"run", "-d", "--pull=never", "--name", name,
			"--label", managedBy + "=true", "--label", managedBy + ".network=" + network}
		if network != "" {
			args = append(args, "--network", network)
		} else {
			args = append(args, "--publish", "127.0.0.1::18060")
		}
		ref, err := pinnedImageReference(func(ref string) (string, error) {
			out, probeErr := docker(ctx, "", "image", "inspect", "--format", "{{.Id}}", ref)
			return strings.TrimSpace(string(out)), probeErr
		})
		if err != nil {
			return "", err
		}
		args = append(args, "--mount", "type=volume,source="+name+",target=/app/data",
			"--env", "COOKIES_PATH=/app/data/cookies.json", "--env", "AUTH_TOKEN", ref)
		if _, err := docker(ctx, token, args...); err != nil {
			return "", err
		}
	case name:
		state, inspectErr := docker(ctx, "", "inspect", "--format", "{{index .Config.Labels \""+managedBy+"\"}} {{.State.Running}}", name)
		if inspectErr != nil {
			return "", inspectErr
		}
		switch strings.TrimSpace(string(state)) {
		case "true false":
			_, err = docker(ctx, "", "start", name)
		case "true true":
		default:
			return "", errors.New("unmanaged container occupies employee instance name")
		}
	default:
		return "", errors.New("unexpected container listing")
	}
	if err != nil {
		return "", err
	}
	if network != "" {
		out, inspectErr := docker(ctx, "", "inspect", "--format", "{{index .Config.Labels \""+managedBy+".network\"}}", name)
		if inspectErr != nil || strings.TrimSpace(string(out)) != network {
			return "", errors.New("instance does not belong to the configured private network")
		}
		addr := net.JoinHostPort(name, "18060")
		return addr, waitReady(ctx, addr)
	}
	out, err := docker(ctx, "", "port", name, "18060/tcp")
	if err != nil {
		return "", err
	}
	addr := strings.TrimSpace(string(out))
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" || port == "" {
		return "", errors.New("invalid employee instance port")
	}
	return addr, waitReady(ctx, addr)
}

func waitReady(ctx context.Context, addr string) error {
	client := &http.Client{Transport: &http.Transport{}, Timeout: 500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/health", nil)
		if err != nil {
			return err
		}
		if res, err := client.Do(req); err == nil {
			res.Body.Close() //nolint:errcheck // The health probe does not use the response body.
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func main() {
	token := os.Getenv("KIKO_XHS_RUNTIME_TOKEN")
	if len(token) < 32 || strings.ContainsAny(token, "\r\n") {
		log.Fatal("a private KIKO_XHS_RUNTIME_TOKEN of at least 32 characters is required")
	}
	addr := os.Getenv("KIKO_XHS_RUNTIME_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:18160"
	}
	network := os.Getenv("KIKO_XHS_RUNTIME_NETWORK")
	if network != "" && !networkName.MatchString(network) {
		log.Fatal("invalid KIKO_XHS_RUNTIME_NETWORK")
	}
	s := &runtime{secret: token, network: network, slots: make(chan struct{}, 4)}
	server := &http.Server{Addr: addr, Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 65 * time.Second}
	log.Fatal(server.ListenAndServe())
}
