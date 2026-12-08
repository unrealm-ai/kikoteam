package runtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Sandboxes live independently of a Session worker, so idle assignment release
// cannot orphan the environment manager or prevent later parent reclamation.
type Sandboxes struct {
	Backend               *integration.Backend
	Lifetime              *os.File
	Root, Binary, Builtin string
	Log                   *slog.Logger
	mu                    sync.Mutex
	slots                 map[string]*sandboxSlot
}

var errSandboxNotAssigned = errors.New("sandbox not registered for this Engine")

type sandboxProcess struct {
	runner *integration.Runner
	cmd    *exec.Cmd
	done   chan struct{}
	dir    string
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}

// A cold start may block for seconds. Only participants in the same Sandbox
// are serialized; reclaimed slots remain as in-process tombstones for stale listings.
type sandboxSlot struct {
	gate    chan struct{}
	process *sandboxProcess
	retired bool
}

func (s *Sandboxes) slot(id string) *sandboxSlot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slots == nil {
		s.slots = make(map[string]*sandboxSlot)
	}
	if s.slots[id] == nil {
		s.slots[id] = &sandboxSlot{gate: make(chan struct{}, 1)}
	}
	return s.slots[id]
}

type sandboxLaunch func(context.Context, integration.Sandbox, *sandboxSlot) (*sandboxProcess, error)

type sandboxPreparation struct {
	path   string
	lookup time.Duration
}

func (s *Sandboxes) forWork(ctx context.Context, work repository.Work) (*integration.Runner, sandboxPreparation, error) {
	start := time.Now()
	items, err := s.Backend.Sandboxes(ctx)
	prep := sandboxPreparation{path: "lookup", lookup: time.Since(start)}
	if err != nil {
		return nil, prep, err
	}
	for _, item := range items {
		if sandboxMatches(item, work) {
			runner, path, err := s.forSandbox(ctx, item, s.start, func() {
				if err := s.Backend.SandboxState(ctx, item.ID, "ready"); err != nil {
					s.Log.Warn("Sandbox ready report pending", "event", "sandbox.report_pending", "sandbox_id", item.ID)
				}
			})
			prep.path = path
			return runner, prep, err
		}
	}
	prep.path = "unassigned"
	return nil, prep, errSandboxNotAssigned
}

func (s *Sandboxes) forSandbox(ctx context.Context, item integration.Sandbox, launch sandboxLaunch, reportReady func()) (*integration.Runner, string, error) {
	slot := s.slot(item.ID)
	select {
	case slot.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, "wait", ctx.Err()
	}
	defer func() { <-slot.gate }()
	if err := ctx.Err(); err != nil {
		return nil, "wait", err
	}
	if item.Lifecycle != "active" || slot.retired {
		return nil, "archived", errors.New("parent archived")
	}
	if p := slot.process; p != nil {
		if p.runner == nil {
			return nil, "unresolved", errors.New("runner startup unresolved; inspect environment before retry")
		}
		select {
		case <-p.done:
			return nil, "exited", errors.New("runner exited unexpectedly; environment unresolved")
		default:
			return p.runner, "warm", nil
		}
	}
	p, err := launch(ctx, item, slot)
	if err != nil {
		return nil, "cold", err
	}
	slot.process = p
	reportReady()
	return p.runner, "cold", nil
}

