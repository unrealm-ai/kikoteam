package runtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// Sandboxes live independently of a Session worker, so idle assignment release
// cannot orphan the environment manager or prevent later parent reclamation.
type Sandboxes struct {
	Backend               *integration.Backend
	Lifetime              *os.File
	Root, Binary, Builtin string
	Podman                *Podman
	Log                   *slog.Logger
	mu                    sync.Mutex
	slots                 map[string]*sandboxSlot
}

var errSandboxNotAssigned = errors.New("sandbox not registered for this Engine")

type runnerInstance struct {
	runner      *integration.Runner
	done        chan struct{}
	dir         string
	env         environment.Descriptor
	reported    bool
	lastHealthy time.Time // Last successful probe of a container Runner.
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}

// A cold start may block for seconds. Only participants in the same Sandbox
// are serialized; reclaimed slots record their retired generation as tombstones.
type sandboxSlot struct {
	gate       chan struct{}
	instance   *runnerInstance
	retiredGen int64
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

func (s *Sandboxes) slotSnapshot() map[string]*sandboxSlot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]*sandboxSlot, len(s.slots))
	for id, slot := range s.slots {
		out[id] = slot
	}
	return out
}

type sandboxLaunch func(context.Context, environment.Descriptor, *sandboxSlot) (*runnerInstance, error)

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
	for _, v := range items {
		if sandboxMatches(v, work) {
			mode := environment.Process
			if s.Podman != nil {
				mode = environment.Podman
			}
			if v.Mode != mode {
				prep.path = "mismatch"
				return nil, prep, errors.New("environment mode does not match this Engine")
			}
			if mode == environment.Podman && !slices.ContainsFunc(v.Sessions, func(member environment.Session) bool {
				return member.SessionID == work.SessionID && member.AssignmentID != nil && *member.AssignmentID == work.AssignmentID && member.Generation == work.Generation
			}) {
				prep.path = "stale"
				return nil, prep, repository.ErrStale
			}
			launch := s.startProcess
			if s.Podman != nil {
				launch = s.startContainer
			}
			runner, path, err := s.forSandbox(ctx, v, launch, s.ready)
			prep.path = path
			return runner, prep, err
		}
	}
	prep.path = "unassigned"
	return nil, prep, errSandboxNotAssigned
}

func (s *Sandboxes) forSandbox(ctx context.Context, v environment.Descriptor, launch sandboxLaunch, reportReady func(context.Context, *runnerInstance) (*integration.Runner, error)) (*integration.Runner, string, error) {
	slot := s.slot(v.ID)
	select {
	case slot.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, "wait", ctx.Err()
	}
	defer func() { <-slot.gate }()
	if err := ctx.Err(); err != nil {
		return nil, "wait", err
	}
	if v.Lifecycle != "active" || (v.State != "" && v.State != "preparing" && v.State != "ready") || (slot.retiredGen > 0 && v.Generation <= slot.retiredGen) {
		return nil, "archived", errors.New("environment is not available for execution")
	}
	if p := slot.instance; p != nil && p.env.Generation == v.Generation {
		if p.runner == nil {
			return nil, "unresolved", errors.New("runner startup unresolved; inspect environment before retry")
		}
		if v.Mode != environment.Podman {
			select {
			case <-p.done:
				return nil, "exited", errors.New("runner exited unexpectedly; environment unresolved")
			default:
			}
		}
		runner, err := reportReady(ctx, p)
		return runner, "warm", err
	}
	p, err := launch(ctx, v, slot)
	if err != nil {
		return nil, "cold", err
	}
	slot.instance = p
	runner, err := reportReady(ctx, p)
	return runner, "cold", err
}

func (s *Sandboxes) ready(ctx context.Context, p *runnerInstance) (*integration.Runner, error) {
	if !p.reported {
		if err := s.Backend.SandboxState(ctx, p.env, "ready"); err != nil {
			return nil, err
		}
		p.reported = true
	}
	return p.runner, nil
}

func (s *Sandboxes) launch(v environment.Descriptor, token string) environment.Launch {
	return environment.Launch{
		BackendURL:         s.Backend.URL,
		ConfigToken:        v.ConfigToken,
		ManagementToken:    token,
		EnvironmentID:      v.ID,
		Mode:               v.Mode,
		EngineID:           s.Backend.EngineID,
		Root:               s.Root,
		Builtin:            s.Builtin,
		InstanceGeneration: v.Generation,
	}
}

