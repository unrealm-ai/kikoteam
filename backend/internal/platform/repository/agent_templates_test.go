package repository

import (
	"context"
	"encoding/json"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func testTemplateContent() service.TemplateContent {
	return service.TemplateContent{SchemaVersion: 1, Name: "周报员", Role: "整理周报", Industry: "software", Category: "software_delivery", Tags: []string{"代码研发", "定时巡检", "代码与仓库"}, Instruction: "为 {{project}} 整理周报。", Parameters: []service.TemplateParameter{{Key: "project", Type: "short_text", Required: true}}, Packages: []service.TemplatePackage{}, Resources: []service.TemplateResource{}, Examples: []service.TemplateExample{{Key: "weekly", Text: "生成本周周报", Output: "本周进展与风险", PackageKeys: []string{}}}}
}
func TestTemplatePublishCreateScopeAndRollback(t *testing.T) {
	db, models, w, owner := modelFixture(t)
	ctx := context.Background()
	model := saveTestModel(t, models, w, owner)
	s := &service.TemplateService{Store: &TemplateStore{DB: db}}
	c := testTemplateContent()
	v, e := s.Create(ctx, w, owner, c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateFromTemplate(ctx, w, owner, service.TemplateCreation{TemplateID: v.ID, TemplateVersionID: v.LatestVersionID, Name: "one", ModelProfileID: model.ID, Parameters: map[string]any{"project": "支付"}}); e == nil {
		t.Fatal("created from draft")
	}
	v, e = s.Publish(ctx, w, owner, v.ID, service.TemplatePublish{Version: v.Version, TemplateVersionID: v.LatestVersionID})
	if e != nil {
		t.Fatal(e)
	}
	published := v.PublishedVersionID
	c.Name = "新版岗位"
	draft, e := s.Update(ctx, w, owner, v.ID, service.TemplatePatch{Version: v.Version, Content: &c})
	if e != nil {
		t.Fatal(e)
	}
	public, e := s.Get(ctx, w, owner, v.ID, false)
	if e != nil || public.Content.Name != "周报员" || public.Status != "published" || public.LatestVersionID != "" {
		t.Fatalf("draft leaked: %+v %v", public, e)
	}
	if _, e = s.Publish(ctx, w, owner, v.ID, service.TemplatePublish{Version: v.Version, TemplateVersionID: published}); e == nil {
		t.Fatal("stale publish accepted")
	}
	req := service.TemplateCreation{TemplateID: v.ID, TemplateVersionID: published, Name: "支付周报", ModelProfileID: model.ID, Parameters: map[string]any{"project": "支付"}}
	a, e := s.CreateFromTemplate(ctx, w, owner, req)
	if e != nil {
		t.Fatal(e)
	}
	if a.Instruction != "为 支付 整理周报。" || a.TemplateOrigin == nil || a.WebAccess.Mode != "workspace" {
		t.Fatal(a)
	}
	assertNewAgentDefaults(t, db, w, owner, a.ID)
	packages, e := (&service.PackageService{Store: NewPackageStore(db)}).List(ctx, w, owner, a.ID, 1, 20)
	if e != nil || packages.Total != 1 || len(packages.Items) != 1 {
		t.Fatal(packages, e)
	}
	assertDefaultEmployeePackage(t, packages.Items[0], a.ID)
	other := service.NewID()
	insertWorkspaceAccount(t, db, other, "other-market@example.test")
	if _, e = db.Exec(`INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, w, other); e != nil {
		t.Fatal(e)
	}
	var allowed bool
	if e = db.QueryRow(`SELECT platform_agent_web_allowed($1,$2,$3)`, w, a.ID, other).Scan(&allowed); e != nil || !allowed {
		t.Fatal("workspace member should be able to use the new employee", e)
	}
	reviewExec(t, db, `UPDATE platform_members SET role='admin' WHERE workspace_id=$1 AND user_id=$2`, w, other)
	b, e := s.CreateFromTemplate(ctx, w, other, req)
	if e != nil || b.ID == a.ID {
		t.Fatal("ordinary create incorrectly deduplicated", e)
	}
	assertNewAgentDefaults(t, db, w, other, b.ID)
	// A bad persisted package name fails after Agent INSERT; the whole final transaction must roll back.
	bad := testTemplateContent()
	bad.Name = "rollback"
	bad.Packages = []service.TemplatePackage{{Key: "too_long", Name: strings.Repeat("x", 101), Onboarding: "required"}}
	raw := mustMarketJSON(t, bad)
	if _, e = db.Exec(`UPDATE platform_agent_template_versions SET content=$2 WHERE id=$1`, published, raw); e != nil {
		t.Fatal(e)
	}
	var before, after int
	if e = db.QueryRow(`SELECT count(*) FROM platform_agents WHERE workspace_id=$1`, w).Scan(&before); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateFromTemplate(ctx, w, owner, req); e == nil {
		t.Fatal("expected database package constraint failure")
	}
	if e = db.QueryRow(`SELECT count(*) FROM platform_agents WHERE workspace_id=$1`, w).Scan(&after); e != nil || before != after {
		t.Fatal("partial employee committed", before, after, e)
	}
	_ = draft
}
func TestPlatformAdminBootstrapConcurrentAndDelegation(t *testing.T) {
	db := workspaceTestDB(t)
	s := &service.AuthService{Store: &AuthStore{DB: db}}
	ctx := context.Background()
	pending, e := s.InitialAdminSetup(ctx)
	if e != nil || !pending {
		t.Fatalf("fresh deployment initial_admin_setup = (%v, %v), want (true, nil)", pending, e)
	}
	// A failed registration must not consume initial admin bootstrap.
	if _, _, e = s.RegisterWithPassword(ctx, "invalid-email", "Bad", "long-test-password", "test"); e == nil {
		t.Fatal("invalid email registration succeeded")
	}
	if _, _, e = s.RegisterWithPassword(ctx, "short@example.test", "Short", "tiny", "test"); e == nil {
		t.Fatal("short password registration succeeded")
	}
	if pending, e = s.InitialAdminSetup(ctx); e != nil || !pending {
		t.Fatalf("failed registration consumed bootstrap: (%v, %v)", pending, e)
	}
	var wg sync.WaitGroup
	type regResult struct {
		account service.Account
		err     error
	}
	results := make(chan regResult, 2)
	for _, email := range []string{"first@example.test", "second@example.test"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acct, _, err := s.RegisterWithPassword(ctx, email, "User", "long-test-password", "test")
			results <- regResult{account: acct, err: err}
		}()
	}
	wg.Wait()
	close(results)
	returnedAdmins := 0
	for res := range results {
		if res.err != nil {
			t.Fatal(res.err)
		}
		if res.account.CreatedAt.IsZero() {
			t.Fatalf("missing created_at in returned account: %+v", res.account)
		}
		if res.account.IsPlatformAdmin {
			returnedAdmins++
			if res.account.PlatformAdminVersion != 2 {
				t.Fatalf("initial admin version = %d, want 2", res.account.PlatformAdminVersion)
			}
		} else if res.account.PlatformAdminVersion != 1 {
			t.Fatalf("second account version = %d, want 1", res.account.PlatformAdminVersion)
		}
	}
	if returnedAdmins != 1 {
		t.Fatalf("returned initial admins = %d, want 1", returnedAdmins)
	}
	if pending, e = s.InitialAdminSetup(ctx); e != nil || pending {
		t.Fatalf("initialized deployment initial_admin_setup = (%v, %v), want (false, nil)", pending, e)
	}
	var count int
	var actor, target string
	if e := db.QueryRow(`SELECT count(*) FROM platform_accounts WHERE is_platform_admin`).Scan(&count); e != nil || count != 1 {
		t.Fatal("bootstrap race", count, e)
	}
	if e := db.QueryRow(`SELECT id FROM platform_accounts WHERE is_platform_admin`).Scan(&actor); e != nil {
		t.Fatal(e)
	}
	if e := db.QueryRow(`SELECT id FROM platform_accounts WHERE NOT is_platform_admin`).Scan(&target); e != nil {
		t.Fatal(e)
	}
	admins := &service.AdminService{Store: &AdminStore{DB: db}}
	if _, e := admins.Set(ctx, actor, actor, service.AdminPatch{Version: 2, IsPlatformAdmin: false}); e == nil {
		t.Fatal("removed final admin")
	}
	if _, e := admins.Set(ctx, target, target, service.AdminPatch{Version: 1, IsPlatformAdmin: true}); e == nil {
		t.Fatal("self elevation")
	}
	promoted, e := admins.Set(ctx, actor, target, service.AdminPatch{Version: 1, IsPlatformAdmin: true})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = admins.Set(ctx, target, actor, service.AdminPatch{Version: 2, IsPlatformAdmin: false}); e != nil {
		t.Fatal(e)
	}
	if _, e = admins.Set(ctx, actor, target, service.AdminPatch{Version: promoted.Version, IsPlatformAdmin: false}); e == nil {
		t.Fatal("revoked admin reused privilege")
	}
	// Revoking the original initial admin must never re-open bootstrap for subsequent registrations.
	if pending, e = s.InitialAdminSetup(ctx); e != nil || pending {
		t.Fatalf("after delegation initial_admin_setup = (%v, %v), want (false, nil)", pending, e)
	}
	third, _, e := s.RegisterWithPassword(ctx, "third@example.test", "Third", "long-test-password", "test")
	if e != nil {
		t.Fatal(e)
	}
	if third.IsPlatformAdmin || third.PlatformAdminVersion != 1 {
		t.Fatalf("third registered account unexpectedly elevated: %+v", third)
	}
}

func TestPlatformAdminBootstrapRecoversMissingSingletonRow(t *testing.T) {
	ctx := context.Background()

	// Fresh schema-only DB with missing singleton row promotes first registered account.
	freshDB := workspaceTestDB(t)
	reviewExec(t, freshDB, `DELETE FROM platform_admin_state`)
	freshAuth := &service.AuthService{Store: &AuthStore{DB: freshDB}}
	if pending, err := freshAuth.InitialAdminSetup(ctx); err != nil || !pending {
		t.Fatalf("missing singleton on empty DB: (%v, %v), want (true, nil)", pending, err)
	}
	first, _, err := freshAuth.RegisterWithPassword(ctx, "first-fresh@example.test", "First", "long-test-password", "test")
	if err != nil {
		t.Fatalf("register with missing singleton failed: %v", err)
	}
	if !first.IsPlatformAdmin || first.PlatformAdminVersion != 2 {
		t.Fatalf("first account = %+v, want admin version 2", first)
	}
	if pending, err := freshAuth.InitialAdminSetup(ctx); err != nil || pending {
		t.Fatalf("after first register: (%v, %v), want (false, nil)", pending, err)
	}
	second, _, err := freshAuth.RegisterWithPassword(ctx, "second-fresh@example.test", "Second", "long-test-password", "test")
	if err != nil {
		t.Fatal(err)
	}
	if second.IsPlatformAdmin || second.PlatformAdminVersion != 1 {
		t.Fatalf("second account = %+v, want non-admin version 1", second)
	}

	// Existing DB that already has an admin but lost its singleton row must NOT promote the next registrant.
	existingDB := workspaceTestDB(t)
	existingAdminID := service.NewID()
	reviewExec(t, existingDB, `DELETE FROM platform_admin_state`)
	reviewExec(t, existingDB, `INSERT INTO platform_accounts(id,email,name,is_platform_admin,platform_admin_version) VALUES($1,'existing-admin@example.test','Admin',true,2)`, existingAdminID)
	existingAuth := &service.AuthService{Store: &AuthStore{DB: existingDB}}
	if pending, err := existingAuth.InitialAdminSetup(ctx); err != nil || pending {
		t.Fatalf("existing account DB initial_admin_setup = (%v, %v), want (false, nil)", pending, err)
	}
	next, _, err := existingAuth.RegisterWithPassword(ctx, "next-user@example.test", "Next", "long-test-password", "test")
	if err != nil {
		t.Fatal(err)
	}
	if next.IsPlatformAdmin || next.PlatformAdminVersion != 1 {
		t.Fatalf("new registrant on existing admin DB unexpectedly elevated: %+v", next)
	}
	var recorded string
	if err := existingDB.QueryRow(`SELECT initialized_by::text FROM platform_admin_state WHERE singleton`).Scan(&recorded); err != nil || recorded != existingAdminID {
		t.Fatalf("initialized_by = %q (err=%v), want %q", recorded, err, existingAdminID)
	}
}

func TestPlatformAdminBootstrapEmailCodeRegistrationReturnsAdmin(t *testing.T) {
	db := workspaceTestDB(t)
	sink := &codeSink{}
	enableMailFixture(t, db, "")
	reviewExec(t, db, `DELETE FROM platform_mail_settings`)
	// Insert settings with an MCP-excluded fixture? Re-create with mail enabled via first human registration flow:
	reviewExec(t, db, `DELETE FROM platform_accounts`)
	mcpWS := service.NewID()
	mcpActor := service.NewID()
	reviewExec(t, db, `INSERT INTO platform_workspaces(id,name) VALUES($1,'Bootstrap Mail Fixture')`, mcpWS)
	reviewExec(t, db, `INSERT INTO platform_accounts(id,email,name,mcp_workspace_id) VALUES($1,'mcp:'||$1::uuid::text,'工作区 MCP',$2)`, mcpActor, mcpWS)
	reviewExec(t, db, `INSERT INTO platform_mail_settings(singleton,version,enabled,verification_required,address,host,username,sender,implicit_tls,updated_by) VALUES(true,1,true,true,'','','','',false,$1)`, mcpActor)

	auth := &service.AuthService{Store: &AuthStore{DB: db}, Mailer: sink, Secret: []byte("test-only-secret-test-only-secret")}
	ctx := context.Background()
	// Service account alone must NOT suppress fresh initial_admin_setup.
	if pending, err := auth.InitialAdminSetup(ctx); err != nil || !pending {
		t.Fatalf("initial_admin_setup with only MCP account = (%v, %v), want (true, nil)", pending, err)
	}
	receipt, err := auth.RequestCode(ctx, "otp-first@example.test", "register", "test")
	if err != nil {
		t.Fatal(err)
	}
	first, _, err := auth.Register(ctx, "otp-first@example.test", "OTP Admin", "long-test-password", sink.code, receipt.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	if !first.IsPlatformAdmin || first.PlatformAdminVersion != 2 || !first.EmailVerified {
		t.Fatalf("first OTP registrant = %+v, want verified admin v2", first)
	}
	receipt2, err := auth.RequestCode(ctx, "otp-second@example.test", "register", "test")
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := auth.Register(ctx, "otp-second@example.test", "OTP Member", "long-test-password", sink.code, receipt2.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	if second.IsPlatformAdmin || second.PlatformAdminVersion != 1 {
		t.Fatalf("second OTP registrant = %+v, want non-admin v1", second)
	}
}
func TestTemplateHTTPRejectsSelectionAndUsesPublishedVersion(t *testing.T) {
	db, models, w, owner := modelFixture(t)
	model := saveTestModel(t, models, w, owner)
	ctx := context.Background()
	auth := &service.AuthService{Store: &AuthStore{DB: db}}
	token := "market-test-session"
	if e := (&AuthStore{DB: db}).CreateSession(ctx, service.HashToken(token), owner, time.Now().Add(24*time.Hour)); e != nil {
		t.Fatal(e)
	}
	templates := &service.TemplateService{Store: &TemplateStore{DB: db}}
	h := (&controller.Server{Auth: auth, Templates: templates, Agents: &service.AgentService{Store: NewAgentStore(db)}}).Handler()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-CSRF-Protection", "1")
		r.AddCookie(&http.Cookie{Name: "kiko_session", Value: token})
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		return out
	}
	body := mustMarketJSON(t, map[string]any{"content": testTemplateContent()})
	created := request("POST", "/api/v1/workspaces/"+w+"/agent-templates", string(body))
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body)
	}
	var v service.AgentTemplate
	if e := json.Unmarshal(created.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	publish := mustMarketJSON(t, service.TemplatePublish{Version: v.Version, TemplateVersionID: v.LatestVersionID})
	if res := request("POST", "/api/v1/workspaces/"+w+"/agent-templates/"+v.ID+"/publish", string(publish)); res.Code != 200 {
		t.Fatal(res.Code, res.Body)
	}
	req := map[string]any{"template_id": v.ID, "template_version_id": v.LatestVersionID, "name": "HTTP created", "model_profile_id": model.ID, "parameters": map[string]any{"project": "支付"}}
	req["selected_capabilities"] = []string{}
	b := mustMarketJSON(t, req)
	if res := request("POST", "/api/v1/workspaces/"+w+"/agents/from-template", string(b)); res.Code != 400 {
		t.Fatal("accepted capability selection", res.Code)
	}
	delete(req, "selected_capabilities")
	b = mustMarketJSON(t, req)
	if res := request("POST", "/api/v1/workspaces/"+w+"/agents/from-template", string(b)); res.Code != 201 {
		t.Fatal(res.Code, res.Body)
	}
}

func mustMarketJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestEmployeeScopeProtectsAdmissionQueuedInputAndRuntime(t *testing.T) {
	db, s, _, w, owner, agent, _ := managerFixture(t)
	ctx := context.Background()
	other := service.NewID()
	insertWorkspaceAccount(t, db, other, "scope-other@example.test")
	if _, e := db.Exec(`INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, w, other); e != nil {
		t.Fatal(e)
	}
	agents := &service.AgentService{Store: NewAgentStore(db)}
	current, e := agents.Get(ctx, w, owner, agent)
	if e != nil {
		t.Fatal(e)
	}
	usage := &service.AgentUsageService{Store: &AgentUsageStore{DB: db}}
	policy, e := usage.Get(ctx, w, owner, agent)
	if e != nil {
		t.Fatal(e)
	}
	policy.UsageConfig.Access = service.DefaultAgentUsage(owner).Access
	policy, e = usage.Update(ctx, w, owner, agent, policy)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ResolveWebConversation(ctx, w, other, agent); e == nil {
		t.Fatal("private employee admitted another member")
	}
	c, e := s.ResolveWebConversation(ctx, w, owner, agent)
	if e != nil {
		t.Fatal(e)
	}
	chat, _, e := s.CreateSession(ctx, w, owner, "", manager.CreateSession{ConversationID: c.ID, Mode: "chat"})
	if e != nil {
		t.Fatal(e)
	}
	input, _, e := s.SubmitInput(ctx, w, owner, chat.ID, "before-revoke", "queued work")
	if e != nil {
		t.Fatal(e)
	}
	policy.UsageConfig.Access = service.DefaultAgentUsage(other).Access
	_, e = usage.Update(ctx, w, owner, agent, policy)
	if e != nil {
		t.Fatal(e)
	}
	var allowed bool
	if e = db.QueryRow(`SELECT manager_input_actor_allowed($1)`, input.ID).Scan(&allowed); e != nil || allowed {
		t.Fatal("queued input retained revoked permission", e)
	}
	if _, _, e = s.SubmitInput(ctx, w, owner, chat.ID, "after-revoke", "no"); e == nil {
		t.Fatal("revoked member submitted input")
	}
	modelService := &service.ModelService{Store: NewModelStore(db), Secret: []byte("test-only-secret-test-only-secret")}
	if _, e = modelService.RuntimeModelKey(service.WithWebEmployee(ctx, agent), w, owner, current.ModelProfileID, "unused", "unused", "unused"); e == nil {
		t.Fatal("runtime credential path bypassed revoked employee access")
	}
}

func TestOfficialTemplateImportsFixedAssetsAndReusesMapping(t *testing.T) {
	db, models, source, actor := modelFixture(t)
	ctx := context.Background()
	assets, e := skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := assets.Close(); e != nil {
			t.Error(e)
		}
	}()
	skills := &service.SkillService{Store: NewSkillStore(db), Assets: assets}
	imp, e := skills.Import(ctx, source, actor, service.SkillImportRequest{Source: "manual", Name: "weekly", Description: "Weekly", Body: "Use real sources."})
	if e != nil {
		t.Fatal(e)
	}
	skill, e := skills.Publish(ctx, source, actor, "", service.SkillPublish{ImportID: imp.ID, Name: "Weekly"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor); e != nil {
		t.Fatal(e)
	}
	catalog := ResourceCatalog{DB: db, Assets: assets}
	official, e := catalog.Publish(ctx, actor, "skill", "", "", service.ResourcePublication{SourceWorkspaceID: source, ResourceID: skill.ID, VersionID: skill.CurrentVersionID})
	if e != nil {
		t.Fatal(e)
	}
	global := official.(service.Skill)
	s := &service.TemplateService{Store: &TemplateStore{DB: db}, Assets: assets}
	c := testTemplateContent()
	c.Resources = []service.TemplateResource{{Key: "weekly", Kind: "skill", WorkspaceID: source, ID: skill.ID, VersionID: skill.CurrentVersionID}}
	c.Packages = []service.TemplatePackage{{Key: "weekly", Name: "整理周报", Onboarding: "required", Skills: []service.TemplatePin{{ResourceKey: "weekly"}}, Plugins: []service.TemplatePluginPin{}}}
	c.Resources = append(c.Resources, service.TemplateResource{Key: "global", Kind: "skill", ID: global.ID, VersionID: global.CurrentVersionID})
	c.Packages[0].Skills = append(c.Packages[0].Skills, service.TemplatePin{ResourceKey: "global"})
	c.Examples[0].PackageKeys = []string{"weekly"}
	v, e := s.Create(ctx, "", actor, c)
	if e != nil {
		t.Fatal(e)
	}
	v, e = s.Publish(ctx, "", actor, v.ID, service.TemplatePublish{Version: v.Version, TemplateVersionID: v.LatestVersionID})
	if e != nil {
		t.Fatal(e)
	}
	public, e := s.Get(ctx, "", actor, v.ID, false)
	if e != nil || public.Content.Resources[0].ID != "" || public.Content.Resources[0].WorkspaceID != "" {
		t.Fatal("private reference exposed", public, e)
	}
	ws, e := (&service.WorkspaceService{Store: NewWorkspaceStore(db)}).Create(ctx, actor, "Target", "")
	if e != nil {
		t.Fatal(e)
	}
	model := saveTestModel(t, models, ws.ID, actor)
	req := service.TemplateCreation{TemplateID: v.ID, TemplateVersionID: v.PublishedVersionID, Name: "Imported", ModelProfileID: model.ID, Parameters: map[string]any{"project": "Target"}}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.CreateFromTemplate(ctx, ws.ID, actor, req); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var imports, employees int
	if e = db.QueryRow(`SELECT count(*) FROM platform_agent_template_resource_imports WHERE workspace_id=$1`, ws.ID).Scan(&imports); e != nil || imports != 1 {
		t.Fatal("duplicate imports", imports, e)
	}
	if e = db.QueryRow(`SELECT count(*) FROM platform_agents WHERE workspace_id=$1`, ws.ID).Scan(&employees); e != nil || employees != 2 {
		t.Fatal("employees missing", employees, e)
	}
	var bindings int
	if e = db.QueryRow("SELECT count(*) FROM platform_capability_package_skills WHERE workspace_id=$1 AND skill_id=$2 AND version_id=$3", ws.ID, global.ID, global.CurrentVersionID).Scan(&bindings); e != nil || bindings != 2 {
		t.Fatal("official pins not shared", bindings, e)
	}
	var targetID, pin string
	if e = db.QueryRow(`SELECT skill_id,skill_version_id FROM platform_agent_template_resource_imports WHERE workspace_id=$1`, ws.ID).Scan(&targetID, &pin); e != nil {
		t.Fatal(e)
	}
	if _, e = skills.File(ctx, ws.ID, actor, targetID, pin, "SKILL.md"); e != nil {
		t.Fatal("target files missing", e)
	}
	if e = skills.Cleanup(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = skills.File(ctx, ws.ID, actor, targetID, pin, "SKILL.md"); e != nil {
		t.Fatal("cleanup removed active file", e)
	}
	if _, e = db.Exec(`UPDATE platform_skills SET enabled=false WHERE id=$1`, targetID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateFromTemplate(ctx, ws.ID, actor, req); e == nil {
		t.Fatal("disabled imported asset revived")
	}
}

func TestTemplateFilterByIndustryAndTags(t *testing.T) {
	db, _, w, owner := modelFixture(t)
	ctx := context.Background()
	s := &service.TemplateService{Store: &TemplateStore{DB: db}}

	createPublished := func(name, industry, category string, tags []string) service.AgentTemplate {
		t.Helper()
		c := testTemplateContent()
		c.Name = name
		c.Industry = industry
		c.Category = category
		c.Tags = tags
		v, err := s.Create(ctx, w, owner, c)
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Publish(ctx, w, owner, v.ID, service.TemplatePublish{Version: v.Version, TemplateVersionID: v.LatestVersionID})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	fin := createPublished("金融简报员", "finance", "finance_market", []string{"情报调研", "定时巡检", "联网与行情"})
	eng := createPublished("全栈开发工程师", "software", "software_fullstack", []string{"代码研发", "并行处理", "代码与仓库"})
	ecDesign := createPublished("电商视觉设计师", "ecommerce", "ecommerce_visual_design", []string{"视觉视频", "人工审批", "多模态生成"})
	ecOps := createPublished("电商运营专员", "ecommerce", "ecommerce_operations", []string{"数据分析", "定时巡检", "表格与PPT"})
	// Simulate an unmigrated legacy stored row with industry=retail and category=marketing.
	legacy := createPublished("旧版零售模板", "ecommerce", "ecommerce_support", []string{"流程跟进", "开箱即用"})
	legacyRaw := mustMarketJSON(t, map[string]any{
		"schema_version": 1, "name": "旧版零售模板", "role": "旧版", "industry": "retail", "category": "marketing",
		"tags": []string{"旧标签"}, "instruction_template": "旧指令",
		"parameters": []any{}, "packages": []any{}, "resource_refs": []any{}, "examples": []any{},
	})
	if _, err := db.Exec(`UPDATE platform_agent_template_versions SET content=$2 WHERE id=$1`, legacy.PublishedVersionID, legacyRaw); err != nil {
		t.Fatal(err)
	}

	all, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20})
	if err != nil || all.Total != 5 {
		t.Fatalf("unexpected full list: %+v %v", all, err)
	}

	// Ecommerce industry matches canonical ecommerce AND legacy retail.
	byEcommerce, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Industry: "ecommerce"})
	if err != nil || byEcommerce.Total != 3 {
		t.Fatalf("unexpected ecommerce industry filter result: total=%d err=%v", byEcommerce.Total, err)
	}

	// Subcategory narrows inside the industry.
	bySubcat, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Industry: "ecommerce", Category: "ecommerce_visual_design"})
	if err != nil || bySubcat.Total != 1 || bySubcat.Items[0].ID != ecDesign.ID {
		t.Fatalf("unexpected subcategory filter result: %+v %v", bySubcat, err)
	}

	// Legacy retail query alias maps to ecommerce.
	byLegacyRetail, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Industry: "retail"})
	if err != nil || byLegacyRetail.Total != 3 {
		t.Fatalf("unexpected legacy retail query result: total=%d err=%v", byLegacyRetail.Total, err)
	}

	// Single canonical tag.
	bySingleTag, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Tags: []string{"代码研发"}})
	if err != nil || bySingleTag.Total != 1 || bySingleTag.Items[0].ID != eng.ID {
		t.Fatalf("unexpected single tag filter result: %+v %v", bySingleTag, err)
	}

	// Same-dimension tags match with OR (capability: 情报调研 OR 代码研发).
	bySameDimOR, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Tags: []string{"情报调研", "代码研发"}})
	if err != nil || bySameDimOR.Total != 2 {
		t.Fatalf("unexpected same-dimension OR filter result: total=%d err=%v", bySameDimOR.Total, err)
	}

	// Cross-dimension tags match with AND (capability: 情报调研 AND collaboration: 定时巡检).
	byCrossDimAND, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Tags: []string{"情报调研", "定时巡检"}})
	if err != nil || byCrossDimAND.Total != 1 || byCrossDimAND.Items[0].ID != fin.ID {
		t.Fatalf("unexpected cross-dimension AND filter result: %+v %v", byCrossDimAND, err)
	}

	// Cross-dimension mismatch returns 0 (capability: 代码研发 AND collaboration: 定时巡检).
	byCrossDimEmpty, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Tags: []string{"代码研发", "定时巡检"}})
	if err != nil || byCrossDimEmpty.Total != 0 {
		t.Fatalf("expected empty cross-dimension AND result, got %+v %v", byCrossDimEmpty, err)
	}

	// Combined industry + tag narrows cleanly.
	combined, err := s.List(ctx, w, owner, service.TemplateQuery{Page: 1, PageSize: 20, Industry: "ecommerce", Tags: []string{"定时巡检"}})
	if err != nil || combined.Total != 1 || combined.Items[0].ID != ecOps.ID {
		t.Fatalf("unexpected combined industry+tag filter: %+v %v", combined, err)
	}
}
