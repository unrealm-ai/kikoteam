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
	// Verify structural wire compatibility against the Go input struct while
	// allowing authored field descriptions and cross-model non-null array types.
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var normalize func(any) any
	normalize = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(x))
			for k, val := range x {
				if k == "description" {
					continue
				}
				if k == "type" {
					if arr, ok := val.([]any); ok && len(arr) == 2 && arr[0] == "null" {
						out[k] = arr[1]
						continue
					}
				}
				out[k] = normalize(val)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, val := range x {
				out[i] = normalize(val)
			}
			return out
		default:
			return v
		}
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
		return normalize(decoded)
	}
	if got, want := decode(tool.InputSchema), decode(schema); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s input changed: got %v, want %v", tool.Name, got, want)
	}
}

func TestXiaohongshuMovedContractsPreserveToolInputs(t *testing.T) {
	requireXiaohongshuWireSchema[struct{}](t, xiaohongshuListAccountsTool)
	requireXiaohongshuWireSchema[xhsProposeCommentInput](t, xiaohongshuProposeCommentTool)
	requireXiaohongshuWireSchema[xhsSubmitProposalInput](t, xiaohongshuSubmitCommentTool)
	requireXiaohongshuWireSchema[xhsProposeNoteInput](t, xiaohongshuProposeNoteTool)
	requireXiaohongshuWireSchema[xhsSubmitProposalInput](t, xiaohongshuSubmitNoteTool)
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
			want := []string{"xhs_propose_comment", "xhs_submit_comment"}
			if conversation != "" {
				want = append(want, "xhs_propose_note", "xhs_submit_note")
			}
			slices.Sort(names)
			slices.Sort(want)
			if !slices.Equal(names, want) {
				t.Fatalf("advertised tools: %v, want %v", names, want)
			}
			result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "xhs_propose_comment", Arguments: map[string]string{
				"note_url": "https://www.xiaohongshu.com/explore/123456789012345678901234?xsec_token=fixture-token",
				"text":     "合成测试，仅生成提案",
			}})
			if err != nil || result.IsError || fixture.next.Status != "proposed" || writer.sends != 0 {
				t.Fatalf("MCP did not produce an inert proposal: %#v %v", result, err)
			}
			if strings.Contains(fixture.next.Review, "fixture-token") {
				t.Fatal("proposal exposed the source URL's token")
			}
			// Submitting extra content fields to xhs_submit_comment must be rejected by schema.
			rejected, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "xhs_submit_comment", Arguments: map[string]string{
				"proposal_id": fixture.next.ID,
				"text":        "tampered",
			}})
			if err == nil && (rejected == nil || !rejected.IsError) || writer.sends != 0 {
				t.Fatalf("xhs_submit_comment accepted extra content field: %#v %v", rejected, err)
			}
			// Valid submission dispatches the proposal once.
			submitted, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "xhs_submit_comment", Arguments: map[string]string{
				"proposal_id": fixture.next.ID,
			}})
			if err != nil || submitted.IsError || writer.sends != 1 {
				t.Fatalf("xhs_submit_comment did not dispatch valid proposal: %#v %v", submitted, err)
			}
		})
	}
}