func (s *Sandboxes) startProcess(ctx context.Context, v environment.Descriptor, slot *sandboxSlot) (*runnerInstance, error) {
	if err := s.migrateLegacyRunnerState(v); err != nil {
		return nil, err
	}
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
	data, err := json.Marshal(s.launch(v, token))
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
	p := &runnerInstance{env: v, done: make(chan struct{}), dir: dir}
	slot.instance = p // Retain startup failures; never race a second Runner.
	ready := make(chan string, 1)
	go func() {
		scan := bufio.NewScanner(out)
		for scan.Scan() {
			var msg struct {
				Event string `json:"event"`
				URL   string `json:"url"`
			}
			if json.Unmarshal(scan.Bytes(), &msg) == nil && msg.Event == "runner.ready" {
				select {
				case ready <- msg.URL:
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
			s.Log.Warn("Runner process exited", "event", "runner.exited", "environment_id", v.ID)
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
	managed := make(map[string]int64, len(items))
	for _, v := range items {
		if v.Released() {
			continue
		}
		managed[v.ID] = v.Generation
		if ctx.Err() != nil {
			break
		}
		result = errors.Join(result, s.reapOne(ctx, v))
	}
	for id, slot := range s.slotSnapshot() {
		select {
		case slot.gate <- struct{}{}:
			if p := slot.instance; p != nil && p.env.Mode == environment.Podman && managed[id] != p.env.Generation {
				slot.instance = nil
			}
			<-slot.gate
		default:
		}
	}
	return result
}

func (s *Sandboxes) reapOne(ctx context.Context, v environment.Descriptor) error {
	slot := s.slot(v.ID)
	select {
	case slot.gate <- struct{}{}:
		defer func() { <-slot.gate }()
	default: // Other environments need not wait for this slot's startup.
		return nil
	}
	if p := slot.instance; v.Mode == environment.Podman && p != nil && p.env.Generation == v.Generation {
		if probeErr := s.checkContainer(ctx, slot, p); probeErr != nil || slot.instance == nil {
			return probeErr
		}
	}
	if v.ReclaimAllowed {
		return s.release(ctx, slot, v, true)
	}
	return nil
}

// Close runs only after Session workers and reclamation have both stopped.
func (s *Sandboxes) Close(ctx context.Context) error {
	var result error
	// Registration can assign an environment without ever spawning its Runner.
	// Include these in the handoff even when a previous Close report was lost.
	items, listErr := s.Backend.Sandboxes(ctx)
	result = errors.Join(result, listErr)
	for _, item := range items {
		slot := s.slot(item.ID)
		if p := slot.instance; !item.Released() && (p == nil || p.env.Generation != item.Generation) {
			result = errors.Join(result, s.release(ctx, slot, item, false))
		}
	}
	for _, slot := range s.slotSnapshot() {
		if p := slot.instance; p != nil {
			result = errors.Join(result, s.release(ctx, slot, p.env, false))
		}
	}
	return result
}

func (s *Sandboxes) release(ctx context.Context, slot *sandboxSlot, v environment.Descriptor, reclaim bool) error {
	p := slot.instance
	if p != nil && p.env.Generation != v.Generation {
		p = nil
	}
	var err error
	if v.Mode == environment.Podman {
		err = s.stopContainer(ctx, v, p, reclaim)
	} else if p != nil {
		err = s.close(ctx, p, reclaim)
	}
	if err != nil {
		if v.Mode == environment.Process {
			err = errors.Join(err, s.Backend.SandboxState(ctx, v, "unknown"))
		}
		return err
	}
	if err = s.Backend.SandboxState(ctx, v, "stopped"); err != nil {
		return err
	}
	if p != nil {
		slot.instance = nil
	}
	if reclaim && v.Generation > slot.retiredGen {
		slot.retiredGen = v.Generation
	}
	return nil
}

func (s *Sandboxes) close(ctx context.Context, p *runnerInstance, reclaim bool) error {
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

func sandboxMatches(v environment.Descriptor, w repository.Work) bool {
	if v.WorkspaceID != w.WorkspaceID || v.AgentID != w.AgentID {
		return false
	}
	if w.TaskSpaceID != "" {
		return w.ConversationID == "" && w.TaskID != "" && v.ConversationID == "" && v.TaskSpaceID == w.TaskSpaceID && v.TaskID == w.TaskID && v.SessionID == w.SessionID && v.LegacyTaskDirectory == w.LegacyTaskSandbox
	}
	return w.ConversationID != "" && v.ConversationID == w.ConversationID && v.TaskSpaceID == "" && v.TaskID == "" && v.SessionID == "" && !v.LegacyTaskDirectory
}
