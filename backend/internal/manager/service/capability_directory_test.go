package service

import (
	"reflect"
	"strings"
	"testing"

	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestCapabilityDirectorySearchAndStableCursor(t *testing.T) {
	const secret = "directory-test-fixture-secret-12345678"
	scope := DelegationScope{WorkspaceID: NewID(), ActorID: NewID(), ConversationID: NewID(), AgentID: NewID()}
	dir := platform.CapabilityDirectory{
		Entries: []platform.CapabilityDescriptor{
			{Key: "account-a", Type: "mcp", Service: "Order API", Name: "lookup", Description: "查订单", Package: "售后"},
			{Key: "account-b", Type: "mcp", Service: "Order API", Name: "lookup", Description: "查订单", Package: "渠道订单"},
			{Key: "account-a", Type: "mcp", Service: "Order API", Name: "lookup", Description: "查订单", Package: "渠道订单"},
			{Key: "pinned-v1", Type: "skill", Name: "review", Description: "订单复核", Package: "销售"},
		},
		Unverified: []platform.CapabilityDescriptor{{Type: "mcp", Service: "Future MCP"}},
	}
	args := DelegationArgs{CapabilityType: "mcp", Keyword: "订 单"}
	query, err := newCapabilityQuery(secret, scope, args)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := query.page(dir)
	if err != nil || len(empty.Items) != 0 || !empty.HasUnverifiedMCPCatalogs || empty.Coverage != "registered_mcp_and_skills" {
		t.Fatalf("empty search must preserve uncertainty: %+v %v", empty, err)
	}
	args.Keyword, args.Limit = " ORDER api ", 1
	first := directoryTestPage(t, secret, scope, args, dir)
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("first page=%+v", first)
	}
	args.Cursor = *first.NextCursor
	scope.InputID = NewID() // Same caller can ask for the next page in a fresh turn.
	second := directoryTestPage(t, secret, scope, args, dir)
	if len(second.Items) != 1 || second.NextCursor != nil || reflect.DeepEqual(second.Items, first.Items) {
		t.Fatalf("different accounts must not merge: %+v %+v", first, second)
	}
	changedQuery := args
	changedQuery.Keyword = "different"
	if _, err := newCapabilityQuery(secret, scope, changedQuery); err == nil {
		t.Fatal("cursor reused with a different keyword")
	}
	revoked := directoryTestPage(t, secret, scope, args, platform.CapabilityDirectory{})
	if len(revoked.Items) != 0 || revoked.NextCursor != nil {
		t.Fatalf("old cursor retained revoked data: %+v", revoked)
	}
	scope.ActorID = NewID()
	if _, err := newCapabilityQuery(secret, scope, args); err == nil {
		t.Fatal("another actor reused the cursor")
	}
	args.Keyword, args.Cursor = "售后", ""
	byPack := directoryTestPage(t, secret, scope, args, dir)
	if len(byPack.Items) != 1 || len(byPack.Items[0].Packages) != 2 {
		t.Fatalf("matching by one package did not retain both authorized packages: %+v", byPack)
	}
	args.Keyword, args.CapabilityType = "订单", "skill"
	skill := directoryTestPage(t, secret, scope, args, dir)
	if len(skill.Items) != 1 || skill.Items[0].Service != "" || skill.HasUnverifiedMCPCatalogs {
		t.Fatalf("skill-only results=%+v", skill)
	}
	args.Keyword = strings.Repeat("词", 121)
	if _, err := newCapabilityQuery(secret, scope, args); err == nil {
		t.Fatal("oversized keyword accepted")
	}
}

func directoryTestPage(t *testing.T, secret string, scope DelegationScope, args DelegationArgs, dir platform.CapabilityDirectory) capabilityDirectoryPage {
	t.Helper()
	q, err := newCapabilityQuery(secret, scope, args)
	if err != nil {
		t.Fatal(err)
	}
	page, err := q.page(dir)
	if err != nil {
		t.Fatal(err)
	}
	return page
}
