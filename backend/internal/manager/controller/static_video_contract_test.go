package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/videogen"
)

type videoSchemaEngine struct {
	manager.EngineStore
	cfg manager.HarnessConfig
}

func (s *videoSchemaEngine) HarnessConfig(context.Context, string, string, string, int64, string) (manager.HarnessConfig, string, error) {
	return s.cfg, "", nil
}

func TestVideoSchemaIsFixedByAgentModeNotCardState(t *testing.T) {
	const secret = "static video MCP fixture token signing key"
	id := manager.DelegationIdentity{SessionID: manager.NewID(), EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	plugin := platform.CatalogID("plugin", videogen.Key)
	token, err := signRelay(secret, plugin, manager.NewID(), id)
	if err != nil {
		t.Fatal(err)
	}
	engines := &videoSchemaEngine{cfg: manager.HarnessConfig{
		Mode: "chat", ChatExecution: true,
		Configuration: manager.Configuration{Capabilities: &platform.ExecutionCapabilities{
			DefaultPlugins: []platform.DefaultPluginPin{{
				PluginID: plugin, Handler: "video_generation", VersionID: manager.NewID(),
				// A prior immutable plugin pin is still accepted.
				Tools: []platform.MCPTool{{Name: "generate_video", Description: "prior pin", InputSchema: json.RawMessage(`{"type":"object"}`)}},
			}},
		}},
	}}
	server := &Server{Engines: engines, Videos: &videogen.Service{}, EngineToken: secret}
	post := func(method, args string) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + args + `}`
		req := httptest.NewRequest(http.MethodPost, "/mcp/platform-plugins/video-generation", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.videoMCP(rec, req)
		return rec
	}
	list := func() []byte {
		t.Helper()
		res := post("tools/list", "{}")
		var payload struct{ Result sdk.ListToolsResult }
		if err := json.Unmarshal(res.Body.Bytes(), &payload); res.Code != 200 || err != nil || len(payload.Result.Tools) != 1 {
			t.Fatalf("invalid video catalog: %d %s", res.Code, res.Body)
		}
		raw, err := json.Marshal(payload.Result.Tools[0].InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	chat := list()
	if !bytes.Contains(chat, []byte(`"task_id":`)) {
		t.Fatal("main dialogue lost its optional task selector")
	}
	engines.cfg.CardEnabled = true
	if !bytes.Equal(chat, list()) {
		t.Fatal("card availability changed chat's input schema")
	}
	engines.cfg.CardEnabled = false
	args := `{"name":"generate_video","arguments":{"prompt":"Sapphire cup","request_key":"fixture","task_id":"` + manager.NewID() + `"}}`
	if r := post("tools/call", args); r.Code != 200 || !strings.Contains(r.Body.String(), "card_changed") {
		t.Fatalf("unauthorized card binding reached generation: %d %s", r.Code, r.Body)
	}
	engines.cfg.Mode = "task"
	task := list()
	if bytes.Contains(task, []byte(`"task_id":`)) {
		t.Fatal("task Agent still gets task_id")
	}
	engines.cfg.CardEnabled = true
	if !bytes.Equal(task, list()) {
		t.Fatal("card availability changed task's input schema")
	}
	if r := post("tools/call", args); !strings.Contains(r.Body.String(), "task_id") || !strings.Contains(r.Body.String(), `"isError":true`) {
		t.Fatalf("task Agent's injected task_id was not rejected: %d %s", r.Code, r.Body)
	}
}
