// Package xiaohongshu implements KIKO's private HTTP adapter for an isolated
// xiaohongshu-mcp instance. It does not use the upstream MCP protocol.
package xiaohongshu

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUpstream = errors.New("xiaohongshu service unavailable")

// Client targets a deployment-controlled origin, never a URL supplied by an
// employee, browser, or model. Do not use this client as a general URL proxy.
type Client struct {
	origin string
	token  string
	http   *http.Client
}

func NewClient(origin, token string) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Opaque != "" || strings.TrimSpace(token) == "" ||
		strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("invalid xiaohongshu service configuration")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &Client{
		origin: u.Scheme + "://" + u.Host,
		token:  token,
		http: &http.Client{
			Transport:     tr,
			Timeout:       25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type Account struct {
	LoggedIn bool   `json:"is_logged_in"`
	Name     string `json:"username,omitempty"`
	ID       string `json:"user_id,omitempty"`
}

// Verified reports whether the provider resolved an identity, not just a session.
func (a Account) Verified() bool {
	return a.LoggedIn && strings.TrimSpace(a.ID) != ""
}

type QRCode struct {
	Account
	Image            string `json:"img,omitempty"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
}

func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

func (c *Client) Account(ctx context.Context) (Account, error) {
	return read[Account](ctx, c, "/api/v1/login/status")
}

// NewQRCode starts an upstream scan. Callers must not poll this method: a new
// request cancels the previous scan on the same instance. Poll Account instead.
func (c *Client) NewQRCode(ctx context.Context) (QRCode, error) {
	result, err := read[struct {
		Account
		Image   string          `json:"img"`
		Timeout json.RawMessage `json:"timeout"`
	}](ctx, c, "/api/v1/login/qrcode")
	if err != nil || result.LoggedIn {
		return QRCode{Account: result.Account}, err
	}
	raw, ok := strings.CutPrefix(result.Image, "data:image/png;base64,")
	if !ok || len(raw) > 1<<20 {
		return QRCode{}, ErrUpstream
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) < 8 || string(decoded[:8]) != "\x89PNG\r\n\x1a\n" {
		return QRCode{}, ErrUpstream
	}
	seconds, err := qrSeconds(result.Timeout)
	if err != nil {
		return QRCode{}, err
	}
	return QRCode{Image: result.Image, ExpiresInSeconds: seconds}, nil
}

func qrSeconds(raw json.RawMessage) (int, error) {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		value = string(raw)
	}
	seconds, err := strconv.Atoi(value)
	if err != nil {
		d, e := time.ParseDuration(value)
		if e != nil || d%time.Second != 0 || d <= 0 || d > 10*time.Minute {
			return 0, ErrUpstream
		}
		seconds = int(d / time.Second)
	}
	if seconds < 1 || seconds > 600 {
		return 0, ErrUpstream
	}
	return seconds, nil
}

func read[T any](ctx context.Context, c *Client, path string) (T, error) {
	var zero T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+path, nil)
	if err != nil {
		return zero, ErrUpstream
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, ErrUpstream
	}
	defer resp.Body.Close() //nolint:errcheck // The response is read-only.
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("%w (HTTP %d)", ErrUpstream, resp.StatusCode)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return zero, ErrUpstream
	}
	var result struct {
		Success bool `json:"success"`
		Data    *T   `json:"data"`
	}
	if json.Unmarshal(data, &result) != nil || !result.Success || result.Data == nil {
		return zero, ErrUpstream
	}
	return *result.Data, nil
}
