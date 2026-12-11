package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Node-local context and process files stay outside the durable storage root.
func nodeDirectory(name string) (string, error) {
	key := "KIKO_CONTEXT_ROOT"
	if name == "temp" {
		key = "KIKO_RUNTIME_TEMP_ROOT"
	}
	dir := os.Getenv(key)
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(cache, "Kiko", name)
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New(key + " must be absolute")
	}
	return dir, os.MkdirAll(dir, 0700)
}

// ValidateNodeRoots prevents cleanup of a node-local directory from deleting
// durable Session state or the other node-local tree.
func ValidateNodeRoots(storage string) error {
	roots := []string{storage}
	for _, kind := range []string{"temp", "context"} {
		dir, err := nodeDirectory(kind)
		if err != nil {
			return err
		}
		roots = append(roots, dir)
	}
	for i, path := range roots {
		dir, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		roots[i] = dir
		for _, prior := range roots[:i] {
			rel, err := filepath.Rel(prior, dir)
			if err != nil {
				return err
			}
			back, err := filepath.Rel(dir, prior)
			if err != nil {
				return err
			}
			if filepath.IsLocal(rel) || filepath.IsLocal(back) {
				return errors.New("durable storage, node context and runtime temp roots must be disjoint")
			}
		}
	}
	return nil
}

func sessionNodePath(kind, id string) (string, error) {
	if !uuidPattern.MatchString(id) {
		return "", errors.New("invalid Session ID")
	}
	root, err := nodeDirectory(kind)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, id), nil
}

func ensurePrivateDir(path string) error {
	if err := os.Mkdir(path, 0700); !errors.Is(err, os.ErrExist) {
		return err
	}
	return requirePrivateDir(path)
}

func requirePrivateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm() != 0700 || !ok || int(owner.Uid) != os.Geteuid() {
		return errors.New("unsafe Session directory")
	}
	return nil
}

// Keep the existing Pi layout and use the same KIKO execution-session
// directory for CX records. Native CX history still belongs to App Server.
func sessionDataDirectory(root, workspaceID, sessionID string) string {
	return filepath.Join(root, "workspaces", workspaceID, "sessions", sessionID)
}

type codexSessionDirectories struct {
	work, record string
}

func prepareCodexSessionDirectories(root, workspaceID, sessionID string, local, onHost bool) (codexSessionDirectories, error) {
	var dirs codexSessionDirectories
	if !filepath.IsAbs(root) || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sessionID) {
		return dirs, errors.New("invalid Codex workspace or Session path")
	}
	dataRoot, workspaces := root, filepath.Join(root, "workspaces")
	engineRoot := root
	var hostRoot string
	if local {
		hostRoot = os.Getenv("KIKO_LOCAL_CODEX_DATA_ROOT")
		if hostRoot == "" && !onHost {
			home, err := os.UserHomeDir()
			if err != nil {
				return dirs, err
			}
			hostRoot = filepath.Join(home, ".kiko-codex")
		}
		if onHost {
			engineRoot = os.Getenv("KIKO_ENGINE_DATA_HOST_ROOT")
		}
		if err := validateSeparateCodexRoots(engineRoot, hostRoot); err != nil {
			return dirs, err
		}
		dataRoot, workspaces = hostRoot, filepath.Join(hostRoot, "workspaces")
		if onHost {
			// The Engine can create host session directories but never mounts
			// its Codex Home, which is a sibling of this workspace subtree.
			workspaces = os.Getenv("KIKO_LOCAL_CODEX_WORKSPACES_MOUNT")
			if !filepath.IsAbs(workspaces) || requirePrivateDir(workspaces) != nil {
				return dirs, errors.New("host Codex requires its private workspaces mount")
			}
		} else if err := requirePrivateDir(hostRoot); err != nil {
			return dirs, errors.New("host Codex data root must exist and be private")
		}
	}
	// Pi, Runner and CX are siblings. Do not loosen parent modes or follow links.
	current := workspaces
	for _, part := range []string{"", workspaceID, "sessions", sessionID} {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return dirs, err
		}
		if info, err := os.Lstat(current); err != nil || !info.IsDir() {
			return dirs, errors.New("unsafe Codex Session parent directory")
		}
	}
	dirs.record = filepath.Join(current, "cx")
	if err := ensurePrivateDir(dirs.record); err != nil {
		return dirs, err
	}
	if local {
		if cwdRoot, mount := os.Getenv("KIKO_LOCAL_CODEX_CWD_HOST_ROOT"), os.Getenv("KIKO_LOCAL_CODEX_CWD_MOUNT"); cwdRoot != "" || mount != "" {
			var err error
			dirs.work, err = prepareLocalCodexCWD(engineRoot, cwdRoot, mount, workspaceID, sessionID, onHost)
			return dirs, err
		}
		// Manually configured App Servers that do not opt in to a separate cwd
		// root keep their existing layout.
		dirs.work = filepath.Join(dirs.record, "work")
		if err := ensurePrivateDir(dirs.work); err != nil {
			return dirs, err
		}
		if onHost {
			dirs.work = filepath.Join(sessionDataDirectory(dataRoot, workspaceID, sessionID), "cx", "work")
		}
		return dirs, nil
	}
	// Built-in Pi and API CX use the same node-local working path convention.
	session, err := sessionNodePath("temp", sessionID)
	if err != nil {
		return dirs, err
	}
	if err := ensurePrivateDir(session); err != nil {
		return dirs, err
	}
	dirs.work = filepath.Join(session, "work")
	return dirs, ensurePrivateDir(dirs.work)
}

// Only the work directory is reused across managed checkouts. The App Server
// home, connection files and CX session record still use their original roots.
func prepareLocalCodexCWD(engineRoot, hostRoot, mount, workspaceID, sessionID string, onHost bool) (string, error) {
	if err := validateSeparateCodexRoots(engineRoot, hostRoot); err != nil {
		return "", err
	}
	dir := hostRoot
	if onHost {
		dir = mount
	}
	if !filepath.IsAbs(dir) || requirePrivateDir(dir) != nil {
		return "", errors.New("host Codex requires its private working directory root")
	}
	for _, part := range []string{workspaceID, sessionID, "work"} {
		dir = filepath.Join(dir, part)
		if err := ensurePrivateDir(dir); err != nil {
			return "", err
		}
	}
	return filepath.Join(hostRoot, workspaceID, sessionID, "work"), nil
}

func validateSeparateCodexRoots(engineRoot, hostRoot string) error {
	if !filepath.IsAbs(engineRoot) || !filepath.IsAbs(hostRoot) {
		return errors.New("Codex requires absolute Engine and host Codex data roots")
	}
	if rel, err := filepath.Rel(engineRoot, hostRoot); err != nil || filepath.IsLocal(rel) {
		return errors.New("Host Codex data root must be outside the Engine data root")
	}
	if rel, err := filepath.Rel(hostRoot, engineRoot); err != nil || filepath.IsLocal(rel) {
		return errors.New("Engine data root must be outside the Host Codex data root")
	}
	return nil
}
