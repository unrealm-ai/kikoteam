package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

// The Engine controls ancestors of these mounts. Refuse symlinks in mount
// sources, including legacy directories created by a native workload.
func mountDirectory(root, path string, create bool) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return errors.New("invalid environment mount")
	}
	dir := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, e := os.Lstat(dir)
		if errors.Is(e, os.ErrNotExist) && create {
			if e = os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
				return e
			}
			info, e = os.Lstat(dir)
		}
		if e != nil {
			return e
		}
		if !info.IsDir() {
			return fmt.Errorf("invalid mount directory: %s", part)
		}
	}
	return nil
}

func scopedSessions(workspace, environmentID string) string {
	return filepath.Join(workspace, "environments", environmentID, "sessions")
}

// A builtin sees the same absolute path in both modes (part of its SQLite
// identity). Only its host location changes. Move each complete Runner directory
// before launch, while the old generation is fenced. Retrying skips moved entries.
func (s *Sandboxes) prepareRunnerState(v environment.Descriptor) error {
	if !uuidPattern.MatchString(v.ID) || !uuidPattern.MatchString(v.WorkspaceID) {
		return errors.New("invalid environment state owner")
	}
	workspace := filepath.Join(s.Root, "workspaces", v.WorkspaceID)
	native, scoped := filepath.Join(workspace, "sessions"), scopedSessions(workspace, v.ID)
	from, to := native, scoped
	if v.Mode != environment.Podman {
		from, to = scoped, native
		if v.Restore {
			if err := mountDirectory(s.Root, scoped, false); err != nil {
				return err
			}
			if err := mountDirectory(s.Root, environment.ProjectDir(s.Root, v.WorkspaceID, v.ConversationID, v.TaskID, v.SessionID, v.LegacyTaskDirectory), false); err != nil {
				return err
			}
		}
	}
	for _, member := range v.Sessions {
		if !uuidPattern.MatchString(member.SessionID) {
			return errors.New("invalid environment session")
		}
		src := filepath.Join(from, member.SessionID, "runner")
		if err := mountDirectory(s.Root, src, false); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		parent := filepath.Join(to, member.SessionID)
		if err := mountDirectory(s.Root, parent, true); err != nil {
			return err
		}
		dst := filepath.Join(parent, "runner")
		if _, err := os.Lstat(dst); err == nil {
			return fmt.Errorf("conflicting Runner state for session %s", member.SessionID)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sandboxes) containerArgs(v environment.Descriptor) ([]string, error) {
	if !uuidPattern.MatchString(v.WorkspaceID) || !uuidPattern.MatchString(v.ID) || !uuidPattern.MatchString(v.EngineID) || v.Generation < 1 {
		return nil, errors.New("invalid environment owner")
	}
	if v.ConversationID != "" {
		if !uuidPattern.MatchString(v.ConversationID) || v.TaskID != "" || v.TaskSpaceID != "" || v.SessionID != "" || v.LegacyTaskDirectory {
			return nil, errors.New("invalid conversation owner")
		}
	} else if !uuidPattern.MatchString(v.TaskID) || !uuidPattern.MatchString(v.TaskSpaceID) || (!uuidPattern.MatchString(v.SessionID) && !(v.LegacyTaskDirectory && v.Lifecycle == "archived" && v.SessionID == "")) {
		return nil, errors.New("invalid task owner")
	}
	contextRoot, err := nodeDirectory("context")
	if err != nil {
		return nil, err
	}
	project := environment.ProjectDir(s.Root, v.WorkspaceID, v.ConversationID, v.TaskID, v.SessionID, v.LegacyTaskDirectory)
	workspace := filepath.Join(s.Root, "workspaces", v.WorkspaceID)
	contextDir := filepath.Join(contextRoot, environment.ProjectName(v.ConversationID, v.TaskID, v.SessionID, v.LegacyTaskDirectory))
	state := scopedSessions(workspace, v.ID)
	args := []string{"create", "--name", instanceName(v), "--rm", "--interactive", "--pull=never",
		"--label", environmentLabel + "=" + v.ID, "--label", engineLabel + "=" + v.EngineID, "--label", generationLabel + "=" + strconv.FormatInt(v.Generation, 10),
		"--userns=keep-id:uid=1000,gid=1000", "--user=1000:1000", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--read-only", "--http-proxy=false", "--pid=private", "--ipc=private", "--network=private",
		"--ulimit=nproc=256:256", "--env=HOME=/tmp", "--env=PATH=/opt/office/bin:/usr/local/bin:/usr/bin:/bin",
		"--publish", "127.0.0.1::" + environment.ContainerPort, "--entrypoint", environment.RunnerBinary}
	for _, m := range []struct {
		root, source, target, access string
		create                       bool
	}{
		{s.Root, project, project, "rw", !v.Restore},
		{s.Root, state, filepath.Join(workspace, "sessions"), "rw", !v.Restore},
		{s.Root, filepath.Join(s.Root, "official", "skills"), filepath.Join(s.Root, "official", "skills"), "ro", true},
		{s.Root, filepath.Join(workspace, "skills"), filepath.Join(workspace, "skills"), "ro", true},
		{contextRoot, contextDir, contextDir, "ro", true},
	} {
		if strings.Contains(m.source, ":") || strings.Contains(m.target, ":") {
			return nil, errors.New("colon in a Podman bind path")
		}
		if err = mountDirectory(m.root, m.source, m.create); err != nil {
			return nil, err
		}
		args = append(args, "--volume", m.source+":"+m.target+":"+m.access+",nosuid,nodev")
	}
	if err := s.prepareRunnerState(v); err != nil {
		return nil, err
	}
	return append(args, s.Podman.imageID, "--config", "-"), nil
}
