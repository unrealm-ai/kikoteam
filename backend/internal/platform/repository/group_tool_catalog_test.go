package repository

import (
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestGroupToolCatalogFiltersOnlyGroupSelectors(t *testing.T) {
	group := service.UsageSelector{Kind: "group", ID: "group"}
	person := service.UsageSelector{Kind: "user", ID: "speaker"}
	rule := service.PackageConversationRule{Mode: "allowlist", Enabled: true, Allow: []service.UsageSelector{person, group}}
	catalog := groupCatalogRule(rule)
	if catalog.Mode != "allowlist" || len(catalog.Allow) != 1 || catalog.Allow[0] != group || len(rule.Allow) != 2 {
		t.Fatalf("group and caller scopes mixed: catalog=%+v original=%+v", catalog, rule)
	}
	rule = service.PackageConversationRule{Mode: "allowlist", Enabled: true, Allow: []service.UsageSelector{person}}
	if got := groupCatalogRule(rule); got.Mode != "inherit_with_blacklist" || len(got.Allow) > 0 {
		t.Fatalf("speaker-only rules changed group catalogue: %+v", got)
	}
	rule = service.PackageConversationRule{Mode: "inherit_with_blacklist", Deny: []service.UsageSelector{person, group}}
	if got := groupCatalogRule(rule); got.Enabled || len(got.Deny) != 1 || got.Deny[0] != group {
		t.Fatalf("group deny or disabled protection changed: %+v", got)
	}
}
