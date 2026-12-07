package repository

import (
	"slices"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestWechatDraftCatalogUpgradesExistingRelease(t *testing.T) {
	db := workspaceTestDBThrough(t, "000129_workspace_mcp.sql")
	ctx := t.Context()
	current, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	previous := current
	previous.Revision = 16
	previous.Plugins = slices.DeleteFunc(slices.Clone(current.Plugins), func(p service.CatalogPlugin) bool {
		return p.Key == "wechat-official-drafts"
	})
	if len(previous.Plugins) != len(current.Plugins)-1 {
		t.Fatal("expected exactly one WeChat draft plugin")
	}
	assets := runtimeCapabilityServices(t, db).Skills.Assets
	if err = SyncCatalog(ctx, db, previous, assets); err != nil {
		t.Fatal(err)
	}
	applyTestMigrations(t, ctx, db, "000129_workspace_mcp.sql", "")
	for i := 0; i < 2; i++ {
		if err = SyncCatalog(ctx, db, current, assets); err != nil {
			t.Fatal(err)
		}
	}
	var revision int64
	var count int
	err = db.QueryRowContext(ctx, `SELECT revision, (SELECT count(*) FROM platform_plugins WHERE builtin_key='wechat-official-drafts') FROM platform_template_catalog_state WHERE singleton`).Scan(&revision, &count)
	if err != nil || revision != current.Revision || count != 1 {
		t.Fatalf("catalog revision=%d want=%d plugin count=%d: %v", revision, current.Revision, count, err)
	}
}
