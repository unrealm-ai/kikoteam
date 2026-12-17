package repository

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestBuiltinCatalogReleases(t *testing.T) {
	ctx := context.Background()
	db, models, w, owner := modelFixture(t)
	assets := runtimeCapabilityServices(t, db).Skills.Assets
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	syncRelease := func() {
		t.Helper()
		if err := SyncCatalog(ctx, db, catalog, assets); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- SyncCatalog(ctx, db, catalog, assets) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	s := service.TemplateService{Store: &TemplateStore{DB: db}}
	list := func() service.TemplatePage {
		t.Helper()
		page, err := s.List(ctx, "", owner, service.TemplateQuery{Page: 1, PageSize: 20})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := list()
	if len(page.Items) != 7 {
		t.Fatal(page)
	}
	first := page.Items[0]
	if first.BuiltinKey != "business-analyst" || first.Sequence != 1 || first.Version != 1 {
		t.Fatal(first)
	}
	copy, err := s.Create(ctx, w, owner, first.Content)
	if err != nil {
		t.Fatal(err)
	}
	model := saveTestModel(t, models, w, owner)
	employee, err := s.CreateFromTemplate(ctx, w, owner, service.TemplateCreation{TemplateID: first.ID, TemplateVersionID: first.TemplateVersionID, ModelProfileID: model.ID, Name: "我的分析师"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Update(ctx, "", owner, first.ID, service.TemplatePatch{Version: first.Version, Content: &first.Content}); err == nil {
		t.Fatal("builtin editable")
	}
	catalog.Revision++
	catalog.Entries[0].Content.Name = "经营分析搭档"
	hidden := false
	catalog.Entries[1].Listed = &hidden
	extra := catalog.Entries[0]
	extra.Key = "new-role"
	extra.Rank = 1
	catalog.Entries = append(catalog.Entries, extra)
	catalog.Entries[2].Rank++
	syncRelease()
	syncRelease()
	if list().Total != 7 {
		t.Fatal("unexpected listing count")
	}
	current, err := s.Get(ctx, "", owner, first.ID, false)
	if err != nil || current.Sequence != 2 || current.Content.Name != "经营分析搭档" {
		t.Fatal(current, err)
	}
	copy, err = s.Get(ctx, w, owner, copy.ID, true)
	if err != nil || copy.Content.Name != first.Content.Name || copy.BuiltinKey != "" {
		t.Fatal(copy, err)
	}
	var source string
	if err = db.QueryRow("SELECT source_agent_template_version_id FROM platform_agents WHERE id=$1", employee.ID).Scan(&source); err != nil || source != first.TemplateVersionID {
		t.Fatal(source, err)
	}
	catalog.Revision++
	catalog.Entries = catalog.Entries[:6]
	catalog.Entries[0].Content.Name = "必须回滚"
	if err := SyncCatalog(ctx, db, catalog, assets); err == nil {
		t.Fatal("missing entry accepted")
	}
	current, err = s.Get(ctx, "", owner, first.ID, false)
	if err != nil || current.Sequence != 2 {
		t.Fatal(current, err)
	}
}

func TestBuiltinCatalogEmployeeBrandingUpgrade(t *testing.T) {
	ctx := context.Background()
	db, _, _, owner := modelFixture(t)
	assets := runtimeCapabilityServices(t, db).Skills.Assets
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var example *service.TemplateExample
	for i := range catalog.Entries {
		entry := &catalog.Entries[i]
		if entry.Key == "content-editor" && len(entry.Content.Examples) > 0 {
			example = &entry.Content.Examples[0]
		}
	}
	if example == nil || !strings.Contains(example.Output, "AI 员工") {
		t.Fatal("missing updated official template example")
	}
	newOutput := example.Output
	example.Output = strings.Replace(newOutput, "AI 员工", "旧版称呼", 1)
	catalog.Revision--
	if err := SyncCatalog(ctx, db, catalog, assets); err != nil {
		t.Fatal(err)
	}
	catalog.Revision++
	example.Output = newOutput
	for range 2 {
		if err := SyncCatalog(ctx, db, catalog, assets); err != nil {
			t.Fatal(err)
		}
	}
	s := service.TemplateService{Store: &TemplateStore{DB: db}}
	page, err := s.List(ctx, "", owner, service.TemplateQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.BuiltinKey != "content-editor" {
			continue
		}
		if item.Sequence != 2 || len(item.Content.Examples) == 0 || item.Content.Examples[0].Output != newOutput {
			t.Fatal("updated example was not published exactly once")
		}
		return
	}
	t.Fatal("updated template missing from official catalog")
}

func TestBuiltinCatalogPluginContractUpgrade(t *testing.T) {
	ctx := context.Background()
	db, _, _, _ := modelFixture(t)
	assets := runtimeCapabilityServices(t, db).Skills.Assets
	current, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	previous := current
	previous.Revision = current.Revision - 1
	previous.Plugins = slices.Clone(current.Plugins)
	idx := slices.IndexFunc(previous.Plugins, func(p service.CatalogPlugin) bool {
		return p.Key == "image-generation" && len(p.PublicTools) > 0
	})
	if idx < 0 {
		t.Fatal("missing image-generation plugin with public tools")
	}
	oldTools := slices.Clone(previous.Plugins[idx].PublicTools)
	oldTools[0].Description = "legacy tool description before catalog contract upgrade"
	previous.Plugins[idx].PublicTools = oldTools
	if err := SyncCatalog(ctx, db, previous, assets); err != nil {
		t.Fatal(err)
	}
	stale := current
	stale.Revision = previous.Revision
	if err := SyncCatalog(ctx, db, stale, assets); err == nil {
		t.Fatal("changed plugin contract accepted without incrementing catalog revision")
	}
	for range 2 {
		if err := SyncCatalog(ctx, db, current, assets); err != nil {
			t.Fatal(err)
		}
	}
	var revision int64
	var versionCount int
	var publicTools string
	err = db.QueryRowContext(ctx, `
SELECT (SELECT revision FROM platform_template_catalog_state WHERE singleton),
       (SELECT count(*) FROM platform_plugin_versions v JOIN platform_plugins p ON p.id=v.plugin_id WHERE p.builtin_key='image-generation'),
       (SELECT v.public_tools::text FROM platform_plugins p JOIN platform_plugin_versions v ON v.id=p.current_version_id WHERE p.builtin_key='image-generation')`).
		Scan(&revision, &versionCount, &publicTools)
	if err != nil || revision != current.Revision || versionCount != 2 ||
		!strings.Contains(publicTools, current.Plugins[idx].PublicTools[0].Description) {
		t.Fatalf("plugin contract upgrade failed: revision=%d versions=%d err=%v", revision, versionCount, err)
	}
}
