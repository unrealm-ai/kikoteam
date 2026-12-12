package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// Use the same chat and task on all three boots, including the legacy native
// file layout. Their completed turns must use the original history and ledger.
func verifyModeSwitch(t *testing.T, ctx context.Context, db *sql.DB, root, workspace, conversation, chat string,
	call func(string, string, any, string) map[string]any, wait func(func() bool), restart func(string)) {
	t.Helper()
	base := "/api/v1/workspaces/" + workspace + "/sessions"
	task := call("POST", base, map[string]any{"conversation_id": conversation, "mode": "task",
		"input": map[string]string{"text": "task-A secret-amber start background and write shared"}}, "switch-task")["id"].(string)
	awaitTurn := func(id string, count int) string {
		t.Helper()
		var turn string
		wait(func() bool {
			items := call("GET", base+"/"+id+"/turns", nil, "")["items"].([]any)
			if len(items) != count {
				return false
			}
			last := items[count-1].(map[string]any)
			turn = last["id"].(string)
			return last["status"] == "completed"
		})
		return turn
	}
	awaitTurn(task, 1)
	call("POST", base+"/"+task+"/stop", map[string]any{}, "")
	wait(func() bool {
		return call("GET", base+"/"+task, nil, "")["execution"].(map[string]any)["background_process_count"] == float64(0)
	})
	var id string
	if err := db.QueryRowContext(ctx, `SELECT id FROM manager_conversation_sandboxes WHERE conversation_id=$1 AND sandbox_mode='process'`, conversation).Scan(&id); err != nil {
		t.Fatal(err)
	}
	runner := environment.RunnerSessionDir(root, workspace, id, task)
	ledger := filepath.Join(runner, "processes", "processes.sqlite")
	original, err := os.Stat(ledger)
	if err != nil {
		t.Fatal(err)
	}
	token, err := os.ReadFile(filepath.Join(runner, "token"))
	if err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{environment.Podman, environment.Process} {
		restart(mode)
		call("POST", base+"/"+chat+"/inputs", map[string]string{"text": "what did I say?"}, "switch-chat-"+mode)
		call("POST", base+"/"+task+"/inputs", map[string]string{"text": "task-read the shared file"}, "switch-task-"+mode)
		chatTurn, taskTurn := awaitTurn(chat, i+2), awaitTurn(task, i+2)
		chatEvents := call("GET", base+"/"+chat+"/events?type=agent.message&turn_id="+chatTurn, nil, "")
		taskEvents := call("GET", base+"/"+task+"/events?type=agent.tool_result&turn_id="+taskTurn, nil, "")
		if !strings.Contains(fmt.Sprint(chatEvents), fmt.Sprintf("remembered=true:users=%d", i+2)) || !strings.Contains(fmt.Sprint(taskEvents), "shared-value") {
			t.Fatal("old chat history or shared file unavailable in", mode)
		}
		var placed bool
		err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM manager_conversation_sandboxes
			WHERE id=$1 AND sandbox_mode=$2 AND instance_generation=$3 AND state='ready'
			AND (provider_instance_id IS NOT NULL)=($2='podman'))`, id, mode, i+2).Scan(&placed)
		if err != nil || !placed {
			t.Fatal("wrong placement", mode, err)
		}
		current, err := os.Stat(ledger)
		if err != nil || !os.SameFile(original, current) {
			t.Fatal("ledger replaced on switch", mode, err)
		}
		got, err := os.ReadFile(filepath.Join(runner, "token"))
		if err != nil || string(got) != string(token) {
			t.Fatal("tool credential changed on switch", mode, err)
		}
	}
}

func TestPodmanLossReturnsSessionsToDispatch(t *testing.T) {
	db, m, _, workspace, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	store.RuntimeRoot = t.TempDir()
	register := func(host, mode string) string {
		t.Helper()
		id := manager.NewID()
		if err := store.RegisterEngine(ctx, manager.Engine{ID: id, HostID: host, SandboxMode: mode, Endpoint: "http://localhost:9000", Capacity: 4}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := register("original", environment.Podman)
	space, _, err := m.CreateTaskSpace(ctx, workspace, actor, "space", manager.TaskSpaceCreate{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	task := taskSpaceSession(t, m, workspace, actor, agent, space.ID)
	dispatch := func() {
		t.Helper()
		if err := store.Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	dispatch()
	envs, err := store.Sandboxes(ctx, old, "")
	if err != nil || len(envs) != 1 {
		t.Fatal(envs, err)
	}
	env := envs[0]
	cid := strings.Repeat("a", 64)
	report := func(engine, state, resource string, gen int64) error {
		return store.ReportEnvironment(ctx, env.ID, environment.Report{EngineID: engine, State: state, Generation: gen, ProviderID: resource})
	}
	if env.ID == "" || env.Generation != 1 || env.Mode != environment.Podman || env.TaskID != *task.TaskID {
		t.Fatal(env)
	}
	if report(old, "ready", cid, 1) == nil {
		t.Fatal("admitted an unregistered container")
	}
	if err = report(old, "preparing", cid, 1); err != nil {
		t.Fatal(err)
	}
	if report(old, "ready", strings.Repeat("b", 64), 1) == nil || report(old, "ready", cid, 0) == nil {
		t.Fatal("accepted an unbound container")
	}
	if err = report(old, "ready", cid, 1); err != nil {
		t.Fatal(err)
	}
	next := register("other", environment.Process)
	if report(next, "lost", cid, 1) == nil || report(old, "lost", cid, 7) == nil {
		t.Fatal("accepted loss from another owner or generation")
	}
	if _, err = db.ExecContext(ctx, `UPDATE manager_engines SET last_seen_at=now()-interval '1 minute' WHERE id=$1`, old); err != nil {
		t.Fatal(err)
	}
	if err = store.HeartbeatEngine(ctx, next, 1, false); err != nil {
		t.Fatal(err)
	}
	// Revoke the lost assignment even while there is no replacement capacity.
	dispatch()
	var released bool
	if err = db.QueryRowContext(ctx, `SELECT s.engine_id IS NULL AND s.assignment_id IS NULL
		AND b.state='unknown' AND b.instance_generation=1 AND EXISTS (
			SELECT FROM manager_inputs i WHERE i.session_id=s.id AND i.status='queued')
		FROM manager_sessions s JOIN manager_conversation_sandboxes b ON s.id=b.session_id
		WHERE s.id=$1`, task.ID).Scan(&released); err != nil || !released {
		t.Fatal("lost assignment held capacity or dropped its Input", released, err)
	}
	if err = store.HeartbeatEngine(ctx, next, 2, true); err != nil {
		t.Fatal(err)
	}
	// No Engine on the old host and no lifetime file or Podman store.
	dispatch()
	var current string
	if err = db.QueryRowContext(ctx, `SELECT manager_engine_id FROM manager_conversation_sandboxes WHERE id=$1 AND instance_generation=2`, env.ID).Scan(&current); err != nil || current != next {
		t.Fatal(current, err)
	}
	if report(old, "lost", cid, 1) == nil {
		t.Fatal("obsolete loss released the new generation")
	}
	if report(current, "ready", cid, 2) == nil {
		t.Fatal("accepted a container ID on the process instance")
	}
	if err = report(current, "ready", "", 2); err != nil {
		t.Fatal(err)
	}
	if report(old, "stopped", cid, 1) == nil {
		t.Fatal("stale generation report accepted")
	}
	items, err := store.Sandboxes(ctx, current, "")
	if err != nil || len(items) != 1 || items[0].ID != env.ID || items[0].Mode != environment.Process || items[0].ProviderID != "" || items[0].State != "ready" {
		t.Fatal(items, err)
	}
}

func TestContainerLossLeavesOtherEnvironmentsRunning(t *testing.T) {
	db, m, _, workspace, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	engine := manager.Engine{ID: manager.NewID(), HostID: "healthy", SandboxMode: environment.Podman, Endpoint: "http://localhost:9000", Capacity: 2}
	if err := store.RegisterEngine(ctx, engine); err != nil {
		t.Fatal(err)
	}
	space, _, err := m.CreateTaskSpace(ctx, workspace, actor, "space", manager.TaskSpaceCreate{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	first := taskSpaceSession(t, m, workspace, actor, agent, space.ID)
	other := taskSpaceSession(t, m, workspace, actor, agent, space.ID)
	if err = store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	var envID, otherAssignment string
	if err = db.QueryRowContext(ctx, `SELECT b.id,s.assignment_id FROM manager_conversation_sandboxes b
		JOIN manager_sessions s ON s.engine_id=b.manager_engine_id WHERE b.session_id=$1 AND s.id=$2`, first.ID, other.ID).Scan(&envID, &otherAssignment); err != nil {
		t.Fatal(err)
	}
	loss := environment.Report{EngineID: engine.ID, State: "lost", Generation: 1}
	for range 2 { // Retry after a lost response.
		if err = store.ReportEnvironment(ctx, envID, loss); err != nil {
			t.Fatal(err)
		}
	}
	if err = store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.ReportEnvironment(ctx, envID, loss); err == nil {
		t.Fatal("stale loss revoked a replacement on the same Engine")
	}
	var ok bool
	err = db.QueryRowContext(ctx, `SELECT a.engine_id=$1 AND a.generation=2 AND b.engine_id=$1 AND b.assignment_id=$4 AND b.generation=1
		FROM manager_sessions a, manager_sessions b WHERE a.id=$2 AND b.id=$3`, engine.ID, first.ID, other.ID, otherAssignment).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("container loss changed a sibling environment's assignment", err)
	}
}

func TestPodmanEnvironmentDoesNotDowngradeWhilePodmanEngineHealthy(t *testing.T) {
	db, m, _, workspace, actor, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := m.Store.(*managerrepo.Store)
	podmanEngine := manager.Engine{ID: manager.NewID(), HostID: "podman-host", SandboxMode: environment.Podman, Endpoint: "http://localhost:9001", Capacity: 1}
	processEngine := manager.Engine{ID: manager.NewID(), HostID: "process-host", SandboxMode: environment.Process, Endpoint: "http://localhost:9002", Capacity: 4}
	for _, e := range []manager.Engine{podmanEngine, processEngine} {
		if err := store.RegisterEngine(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	space, _, err := m.CreateTaskSpace(ctx, workspace, actor, "space", manager.TaskSpaceCreate{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	first := taskSpaceSession(t, m, workspace, actor, agent, space.ID)
	// First task binds to podmanEngine (capacity 1) when processEngine is temporarily not accepting.
	if err = store.HeartbeatEngine(ctx, processEngine.ID, 1, false); err != nil {
		t.Fatal(err)
	}
	if err = store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	var envID string
	if err = db.QueryRowContext(ctx, `SELECT id FROM manager_conversation_sandboxes WHERE session_id=$1 AND sandbox_mode='podman'`, first.ID).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	// Mark container lost and occupy podmanEngine's only slot with another session, while processEngine becomes available.
	if err = store.ReportEnvironment(ctx, envID, environment.Report{EngineID: podmanEngine.ID, State: "lost", Generation: 1}); err != nil {
		t.Fatal(err)
	}
	second := taskSpaceSession(t, m, workspace, actor, agent, space.ID)
	// Assign second directly to podmanEngine to saturate its capacity.
	if _, err = db.ExecContext(ctx, `UPDATE manager_sessions SET engine_id=$1,assignment_id=$2,generation=1 WHERE id=$3`, podmanEngine.ID, manager.NewID(), second.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.HeartbeatEngine(ctx, processEngine.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	if err = store.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	var assigned *string
	if err = db.QueryRowContext(ctx, `SELECT engine_id FROM manager_sessions WHERE id=$1`, first.ID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	if assigned != nil {
		t.Fatalf("podman environment silently downgraded to engine %s while a healthy podman engine exists", *assigned)
	}
}

func verifyContainerMounts(t *testing.T, ctx context.Context, container, storage, workspace, session string) {
	t.Helper()
	data, err := exec.CommandContext(ctx, "podman", "inspect", container).Output()
	if err != nil {
		t.Fatal(err)
	}
	var containers []struct {
		Mounts []struct {
			Destination string
			RW          bool
		}
		HostConfig struct{ Privileged, ReadonlyRootfs bool }
	}
	if err = json.Unmarshal(data, &containers); err != nil || len(containers) != 1 {
		t.Fatal("inspect container", err)
	}
	c := containers[0]
	if c.HostConfig.Privileged || !c.HostConfig.ReadonlyRootfs {
		t.Fatal("unexpected container permissions")
	}
	for _, mount := range c.Mounts {
		if mount.Destination == storage || mount.Destination == filepath.Join(storage, "workspaces", workspace) {
			t.Fatal("unscoped mount", mount.Destination)
		}
		if filepath.Base(mount.Destination) == "skills" && mount.RW {
			t.Fatal("writable skill directory", mount.Destination)
		}
	}
	sibling := filepath.Join(storage, "workspaces", workspace, "projects", "conv-"+manager.NewID())
	if err = os.Mkdir(sibling, 0700); err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(storage, "temp", "runtime")
	if err = os.MkdirAll(control, 0700); err != nil {
		t.Fatal(err)
	}
	if locks, err := filepath.Glob(filepath.Join(control, "*.lock")); err != nil || len(locks) != 0 {
		t.Fatal("Podman Engine created a process lifetime lock", locks, err)
	}
	// All three paths exist in the Engine's filesystem.
	probe := `test "$(id -u)" = 1000 && test -z "${DATABASE_URL:-}${KIKO_ENGINE_TOKEN:-}" && test ! -e "$1" && test ! -e "$2" && test ! -e "$3"`
	data, err = exec.CommandContext(ctx, "podman", "exec", container, "sh", "-c", probe, "probe",
		filepath.Join(storage, "workspaces", workspace, "sessions", session, "pi"), control, sibling).CombinedOutput()
	if err != nil {
		t.Fatalf("environment isolation: %v %s", err, data)
	}
}

func assertRunnerSocket(t *testing.T, ctx context.Context, path, container string, live bool) {
	t.Helper()
	if container != "" {
		args := []string{"exec", container, "test", "-S", path}
		if !live {
			args = []string{"exec", container, "test", "!", "-e", path}
		}
		if err := exec.CommandContext(ctx, "podman", args...).Run(); err != nil {
			t.Fatal("container socket lifecycle", live, err)
		}
		return
	}
	info, err := os.Stat(path)
	if live && (err != nil || info.Mode()&os.ModeSocket == 0) || !live && !os.IsNotExist(err) {
		t.Fatal("native socket lifecycle", live, err)
	}
}
