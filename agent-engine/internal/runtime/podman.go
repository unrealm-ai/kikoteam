package runtime

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// Podman manages only the physical instance. Sessions, tools, execution
// windows and durable files use the same Runner protocol in both modes.
type Podman struct {
	Image, BackendURL string
	mu                sync.Mutex
	imageID           string // Resolved once before the Engine registers.
}

func (p *Podman) resolvedImageID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.imageID
}

var containerID = regexp.MustCompile("^[0-9a-f]{64}$")

func podman(ctx context.Context, args ...string) (string, error) {
	return podmanTimeout(ctx, 30*time.Second, args...)
}

func podmanTimeout(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(bounded, "podman", args...).Output()
	if err != nil {
		return "", fmt.Errorf("podman %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func checkRootlessPodman(ctx context.Context) error {
	rootless, err := podmanTimeout(ctx, 5*time.Second, "info", "--format", "{{.Host.Security.Rootless}}")
	if err != nil {
		return err
	}
	if rootless != "true" {
		return errors.New("rootless Podman required")
	}
	return nil
}

func warmKeepIDLayer(ctx context.Context, imageID string) error {
	// Materialize Podman's one-time UID-shifted overlay layer before the Engine
	// accepts work so the first user turn never hits the cold-start timeout.
	cid, err := podmanTimeout(ctx, 90*time.Second, "create", "--rm", "--pull=never",
		"--userns=keep-id:uid=1000,gid=1000", "--user=1000:1000", imageID, "--help")
	if err != nil {
		return err
	}
	if cid != "" {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, err := podman(cleanup, "rm", "--force", "--ignore", "--", cid); err != nil {
			return err
		}
	}
	return nil
}

func (p *Podman) Check(ctx context.Context) error {
	if err := checkRootlessPodman(ctx); err != nil {
		return err
	}
	resolved := p.resolvedImageID()
	ref := resolved
	if ref == "" {
		ref = p.Image
	}
	id, err := podmanTimeout(ctx, 5*time.Second, "image", "inspect", "--format", "{{.Id}}", "--", ref)
	if err != nil {
		return err
	}
	id = strings.TrimPrefix(id, "sha256:")
	if !containerID.MatchString(id) {
		return errors.New("invalid sandbox image identity")
	}
	if resolved == "" {
		if err := warmKeepIDLayer(ctx, id); err != nil {
			return err
		}
		p.mu.Lock()
		if p.imageID == "" {
			p.imageID = id
		}
		p.mu.Unlock()
	}
	return nil
}

const environmentLabel = "io.kikoteam.environment"
const generationLabel = "io.kikoteam.generation"
const engineLabel = "io.kikoteam.engine"

func instanceName(v environment.Descriptor) string {
	return "kiko-env-" + v.ID + "-" + strconv.FormatInt(v.Generation, 10)
}

type containerInfo struct {
	ID, Image string
	Config    struct{ Labels map[string]string }
	State     struct {
		Status  string
		Running bool
	}
}

func inspectContainer(ctx context.Context, v environment.Descriptor) (*containerInfo, error) {
	if !uuidPattern.MatchString(v.ID) || !uuidPattern.MatchString(v.EngineID) || v.Generation < 1 {
		return nil, errors.New("invalid environment identity")
	}
	name := instanceName(v)
	out, err := podman(ctx, "container", "inspect", name)
	if err != nil {
		_, existsErr := podman(ctx, "container", "exists", name)
		var status *exec.ExitError
		if errors.As(existsErr, &status) && status.ExitCode() == 1 {
			return nil, nil
		}
		return nil, err
	}
	var list []containerInfo
	if err = json.Unmarshal([]byte(out), &list); err != nil {
		return nil, err
	}
	if len(list) != 1 {
		return nil, errors.New("ambiguous container identity")
	}
	c := &list[0]
	labels := c.Config.Labels
	if !containerID.MatchString(c.ID) || labels[environmentLabel] != v.ID || labels[engineLabel] != v.EngineID || labels[generationLabel] != strconv.FormatInt(v.Generation, 10) || (v.ProviderID != "" && v.ProviderID != c.ID) {
		return nil, errors.New("container identity mismatch")
	}
	return c, nil
}

func (s *Sandboxes) startContainer(ctx context.Context, v environment.Descriptor, slot *sandboxSlot) (*runnerInstance, error) {
	c, err := inspectContainer(ctx, v)
	if err != nil {
		return nil, errors.Join(err, s.releaseLostContainer(ctx, slot, v))
	}
	if c == nil {
		if v.ProviderID != "" {
			return nil, errors.Join(errors.New("registered container missing"), s.releaseLostContainer(ctx, slot, v))
		}
		args, err := s.containerArgs(v)
		if err != nil {
			return nil, err
		}
		if _, err = podman(ctx, args...); err != nil {
			return nil, err
		}
		c, err = inspectContainer(ctx, v)
		if err != nil || c == nil {
			return nil, errors.Join(errors.New("container creation unresolved"), err)
		}
	}
	if strings.TrimPrefix(c.Image, "sha256:") != s.Podman.resolvedImageID() {
		return nil, errors.New("registered container image mismatch")
	}
	v.ProviderID = c.ID
	// Persist the observed resource before any command is allowed to start it.
	if err = s.Backend.SandboxState(ctx, v, "preparing"); err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, []byte(s.Backend.Token))
	mac.Write([]byte("container-management:" + v.EngineID + ":" + instanceName(v)))
	token := hex.EncodeToString(mac.Sum(nil))
	launch := s.launch(v, token)
	launch.Builtin = environment.BuiltinScript
	if s.Podman.BackendURL != "" {
		launch.BackendURL = s.Podman.BackendURL
	}
	var done chan struct{}
	if !c.State.Running {
		if c.State.Status != "created" && c.State.Status != "configured" {
			return nil, errors.Join(errors.New("container exited"), s.releaseLostContainer(ctx, slot, v))
		}
		data, err := json.Marshal(launch)
		if err != nil {
			return nil, err
		}
		cmd := exec.CommandContext(context.WithoutCancel(ctx), "podman", "start", "--attach", "--interactive", c.ID)
		cmd.Stdin = bytes.NewReader(append(data, '\n'))
		cmd.Stderr = os.Stderr
		if err = cmd.Start(); err != nil {
			return nil, err
		}
		done = make(chan struct{})
		go func() {
			defer close(done)
			if e := cmd.Wait(); e != nil {
				s.Log.Warn("Podman attach exited", "environment_id", v.ID, "instance_generation", v.Generation, "error", e)
			}
		}()
	}
	runner, err := containerRunner(ctx, v, token)
	if err != nil {
		return nil, errors.Join(err, s.releaseLostContainer(ctx, slot, v))
	}
	return &runnerInstance{env: v, runner: runner, done: done, lastHealthy: time.Now()}, nil
}

func containerRunner(ctx context.Context, v environment.Descriptor, token string) (*integration.Runner, error) {
	start, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for start.Err() == nil {
		address, err := podman(start, "port", v.ProviderID, environment.ContainerPort+"/tcp")
		host, port, parseErr := net.SplitHostPort(address)
		n, portErr := strconv.ParseUint(port, 10, 16)
		if err == nil && parseErr == nil && host == "127.0.0.1" && portErr == nil && n > 0 {
			r := &integration.Runner{URL: "http://" + address, Token: token, HTTP: &http.Client{Timeout: 27 * time.Second}}
			if err := verifyContainerRunner(start, r, v); err == nil {
				return r, nil
			} else if errors.Is(err, errRunnerIdentity) {
				return nil, err
			}
		}
		select {
		case <-start.Done():
		case <-time.After(150 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("container Runner readiness: %w", start.Err())
}

var errRunnerIdentity = errors.New("wrong container Runner identity")

func verifyContainerRunner(ctx context.Context, r *integration.Runner, v environment.Descriptor) error {
	var id struct {
		Environment string `json:"environment_id"`
		Engine      string `json:"engine_id"`
		Generation  int64  `json:"instance_generation,string"`
		Boot        string `json:"boot_id"`
	}
	if err := r.Call(ctx, "GET", "/identity", nil, &id); err != nil {
		return err
	}
	if id.Environment != v.ID || id.Engine != v.EngineID || id.Generation != v.Generation || !uuidPattern.MatchString(id.Boot) {
		return errRunnerIdentity
	}
	return nil
}

// The Backend releases the generation before local cleanup. The replacement may
// run on a different Engine even when this Podman store is unreachable.
func (s *Sandboxes) releaseLostContainer(ctx context.Context, slot *sandboxSlot, v environment.Descriptor) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := s.Backend.SandboxState(ctx, v, "lost"); err != nil {
		return err
	}
	if slot != nil && slot.instance != nil && slot.instance.env.Generation == v.Generation {
		slot.instance = nil
	}
	s.Log.Warn("Container lost, environment released", "environment_id", v.ID, "instance_generation", v.Generation)
	if containerID.MatchString(v.ProviderID) {
		cleanup, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if _, err := podman(cleanup, "rm", "--force", "--ignore", "--time", "1", v.ProviderID); err != nil {
			s.Log.Warn("Local container cleanup pending", "environment_id", v.ID, "error", err)
		}
	}
	return nil
}

func (s *Sandboxes) checkContainer(ctx context.Context, slot *sandboxSlot, p *runnerInstance) error {
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if verifyContainerRunner(probe, p.runner, p.env) == nil {
		p.lastHealthy = time.Now()
		return nil
	}
	if time.Since(p.lastHealthy) < environment.LossTimeout {
		select {
		case <-p.done:
		default:
			return nil
		}
	}
	return s.releaseLostContainer(ctx, slot, p.env)
}

func (s *Sandboxes) stopContainer(ctx context.Context, v environment.Descriptor, p *runnerInstance, reclaim bool) error {
	c, err := inspectContainer(ctx, v)
	if err != nil || c == nil {
		return err
	}
	if c.State.Running && p != nil && p.runner != nil {
		if err := p.runner.Call(ctx, "POST", "/shutdown", map[string]bool{"reclaim": reclaim}, nil); err != nil {
			return err
		}
	}
	_, err = podman(ctx, "rm", "--force", "--ignore", "--time", "5", c.ID)
	return err
}
