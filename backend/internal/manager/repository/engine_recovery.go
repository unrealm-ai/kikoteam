package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Project a transient recovery reason on reads. Stop, archive and input
// reconciliation operate on the durable execution facts.
const publicBlockReason = `COALESCE(s.block_reason, CASE WHEN EXISTS (
	SELECT 1 FROM manager_engines e WHERE e.id=s.engine_id AND e.last_seen_at<=now()-interval '15 seconds'
) OR (s.engine_id IS NULL AND (s.active_turn_id IS NOT NULL OR EXISTS (
	SELECT 1 FROM manager_inputs i WHERE i.session_id=s.id AND i.status='queued' AND i.trigger_agent_loop
)) AND EXISTS (
	SELECT 1 FROM manager_conversation_sandboxes b JOIN manager_engines e ON e.id=b.manager_engine_id
	WHERE ` + sandboxMembers + ` AND
	(NOT e.accepting OR e.last_seen_at<=now()-interval '15 seconds' OR (b.sandbox_mode='podman' AND b.state='unknown'))
)) THEN 'engine_recovery_pending' END)`

// Engine IDs are unique per boot. The file is created and locked before
// registration, inherited by runtime processes, and never replaced or unlinked.
// Opening a missing file would manufacture evidence for a pre-upgrade Engine.
func (s *Store) engineStopped(id string) (bool, error) {
	if s.RuntimeRoot == "" {
		return false, nil
	}
	// The storage layout changed without changing registered Engine IDs.
	// Probe the original inodes. If both names exist, either can fence us.
	found := false
	for _, dir := range []string{"temp/runtime", "state/engines/instances"} {
		stopped, err := probeEngineLock(filepath.Join(s.RuntimeRoot, dir, id+".lock"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !stopped {
			return false, err
		}
		found = true
	}
	return found, nil
}

func probeEngineLock(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	closeErr := f.Close()
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, closeErr
	}
	return err == nil && closeErr == nil, errors.Join(err, closeErr)
}

// Release all assignments of a lost container generation in the same transaction
// that revokes its Runner scope. Pending Inputs and active Turns stay in place
// for normal dispatch and Turn recovery.
func (s *Store) releaseLostPodman(ctx context.Context, where string, args ...any) (int, error) {
	var n int
	err := retrySessionTransaction(ctx, func() error {
		return s.DB.QueryRowContext(ctx, `WITH lost AS (
			UPDATE manager_conversation_sandboxes b SET state='unknown'
			WHERE b.sandbox_mode='podman' AND b.state<>'stopped' AND `+where+`
			RETURNING b.id,b.manager_engine_id,b.instance_generation,b.conversation_id,b.task_id,b.session_id
		), history AS (
			UPDATE manager_environment_instances i SET state='unknown' FROM lost b
			WHERE (i.environment_id,i.instance_generation)=(b.id,b.instance_generation)
		), released AS (
			UPDATE manager_sessions s SET engine_id=NULL,assignment_id=NULL,background_process_count=0,
				block_reason=NULLIF(s.block_reason,'sandbox_activity_unknown') FROM lost b
			WHERE s.engine_id=b.manager_engine_id AND `+sandboxMembers+`
		) SELECT count(*) FROM lost`, args...).Scan(&n)
	})
	return n, err
}

const unassignedRecovery = `(s.engine_id IS NULL AND (s.active_turn_id IS NOT NULL OR s.stop_revision>s.applied_stop_revision) AND s.generation>0)`

func (t *sessionTx) needsAssignment() (bool, error) {
	var current *string
	var recoverWork, expiredProcess bool
	if err := t.tx.QueryRowContext(t.ctx, `SELECT s.engine_id,`+unassignedRecovery+`,
		COALESCE(e.sandbox_mode='process' AND e.last_seen_at<=now()-interval '15 seconds',false)
		FROM manager_sessions s LEFT JOIN manager_engines e ON e.id=s.engine_id WHERE s.id=$1`, t.target.Session).Scan(&current, &recoverWork, &expiredProcess); err != nil {
		return false, err
	}
	if expiredProcess {
		return t.store.engineStopped(*current)
	}
	if current != nil {
		return false, nil
	}
	if recoverWork {
		return true, nil
	}
	session := t.state.Session
	if !t.state.AgentEnabled || t.state.OwnerLifecycle != "active" || session.Lifecycle != "active" || session.Execution.QueuedInputCount == 0 {
		return false, nil
	}
	var runnable bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT 1 FROM manager_inputs WHERE session_id=$1 AND status='queued' AND trigger_agent_loop AND (work_submission_id IS NULL OR manager_work_review_ready(session_id)) AND ($2 OR confirmation_request_id IS NOT NULL OR human_request_id IS NOT NULL OR work_submission_id IS NOT NULL))`, session.ID, len(session.Execution.RequiredActions) == 0).Scan(&runnable)
	return runnable, err
}

// Lock the sandbox before selecting its next manager. A healthy manager keeps
// its placement even at capacity. A completed release also fences idle legacy
// Runners: no Pi/tool window remains and opening another requires a current
// assignment and a fresh scope from Backend.
func (t *sessionTx) dispatchSandbox() (string, *string, error) {
	var box, manager string
	var available, handedOff bool
	var mode, state string
	err := t.tx.QueryRowContext(t.ctx, `SELECT b.id,b.manager_engine_id,b.sandbox_mode,b.state,
		e.accepting AND e.last_seen_at>now()-interval '15 seconds',
		NOT e.accepting AND b.state IN ('preparing','stopped') AND NOT EXISTS (
			SELECT 1 FROM manager_sessions s WHERE `+sandboxMembers+` AND `+sandboxUnsettled+`)
		FROM manager_conversation_sandboxes b JOIN manager_engines e ON e.id=b.manager_engine_id
		WHERE b.conversation_id=$1 OR b.session_id=$2 FOR UPDATE OF b`,
		nullID(t.target.Conversation), t.target.Session).Scan(&box, &manager, &mode, &state, &available, &handedOff)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if mode == "podman" {
		if state == "unknown" || state == "stopped" {
			return box, nil, nil
		}
		return box, &manager, nil
	}
	if available {
		return box, &manager, nil
	}
	retired := "unknown" // An idle pre-upgrade Runner could hand off without reporting exit.
	if !handedOff {
		stopped, err := t.store.engineStopped(manager)
		if err != nil || !stopped {
			return box, &manager, err
		}
		retired = "stopped"
	}
	if state != "stopped" {
		_, err = t.tx.ExecContext(t.ctx, `UPDATE manager_environment_instances i SET state=$2
			FROM manager_conversation_sandboxes b WHERE b.id=$1 AND i.environment_id=b.id
			AND i.instance_generation=b.instance_generation AND i.state<>$2`, box, retired)
	}
	return box, nil, err
}
