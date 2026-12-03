package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode/utf8"

	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type capabilityDirectoryStore interface {
	DelegatableCapabilities(context.Context, DelegationScope) (platform.CapabilityDirectory, error)
}

type capabilityDirectoryItem struct {
	Source      string   `json:"source"`
	Type        string   `json:"type"`
	Service     string   `json:"service,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Packages    []string `json:"packages"`
}

type capabilityDirectoryPage struct {
	Items                    []capabilityDirectoryItem `json:"items"`
	NextCursor               *string                   `json:"next_cursor"`
	Coverage                 string                    `json:"coverage"`
	ScopeNote                string                    `json:"scope_note"`
	HasUnverifiedMCPCatalogs bool                      `json:"has_unverified_mcp_catalogs"`
}

func (d *Delegation) listDelegatableCapabilities(ctx context.Context, scope DelegationScope, args DelegationArgs) (capabilityDirectoryPage, error) {
	store, ok := d.Store.(capabilityDirectoryStore)
	if !ok {
		return capabilityDirectoryPage{}, Fail("dependency_unavailable", 503, "能力目录暂时不可用")
	}
	query, err := newCapabilityQuery(d.Secret, scope, args)
	if err != nil {
		return capabilityDirectoryPage{}, err
	}
	dir, err := store.DelegatableCapabilities(ctx, scope)
	if err != nil {
		return capabilityDirectoryPage{}, err
	}
	page, err := query.page(dir)
	if err != nil {
		return capabilityDirectoryPage{}, err
	}
	// Don't hand the previous speaker's result to a newly active input.
	current, err := d.Store.DelegationSource(ctx, scope.Identity)
	if err != nil {
		return capabilityDirectoryPage{}, err
	}
	if current.InputID != scope.InputID || current.ActorID != scope.ActorID || current.ReportOnly {
		return capabilityDirectoryPage{}, Fail("delegation_input_changed", 409, "当前输入已改变，请重新查询能力目录")
	}
	return page, nil
}

type capabilityQuery struct {
	signer               Service
	scope, keyword, kind string
	after                string
	limit                int
}

func newCapabilityQuery(secret string, scope DelegationScope, args DelegationArgs) (capabilityQuery, error) {
	q := capabilityQuery{keyword: strings.ToLower(strings.TrimSpace(args.Keyword)), kind: args.CapabilityType, limit: args.Limit}
	if q.limit < 0 || q.limit > 50 || utf8.RuneCountInString(q.keyword) > 120 || (q.kind != "" && q.kind != "skill" && q.kind != "mcp") {
		return q, Fail("invalid_argument", 400, "能力目录的关键词、类型或每页数量无效")
	}
	if q.limit == 0 {
		q.limit = 20
	}
	q.signer.CursorSecret = []byte(secret)
	q.scope = "capability_directory:" + directoryDigest(scope.WorkspaceID, scope.ConversationID, scope.AgentID, scope.ActorID, q.kind, q.keyword)
	if args.Cursor != "" {
		cur, err := q.signer.decodeCursor(args.Cursor, q.scope)
		if err != nil {
			return q, err
		}
		q.after = cur.ID
	}
	return q, nil
}

type directoryEntry struct {
	sortKey string
	item    capabilityDirectoryItem
	match   bool
}

func (q *capabilityQuery) page(dir platform.CapabilityDirectory) (capabilityDirectoryPage, error) {
	out := capabilityDirectoryPage{
		Items: []capabilityDirectoryItem{}, Coverage: "registered_mcp_and_skills",
		ScopeNote:                "本结果仅列举获准的已登记能力，执行环境的其他能力未核实。",
		HasUnverifiedMCPCatalogs: q.kind != "skill" && len(dir.Unverified) != 0,
	}
	rows := q.sortedMatches(dir.Entries)
	for _, entry := range rows {
		if entry.sortKey <= q.after {
			continue
		}
		if len(out.Items) == q.limit {
			break
		}
		out.Items = append(out.Items, entry.item)
	}
	return q.withCursor(out, rows)
}

func (q *capabilityQuery) withCursor(out capabilityDirectoryPage, entries []directoryEntry) (capabilityDirectoryPage, error) {
	start, _ := slices.BinarySearchFunc(entries, q.after, func(e directoryEntry, k string) int {
		return strings.Compare(e.sortKey, k)
	})
	if start < len(entries) && entries[start].sortKey == q.after {
		start++
	}
	end := start + len(out.Items)
	if end >= len(entries) || len(out.Items) == 0 {
		return out, nil
	}
	next, err := q.signer.encodeCursor(cursor{Scope: q.scope, ID: entries[end-1].sortKey})
	if err == nil {
		out.NextCursor = &next
	}
	return out, err
}

func (q *capabilityQuery) sortedMatches(items []platform.CapabilityDescriptor) []directoryEntry {
	entries := map[string]directoryEntry{}
	for _, v := range items {
		if q.kind != "" && q.kind != v.Type {
			continue
		}
		name, server := directoryText(v.Name, 120), directoryText(v.Service, 120)
		if name == "" {
			continue
		}
		key := strings.Join([]string{v.Type, strings.ToLower(server), strings.ToLower(name), directoryDigest(v.Key, v.Name)}, "\x00")
		row := entries[key]
		if row.sortKey == "" {
			source := v.Source
			if source == "" {
				source = platform.CapabilitySourceEmployeePackage
			}
			row = directoryEntry{sortKey: key, item: capabilityDirectoryItem{
				Source: source, Packages: []string{}, Type: v.Type, Service: server, Name: name, Description: directoryText(v.Description, 350),
			}}
		}
		row.match = row.match || q.matches(v)
		pack := directoryText(v.Package, 120)
		if pack != "" && !slices.Contains(row.item.Packages, pack) {
			row.item.Packages = append(row.item.Packages, pack)
		}
		entries[key] = row
	}
	out := make([]directoryEntry, 0, len(entries))
	for _, row := range entries {
		if row.match {
			slices.Sort(row.item.Packages)
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b directoryEntry) int { return strings.Compare(a.sortKey, b.sortKey) })
	return out
}

func (q *capabilityQuery) matches(v platform.CapabilityDescriptor) bool {
	return q.keyword == "" || slices.ContainsFunc([]string{v.Package, v.Service, v.Name, v.Description}, func(value string) bool {
		return strings.Contains(strings.ToLower(value), q.keyword)
	})
}

func directoryText(value string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}

func directoryDigest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
