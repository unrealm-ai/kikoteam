// Package localcodex owns the connection record shared by a trusted host
// launcher, Backend's model probe and Engine's local Codex client.
package localcodex

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	DirectoryEnv = "KIKO_LOCAL_CODEX_CONNECTION_DIR"
	AddressEnv   = "KIKO_LOCAL_CODEX_WS_URL"
	TokenEnv     = "KIKO_LOCAL_CODEX_WS_TOKEN"
	OfferedFile  = "app-server.env"
	ActiveFile   = ".env"
	maxRecord    = 8192
)

var (
	ErrInvalid     = errors.New("invalid local Codex connection configuration")
	ErrUnavailable = errors.New("local Codex connection has not been configured or verified")
)

type Connection struct {
	Address string
	Token   string
}

// IsHostAlias recognizes supported container-to-host Codex endpoints.
// Loopback is deliberately excluded: that App Server uses paths visible
// to the Engine without the host workspace mount.
func IsHostAlias(host string) bool {
	switch strings.ToLower(host) {
	case "host.docker.internal", "kiko-local-codex.invalid":
		return true
	default:
		return false
	}
}

// Parse restricts connections to the deployment host, never a model-supplied URL.
func Parse(c Connection) (*url.URL, error) {
	u, err := url.Parse(c.Address)
	if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		c.Token == "" || len(c.Token) > 4096 || strings.ContainsAny(c.Token, " \r\n\x00\t") {
		return nil, ErrInvalid
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && !IsHostAlias(host) && !net.ParseIP(host).IsLoopback() {
		return nil, ErrInvalid
	}
	return u, nil
}

func validateRecord(c Connection) error {
	u, err := Parse(c)
	if err != nil || (u.Path != "" && u.Path != "/") || u.Port() == "" || strings.ContainsAny(c.Address, " \r\n\t#'\x22$\\") {
		return ErrInvalid
	}
	for _, ch := range c.Token {
		if !(ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || strings.ContainsRune("-_.+=/", ch)) {
			return ErrInvalid
		}
	}
	return nil
}

func openDirectory(dir string) (*os.Root, error) {
	if !filepath.IsAbs(dir) {
		return nil, ErrInvalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrUnavailable
	}
	info, err := root.Stat(".")
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		_ = root.Close()
		return nil, ErrInvalid
	}
	return root, nil
}

func read(root *os.Root, name string) (Connection, error) {
	var c Connection
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return c, ErrUnavailable
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxRecord {
		return c, ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return c, ErrUnavailable
	}
	defer f.Close() //nolint:errcheck // Only reading.
	if opened, e := f.Stat(); e != nil || !os.SameFile(info, opened) {
		return c, ErrUnavailable
	}
	sc := bufio.NewScanner(io.LimitReader(f, maxRecord+1))
	seen := map[string]bool{}
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || seen[k] {
			return Connection{}, ErrInvalid
		}
		seen[k] = true
		switch k {
		case AddressEnv:
			c.Address = v
		case TokenEnv:
			c.Token = v
		default:
			return Connection{}, ErrInvalid
		}
	}
	if sc.Err() != nil {
		return Connection{}, ErrInvalid
	}
	return c, validateRecord(c)
}

// Offered is written by the host launcher, never the browser or the Backend.
func Offered(dir string) (Connection, error) {
	root, err := openDirectory(dir)
	if err != nil {
		return Connection{}, err
	}
	defer root.Close() //nolint:errcheck // No pending writes.
	return read(root, OfferedFile)
}

// Active returns only the exact pair last verified by Backend, and fails
// closed if the trusted launcher offer is missing or has since changed.
func Active(dir string) (Connection, error) {
	root, err := openDirectory(dir)
	if err != nil {
		return Connection{}, err
	}
	defer root.Close() //nolint:errcheck // No pending writes.
	current, err := read(root, OfferedFile)
	if err != nil {
		return Connection{}, err
	}
	active, err := read(root, ActiveFile)
	if err != nil {
		return Connection{}, err
	}
	if current != active {
		return Connection{}, ErrUnavailable
	}
	return active, nil
}

// Activate is called only after an authenticated probe completed successfully.
// Write only the dedicated .env, not other application/deployment settings.
func Activate(dir string, verified Connection) error {
	root, err := openDirectory(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // The file is synced explicitly.
	if current, e := read(root, OfferedFile); e != nil || current != verified {
		return ErrUnavailable
	}
	f, err := os.CreateTemp(dir, ".verify-*")
	if err != nil {
		return ErrUnavailable
	}
	name := filepath.Base(f.Name())
	defer func() { _ = root.Remove(name) }()
	_, writeErr := io.WriteString(f, AddressEnv+"="+verified.Address+"\n"+TokenEnv+"="+verified.Token+"\n")
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return ErrUnavailable
	}
	if current, e := read(root, OfferedFile); e != nil || current != verified {
		return ErrUnavailable
	}
	if err = root.Rename(name, ActiveFile); err != nil {
		return ErrUnavailable
	}
	return nil
}
