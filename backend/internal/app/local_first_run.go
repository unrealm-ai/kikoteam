package app

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/config"
	mprepo "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/repository"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/repository"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func localFirstRunEnabled(origin, proxies string) bool {
	return service.LocalFirstRunEnabled(origin, proxies, os.Getenv("KIKO_LOCAL_FIRST_RUN"))
}

// LocalFirstRun runs from the local launcher, never from a browser request.
func LocalFirstRun(stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, "Unable to read local first-run configuration")
		return 1
	}
	if !localFirstRunEnabled(strings.TrimRight(cfg.Server.Origin, "/"), cfg.Server.TrustedProxies) {
		return 0
	}
	db, err := sql.Open("pgx", cfg.DSN)
	if err != nil {
		fmt.Fprintln(stderr, "Unable to connect to the local database for first-run setup")
		return 1
	}
	defer db.Close() //nolint:errcheck // This disposable command owns no long-running transaction.
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	auth := &repository.AuthStore{DB: db, InitCredits: mprepo.Signup}
	first := &service.LocalFirstRun{Store: &repository.LocalFirstRunStore{Auth: auth}}
	if probe, err := configuredLocalCodexProbe(); err == nil {
		first.Discovery, _ = probe.(service.LocalCodexDiscovery)
	}
	raw, err := first.Initialize(ctx)
	if err != nil {
		// Do not log the login token, DSN or raw provider error.
		fmt.Fprintln(stderr, "Unable to finish local first-run setup")
		if raw == "" {
			return 1
		}
	}
	if raw != "" {
		if _, err := fmt.Fprintln(stdout, raw); err != nil {
			return 1
		}
	}
	return 0
}
