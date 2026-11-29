package xiaohongshu

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"time"
)

var runtimeEmployee = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// RuntimeClient connects KIKO to its private employee runtime broker, not to
// the upstream provider. The caller must authorize and resolve the employee
// against the active workspace before passing its canonical ID here.
type RuntimeClient struct{ transport *Client }

func NewRuntimeClient(origin, token string) (*RuntimeClient, error) {
	c, err := NewClient(origin, token)
	if err != nil {
		return nil, err
	}
	// A cold start may involve both container readiness and QR generation.
	c.http.Timeout = 65 * time.Second
	return &RuntimeClient{transport: c}, nil
}

func (c *RuntimeClient) CloseIdleConnections() { c.transport.CloseIdleConnections() }

func (c *RuntimeClient) Account(ctx context.Context, employee string) (Account, error) {
	return runtimeRequest[Account](ctx, c, employee, http.MethodGet, "account")
}

type ScanPhase string

const (
	ScanWaiting   ScanPhase = "waiting_scan"
	ScanVerifying ScanPhase = "verifying_account"
	ScanReady     ScanPhase = "ready"
	ScanTimedOut  ScanPhase = "verification_timeout"
)

type ScanProgress struct {
	Phase ScanPhase `json:"phase"`
	Account
}

func (c *RuntimeClient) ScanProgress(ctx context.Context, id string, retry bool) (ScanProgress, error) {
	if retry {
		return runtimeRequest[ScanProgress](ctx, c, id, http.MethodPost, "scan-retry")
	}
	return runtimeRequest[ScanProgress](ctx, c, id, http.MethodGet, "scan-status")
}

// Scan starts a new scan for a fresh draft. Use ScanProgress during polling.
func (c *RuntimeClient) Scan(ctx context.Context, employee string) (QRCode, error) {
	return runtimeRequest[QRCode](ctx, c, employee, http.MethodPost, "scan")
}

func runtimeRequest[T any](ctx context.Context, c *RuntimeClient, employee, method, action string) (T, error) {
	var zero T
	if !runtimeEmployee.MatchString(employee) {
		return zero, ErrUpstream
	}
	req, err := http.NewRequestWithContext(ctx, method, c.transport.origin+"/v1/employees/"+employee+"/"+action, nil)
	if err != nil {
		return zero, ErrUpstream
	}
	req.Header.Set("Authorization", "Bearer "+c.transport.token)
	resp, err := c.transport.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, ErrUpstream
	}
	defer resp.Body.Close() //nolint:errcheck // The body is read-only.
	if resp.StatusCode != http.StatusOK {
		return zero, ErrUpstream
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return zero, ErrUpstream
	}
	var result *T
	if json.Unmarshal(body, &result) != nil || result == nil {
		return zero, ErrUpstream
	}
	return *result, nil
}
