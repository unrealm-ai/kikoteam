// Package runner manages an Environment and its per-Session builtin processes.
package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/unrealm-ai/kikoteam/contracts/environment"
)

type Config = environment.Launch
type scope environment.Descriptor
type sessionScope = environment.Session

func uuid() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func token() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}
func validID(v string) bool {
	if len(v) != 36 {
		return false
	}
	for i, c := range v {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if (c < 'a' || c > 'f') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
func load(path string) (Config, error) {
	var c Config
	if path == "-" {
		// Consume one bootstrap message before starting tools; the stream is private
		// to the trusted Engine and contains no platform-wide credential.
		return decodeConfig(io.LimitReader(os.Stdin, 65536))
	}
	info, err := os.Stat(path)
	if err != nil {
		return c, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return c, errors.New("configuration must be private")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	return decodeConfig(bytes.NewReader(b))
}
func decodeConfig(reader io.Reader) (Config, error) {
	var c Config
	d := json.NewDecoder(reader)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	id, err := environment.ResolveID(c.EnvironmentID, c.LegacyID)
	if err != nil {
		return c, err
	}
	c.EnvironmentID = id
	u, err := url.Parse(c.BackendURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || !validID(c.EnvironmentID) || !validID(c.EngineID) || len(c.ConfigToken) < 32 || len(c.ManagementToken) < 32 || !filepath.IsAbs(c.Root) || !filepath.IsAbs(c.Builtin) {
		return c, errors.New("invalid Runner configuration")
	}
	return c, nil
}

var errScopeReleased = errors.New("environment scope released")

func (s *server) fetch(ctx context.Context) (scope, error) {
	var v scope
	address := s.config.BackendURL + "/api/internal/v1/sandbox-instances/" + s.config.EnvironmentID + "/config?engine_id=" + s.config.EngineID
	if s.config.InstanceGeneration > 0 {
		address += "&instance_generation=" + strconv.FormatInt(s.config.InstanceGeneration, 10)
	}
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return v, err
	}
	r.Header.Set("Authorization", "Bearer "+s.config.ConfigToken)
	res, err := s.backend.Do(r)
	if err != nil {
		return v, err
	}
	defer func() { _ = res.Body.Close() }() //nolint:errcheck // Decode reports read errors; body is bounded.
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusUnauthorized {
		return v, errScopeReleased
	}
	if res.StatusCode != 200 {
		return v, fmt.Errorf("configuration HTTP %d", res.StatusCode)
	}
	var descriptor environment.Descriptor
	if err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&descriptor); err != nil {
		return v, err
	}
	v = scope(descriptor)
	if v.ID != s.config.EnvironmentID || v.EngineID != s.config.EngineID || (s.config.InstanceGeneration > 0 && v.Generation != s.config.InstanceGeneration) || !validID(v.WorkspaceID) || !validID(v.AgentID) || !v.validOwner() {
		return v, errors.New("configuration scope mismatch")
	}
	if s.scope.ID != "" && !s.scope.sameOwner(v) {
		return v, errors.New("configuration owner changed")
	}
	if err := v.validateSessions(); err != nil {
		return v, err
	}
	return v, nil
}
func writePrivate(path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", b, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func runtimeEnvironment(temp string) []string {
	out := []string{"TMPDIR=" + temp}
	for _, key := range []string{"PATH", "HOME", "LANG", "LC_ALL", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_PATH"} {
		if v, ok := os.LookupEnv(key); ok {
			out = append(out, key+"="+v)
		}
	}
	return out
}
func deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
}
