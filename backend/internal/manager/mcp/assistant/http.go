// Package assistant binds an internal MCP transport to the actual running input.
package assistant

import (
	"context"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/discovery"
	ms "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	ps "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type Engine interface {
	HarnessConfig(context.Context, string, string, string, int64, string) (ms.HarnessConfig, string, error)
}

type Allow func(context.Context, string, string, string, string, *ps.ExecutionCapabilities) (bool, error)

func scope(secret, input, family string) string {
	return "kiko-assistant:" + family + ":" + input + ":" + secret
}

func Token(secret, input, family string, id ms.DelegationIdentity) (string, error) {
	return ms.SignDelegation(scope(secret, input, family), id)
}

// PlatformToken binds the tool catalogue to the profile chosen by Manager
// for this input. Both profiles still require live authorization for calls.
func PlatformToken(secret, input string, id ms.DelegationIdentity, full bool) (string, error) {
	profile := "ordinary"
	if full {
		profile = "full"
	}
	token, err := Token(secret, input, "platform:"+profile, id)
	if err != nil {
		return "", err
	}
	return profile + "." + token, nil
}

func verifyToken(secret, input, family, token string, profiles bool) (ms.DelegationIdentity, string, error) {
	if profiles {
		if profile, signed, ok := strings.Cut(token, "."); ok && (profile == "ordinary" || profile == "full") {
			id, err := ms.VerifyDelegation(scope(secret, input, family+":"+profile), signed)
			return id, profile, err
		}
	}
	id, err := ms.VerifyDelegation(scope(secret, input, family), token)
	return id, "", err
}

type configKey struct{}
type catalogueProfileKey struct{}

func Config(ctx context.Context) ms.HarnessConfig {
	v, _ := ctx.Value(configKey{}).(ms.HarnessConfig)
	return v
}

func Mount(mux *http.ServeMux, engine Engine, allow Allow, secret, family, mode string, server *sdk.Server) {
	mount(mux, engine, secret, family, mode, func(ctx context.Context, cfg ms.HarnessConfig, actor string, _ ms.DelegationIdentity) (context.Context, bool) {
		if cfg.Configuration.Capabilities == nil {
			return ctx, false
		}
		ok, err := allow(cfg.ExecutionContext(ctx), cfg.WorkspaceID, actor, cfg.AgentID, family, cfg.Configuration.Capabilities)
		return ctx, err == nil && ok
	}, func(*http.Request) *sdk.Server { return server }, false)
}

func MountPlatform(mux *http.ServeMux, engine Engine, secret string, assistant, ordinary *sdk.Server) {
	mount(mux, engine, secret, "platform", "task", func(ctx context.Context, cfg ms.HarnessConfig, actor string, id ms.DelegationIdentity) (context.Context, bool) {
		caller := ps.EmployeeManagementCaller{Workspace: cfg.WorkspaceID, Actor: actor, Employee: cfg.AgentID, Input: cfg.InputID, Channel: cfg.ChannelPrincipalID != nil,
			Session: id.SessionID, Engine: id.EngineID, Assignment: id.AssignmentID, Generation: id.Generation}
		return ps.WithEmployeeManagement(ctx, caller), cfg.EmployeeManagementEligible && actor != ""
	}, func(r *http.Request) *sdk.Server {
		switch r.Context().Value(catalogueProfileKey{}) {
		case "full":
			return assistant
		case "ordinary":
			return ordinary
		}
		cfg := Config(r.Context())
		if cfg.KikoAssistant && cfg.ChannelPrincipalID == nil {
			return assistant
		}
		return ordinary
	}, true)
}

type authorize func(context.Context, ms.HarnessConfig, string, ms.DelegationIdentity) (context.Context, bool)

func mount(mux *http.ServeMux, engine Engine, secret, family, mode string, auth authorize, selectServer func(*http.Request) *sdk.Server, profiles bool) {
	transport := sdk.NewStreamableHTTPHandler(selectServer, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux.HandleFunc("/mcp/assistant/"+family, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		input := r.Header.Get("X-Kiko-Assistant-Input")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if len(secret) < 32 || !ms.ValidID(input) || !bearer || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id, profile, err := verifyToken(secret, input, family, token, profiles)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if profile != "" {
			metadataOnly, err := discovery.Normalize(w, r, 64<<10)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if metadataOnly {
				transport.ServeHTTP(w, r.WithContext(context.WithValue(ctx, catalogueProfileKey{}, profile)))
				return
			}
		}
		cfg, actor, err := engine.HarnessConfig(ctx, id.EngineID, id.SessionID, id.AssignmentID, id.Generation, input)
		allowedMode := cfg.Mode == mode || (mode == "task" && cfg.EmployeeResourcesAllowed())
		full := cfg.KikoAssistant && cfg.ChannelPrincipalID == nil
		if err != nil || !allowedMode || cfg.ReportOnly || cfg.ConfirmationOnly ||
			(profile != "" && (profile == "full") != full) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ctx, ok := auth(ctx, cfg, actor, id)
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		transport.ServeHTTP(w, r.WithContext(context.WithValue(ctx, configKey{}, cfg)))
	})
}
