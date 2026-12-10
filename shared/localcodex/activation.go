package localcodex

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"
)

const ActivationEnv = "KIKO_LOCAL_CODEX_ACTIVATION_DIR"

var (
	ErrLoginRequired    = errors.New("host Codex sign-in is required")
	ErrCLIMissing       = errors.New("host Codex CLI is missing")
	ErrStartFailed      = errors.New("host Codex App Server did not start")
	ErrAuthNotShareable = errors.New("host Codex login cannot be reused safely")
)

// AwaitConnection is used only for explicitly managed local host launches.
// A new runtime turn may wake the host but never activate a different offer.
// The Backend's authenticated model test remains the only way to verify one.
func AwaitConnection(ctx context.Context, connectionDir, activationDir string, verifiedOnly bool) (Connection, error) {
	var verified Connection
	if verifiedOnly {
		root, err := openDirectory(connectionDir)
		if err != nil {
			return Connection{}, err
		}
		verified, err = read(root, ActiveFile)
		_ = root.Close()
		if err != nil {
			return Connection{}, err
		}
	}
	readOffer := func() (Connection, error) {
		offer, err := Offered(connectionDir)
		if err == nil && verifiedOnly && offer != verified {
			return Connection{}, ErrInvalid
		}
		return offer, err
	}
	offer, err := readOffer()
	if err == nil && appServerReady(ctx, offer) {
		return offer, nil
	}
	if ctx.Err() != nil {
		return Connection{}, ctx.Err()
	}
	if errors.Is(err, ErrInvalid) {
		return Connection{}, err
	}
	root, err := openDirectory(activationDir)
	if err != nil {
		return Connection{}, err
	}
	defer func() { _ = root.Close() }()
	if !activationMarker(root, "enabled", 0) {
		return Connection{}, ErrUnavailable
	}
	if err = activationFailure(root); err != nil {
		return Connection{}, err
	}
	// Fixed, empty and coalesced. No client input, address or secret crosses
	// from either container into the host launcher.
	if !activationMarker(root, "starting", 0) {
		request, e := root.OpenFile("requested", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			_ = request.Close()
		} else if !errors.Is(e, os.ErrExist) {
			return Connection{}, ErrUnavailable
		}
	}
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-wait.Done():
			return Connection{}, ErrStartFailed
		case <-ticker.C:
			offer, err = readOffer()
			if err == nil && appServerReady(wait, offer) {
				return offer, nil
			}
			if errors.Is(err, ErrInvalid) {
				return Connection{}, err
			}
			if !activationMarker(root, "enabled", 0) {
				return Connection{}, ErrUnavailable
			}
			if err = activationFailure(root); err != nil {
				return Connection{}, err
			}
		}
	}
}

func activationMarker(root *os.Root, name string, maxAge time.Duration) bool {
	info, err := root.Lstat(name)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700 &&
		(maxAge == 0 || time.Since(info.ModTime()) < maxAge)
}

func activationFailure(root *os.Root) error {
	const cooldown = 5 * time.Second
	switch {
	case activationMarker(root, "login-required", cooldown):
		return ErrLoginRequired
	case activationMarker(root, "cli-missing", cooldown):
		return ErrCLIMissing
	case activationMarker(root, "auth-not-shareable", cooldown):
		return ErrAuthNotShareable
	case activationMarker(root, "failed", cooldown):
		return ErrStartFailed
	}
	return nil
}

var readyClient = &http.Client{
	Timeout: 350 * time.Millisecond,
	// No proxy, redirects or credentials for this deployment-only check.
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func appServerReady(ctx context.Context, offer Connection) bool {
	u, err := Parse(offer)
	if err != nil {
		return false
	}
	if u.Scheme == "wss" {
		u.Scheme = "https"
	} else {
		u.Scheme = "http"
	}
	u.Path = "/readyz"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false
	}
	response, err := readyClient.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK || response.StatusCode == http.StatusNoContent
}
