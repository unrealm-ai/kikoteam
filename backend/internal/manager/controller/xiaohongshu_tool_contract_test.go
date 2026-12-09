package controller

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func requireXiaohongshuWireSchema[T any](t *testing.T, tool *sdk.Tool) {
	t.Helper()
	// Before the migration the MCP SDK inferred this exact input from T.
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{})
	if err != nil {
		t.Fatal(err)
	}
	decode := func(v any) any {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	if got, want := decode(tool.InputSchema), decode(schema); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s input changed: got %v, want %v", tool.Name, got, want)
	}
}

func TestXiaohongshuMovedContractsPreserveToolInputs(t *testing.T) {
	requireXiaohongshuWireSchema[struct{}](t, xiaohongshuListAccountsTool)
	requireXiaohongshuWireSchema[xiaohongshuCommentInput](t, xiaohongshuPostCommentTool)
	requireXiaohongshuWireSchema[xiaohongshuPublishInput](t, xiaohongshuPublishNoteTool)
}

type xhsContractDispatch struct {
	manager.EngineStore
	*xhsDispatchFixture
}

func TestXiaohongshuStandaloneContractsKeepRuntimeBoundaries(t *testing.T) {
	for _, conversation := range []string{"", manager.NewID()} {
		t.Run("conversation="+conversation, func(t *testing.T) {
			fixture := &xhsDispatchFixture{}
			writer := &xhsWriteFixture{}
			s := &Server{Engines: xhsContractDispatch{xhsDispatchFixture: fixture}, XiaohongshuRuntime: writer, Service: &manager.Service{}}
			m := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
			s.registerXiaohongshuActions(m, manager.HarnessConfig{ConversationID: conversation}, manager.HumanRuntimeScope{},
				[]platform.XiaohongshuBinding{{ID: manager.NewID(), AccountID: "test-account"}})
			a, b := sdk.NewInMemoryTransports()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server, err := m.Connect(ctx, a, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = server.Close() }()
			client, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			list, err := client.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tool := range list.Tools {
				names = append(names, tool.Name)
			}
			want := []string{"post_comment"}
			if conversation != "" {
				want = append(want, "publish_note")
			}
			if !slices.Equal(names, want) {
				t.Fatalf("advertised tools: %v, want %v", names, want)
			}
			result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "post_comment", Arguments: map[string]string{
				"note_url": "https://www.xiaohongshu.com/explore/123456789012345678901234?xsec_token=fixture-token",
				"text":     "合成测试，仅生成提案",
			}})
			if err != nil || result.IsError || fixture.next.Status != "proposed" || writer.sends != 0 {
				t.Fatalf("MCP did not produce an inert proposal: %#v %v", result, err)
			}
			if strings.Contains(fixture.next.Review, "fixture-token") {
				t.Fatal("proposal exposed the source URL's token")
			}
		})
	}
}