func (s *Sandboxes) start(ctx context.Context, v integration.Sandbox, slot *sandboxSlot) (*sandboxProcess, error) {
	temp, err := nodeDirectory("temp")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(temp, "e-")
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			if err := os.RemoveAll(dir); err != nil {
				s.Log.Warn("Runner launch cleanup failed", "error", err)
			}
		}
	}()
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	config := filepath.Join(dir, "runner.json")
	data, err := json.Marshal(map[string]string{"backend_url": s.Backend.URL, "config_token": v.ConfigToken, "management_token": token, "sandbox_id": v.ID, "engine_id": s.Backend.EngineID, "root": s.Root, "builtin": s.Builtin})
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(config, data, 0600); err != nil {
		return nil, err
	}
	// A detached cancel context lets worker cleanup finish before Runner exit.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), s.Binary, "--config", config)
	cmd.Env = []string{}
	if s.Lifetime != nil {
		cmd.ExtraFiles = []*os.File{s.Lifetime}
		cmd.Env = append(cmd.Env, fmt.Sprintf("KIKO_RUNNER_PARENT_PID=%d", os.Getpid()))
	}
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_PATH"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	started = true
	p := &sandboxProcess{cmd: cmd, done: make(chan struct{}), dir: dir}
	slot.process = p // Retain startup failures; never race a second Runner.
	ready := make(chan string, 1)
	go func() {
		scan := bufio.NewScanner(out)
		for scan.Scan() {
			var v struct {
				Event string `json:"event"`
				URL   string `json:"url"`
			}
			if json.Unmarshal(scan.Bytes(), &v) == nil && v.Event == "runner.ready" {
				select {
				case ready <- v.URL:
				default:
				}
			}
		}
		if scan.Err() != nil {
			s.Log.Warn("runner startup stream closed", "event", "runner.log_closed")
		}
	}()
	go func() {
		if e := cmd.Wait(); e != nil {
			s.Log.Warn("Runner process exited", "event", "runner.exited", "sandbox_id", v.ID)
		}
		close(p.done)
	}()
	select {
	case address := <-ready:
		p.runner = &integration.Runner{URL: address, Token: token, HTTP: &http.Client{Timeout: 27 * time.Second}}
		return p, nil
	case <-p.done:
		return nil, errors.New("runner startup failed")
	case <-ctx.Done():
	case <-time.After(20 * time.Second):
	}
	if err = cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return nil, err
	}
	return nil, errors.New("runner startup timed out")
}
func (s *Sandboxes) Reap(ctx context.Context) error {
	items, err := s.Backend.Sandboxes(ctx)
	if err != nil {
		return err
	}
	var result error
	for _, item := range items {
		if item.ReclaimAllowed && item.State != "stopped" && ctx.Err() == nil {
			result = errors.Join(result, s.reapOne(ctx, item.ID))
		}
	}
	return result
}

func (s *Sandboxes) reapOne(ctx context.Context, id string) error {
	slot := s.slot(id)
	select {
	case slot.gate <- struct{}{}:
		defer func() { <-slot.gate }()
	default: // Other archived sandboxes need not wait for this slot's startup.
		return nil
	}
	if slot.process != nil {
		if err := s.close(ctx, slot.process, true); err != nil {
			return err
		}
		slot.process = nil
	}
	slot.retired = true
	return s.Backend.SandboxState(ctx, id, "stopped")
}

// Close runs only after Session workers and reclamation have both stopped.
func (s *Sandboxes) Close(ctx context.Context) error {
	var result error
	// Registration can assign an environment without ever spawning its Runner.
	// Include these in the handoff even when a previous Close report was lost.
	items, listErr := s.Backend.Sandboxes(ctx)
	result = errors.Join(result, listErr)
	for _, item := range items {
		if s.slot(item.ID).process == nil && item.State == "preparing" {
			result = errors.Join(result, s.Backend.SandboxState(ctx, item.ID, "stopped"))
		}
	}
	for id, slot := range s.slots {
		if slot.process == nil {
			continue
		}
		state := "stopped"
		if err := s.close(ctx, slot.process, false); err != nil {
			state = "unknown"
			result = errors.Join(result, err)
		}
		result = errors.Join(result, s.Backend.SandboxState(ctx, id, state))
	}
	return result
}
func (s *Sandboxes) close(ctx context.Context, p *sandboxProcess, reclaim bool) error {
	if p.runner == nil {
		return errors.New("runner readiness was never confirmed")
	}
	if err := p.runner.Call(ctx, "POST", "/shutdown", map[string]bool{"reclaim": reclaim}, nil); err != nil {
		return err
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return errors.New("runner exit not confirmed")
	}
	if err := os.RemoveAll(p.dir); err != nil {
		return fmt.Errorf("runner temporary state: %w", err)
	}
	return nil
}

func sandboxMatches(v integration.Sandbox, w repository.Work) bool {
	if v.WorkspaceID != w.WorkspaceID || v.AgentID != w.AgentID {
		return false
	}
	if w.TaskSpaceID != "" {
		return w.ConversationID == "" && w.TaskID != "" && v.ConversationID == "" && v.TaskSpaceID == w.TaskSpaceID && v.TaskID == w.TaskID && v.SessionID == w.SessionID && v.LegacyTaskDirectory == w.LegacyTaskSandbox
	}
	return w.ConversationID != "" && v.ConversationID == w.ConversationID && v.TaskSpaceID == "" && v.TaskID == "" && v.SessionID == "" && !v.LegacyTaskDirectory
}
