package workitems

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// The conversation catalogue can serve public schemas without a work bearer.
// It never enters a tool handler, even when the client sets profile explicitly.
func stableChatWorkCatalog(normal http.Handler, server *sdk.Server, secret string, cards bool) http.Handler {
	discovery := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("profile") != "conversation" || len(r.Header.Values("Authorization")) != 0 {
			normal.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		grant, err := service.VerifyChatToolCatalog(secret, r.Header.Get("X-Kiko-Catalog-Input"), r.Header.Get("X-Kiko-Chat-Catalog"))
		if err != nil || !grant.Fixed || grant.Family != service.ChatToolCatalogDelegation || cards && !grant.TaskCards ||
			r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		var request struct{ Method string }
		if err != nil || json.Unmarshal(body, &request) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch request.Method {
		case "initialize", "notifications/initialized", "tools/list", "ping":
			r.Body = io.NopCloser(bytes.NewReader(body))
			discovery.ServeHTTP(w, r)
		default:
			http.Error(w, "input authorization required", http.StatusForbidden)
		}
	})
}
