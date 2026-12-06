package repository

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestWorkspaceMCPLinkIsolationAndRotation(t *testing.T) {
	db, _, w, owner := modelFixture(t)
	ctx := t.Context()
	member := service.NewID()
	insertWorkspaceAccount(t, db, member, "colleague@example.test")
	reviewExec(t, db, "INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')", w, member)
	makeLinks := func() *service.WorkspaceMCP {
		return &service.WorkspaceMCP{Store: &WorkspaceMCPStore{DB: db}, Secret: bytes.Repeat([]byte{17}, 32), Origin: "https://kiko.example.test"}
	}
	l := makeLinks()
	if _, err := l.Manage(ctx, w, member, "create", 0); err == nil {
		t.Fatal("member issued a workspace link")
	}
	active, err := l.Manage(ctx, w, owner, "create", 0)
	if err != nil {
		t.Fatal(err)
	}
	prefix := l.Origin + "/mcp/workspace/"
	token := strings.TrimPrefix(active.URL, prefix)
	a, err := l.Authenticate(ctx, token)
	if err != nil || a.ID == owner || a.Workspace != w {
		t.Fatal("workspace principal mismatch", err)
	}
	masked, err := l.Manage(ctx, w, owner, "status", 0)
	if err != nil || masked.URL != "" || masked.Version != 1 || masked.LastUsedAt == nil {
		t.Fatal("invalid link status", err)
	}
	var cipher, hash []byte
	err = db.QueryRow("SELECT token_cipher,token_hash FROM platform_workspace_mcp_links WHERE workspace_id=$1", w).Scan(&cipher, &hash)
	if err != nil || bytes.Contains(cipher, []byte(token)) || bytes.Contains(hash, []byte(token)) || len(hash) != 32 {
		t.Fatal("invalid credential storage")
	}
	replica := makeLinks()
	same, err := replica.Manage(ctx, w, owner, "reveal", 1)
	if err != nil || same.URL != active.URL {
		t.Fatal("cannot copy the same URL on a second replica")
	}
	foreign, err := (&service.WorkspaceService{Store: NewWorkspaceStore(db)}).Create(ctx, member, "另一工作区", "")
	if err != nil {
		t.Fatal(err)
	}
	foreignLink, err := l.Manage(ctx, foreign.ID, member, "create", 0)
	if err != nil || foreignLink.URL == active.URL {
		t.Fatal("workspace link collided", err)
	}
	if _, err = l.Manage(ctx, foreign.ID, owner, "reveal", 1); err == nil {
		t.Fatal("cross-workspace reveal")
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform_sessions(token_hash,account_id,expires_at) VALUES('synthetic',$1,now())`, a.ID); err == nil {
		t.Fatal("machine browser session issued")
	}
	people, err := (&service.WorkspaceService{Store: NewWorkspaceStore(db)}).Members(ctx, owner, w, 1, 10)
	if err != nil || people.Total != 2 {
		t.Fatal("service identity exposed as a person", err)
	}
	workspaces := &service.WorkspaceService{Store: NewWorkspaceStore(db), PublicURL: l.Origin}
	invite, err := workspaces.CreateInvite(service.WithWorkspaceMCP(ctx, a), a.ID, w, service.InvitationOptions{Kind: "link"})
	if err != nil {
		t.Fatal(err)
	}
	guest := service.NewID()
	insertWorkspaceAccount(t, db, guest, "invited@example.test")
	joined, err := workspaces.AcceptInvitation(ctx, guest, strings.TrimPrefix(invite.Link, l.Origin+"/?invitation_token="))
	if err != nil || joined.ID != w || joined.Role != "member" {
		t.Fatal("human could not accept the invitation issued through MCP", err)
	}
	const competitors = 8
	var wg sync.WaitGroup
	results := make(chan error, competitors)
	for range competitors {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := makeLinks().Manage(ctx, w, owner, "rotate", 1); results <- e }()
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
			continue
		}
		var conflict *service.Error
		if !errors.As(e, &conflict) || conflict.Status != 409 {
			t.Fatal(e)
		}
	}
	if wins != 1 {
		t.Fatalf("successful concurrent rotations: %d", wins)
	}
	if _, e := replica.Authenticate(ctx, token); e == nil {
		t.Fatal("revocation not visible on second replica")
	}
	if _, e := l.Manage(ctx, w, owner, "delete", 1); e == nil {
		t.Fatal("stale delete succeeded")
	}
	current, err := l.Manage(ctx, w, owner, "reveal", 2)
	if err != nil {
		t.Fatal(err)
	}
	next, err := l.Authenticate(ctx, strings.TrimPrefix(current.URL, prefix))
	if err != nil || next.ID != a.ID || next.Version != 2 {
		t.Fatal("rotation changed workspace identity")
	}
	removed, err := l.Manage(ctx, w, owner, "delete", 2)
	if err != nil || removed.Enabled || removed.Version != 3 {
		t.Fatal("delete did not leave versioned tombstone")
	}
	if _, err := replica.Authenticate(ctx, strings.TrimPrefix(current.URL, prefix)); err == nil {
		t.Fatal("deleted credential accepted")
	}
	if _, err := l.Authenticate(ctx, strings.TrimPrefix(foreignLink.URL, prefix)); err != nil {
		t.Fatal("unrelated workspace revoked")
	}
}
