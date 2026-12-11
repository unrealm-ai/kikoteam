package service

import (
	"slices"
	"strings"
	"testing"
)

func extractPlaceholders(s string) []string {
	matches := templatePlaceholder.FindAllStringSubmatch(s, -1)
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

func TestBuiltinTemplateCardsCompleteAndAligned(t *testing.T) {
	if BuiltinTemplateCard("") != nil {
		t.Fatal("expected nil card for empty key")
	}
	if BuiltinTemplateCard("does-not-exist") != nil {
		t.Fatal("expected nil card for unknown key")
	}

	catalog, err := BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(templateCardCopy) != len(catalog.Entries) {
		t.Fatalf("templateCardCopy has %d entries, catalog has %d", len(templateCardCopy), len(catalog.Entries))
	}

	for _, entry := range catalog.Entries {
		card := BuiltinTemplateCard(entry.Key)
		if card == nil {
			t.Fatalf("missing template card for %q", entry.Key)
		}
		en, ok := card.Locales["en"]
		if !ok {
			t.Fatalf("template %q missing en locale copy", entry.Key)
		}
		if strings.TrimSpace(en.Name) == "" ||
			strings.TrimSpace(en.Role) == "" ||
			strings.TrimSpace(en.Deliverables) == "" ||
			strings.TrimSpace(en.Audience) == "" ||
			strings.TrimSpace(en.ModelRequirements) == "" ||
			strings.TrimSpace(en.Instruction) == "" ||
			len(en.Tags) == 0 {
			t.Fatalf("template %q has incomplete en copy: %+v", entry.Key, en)
		}
		if len(en.Tags) != len(entry.Content.Tags) {
			t.Fatalf("template %q en tags count = %d, want %d", entry.Key, len(en.Tags), len(entry.Content.Tags))
		}
		for idx, tag := range en.Tags {
			if strings.TrimSpace(tag) == "" {
				t.Fatalf("template %q has empty en tag", entry.Key)
			}
			def, ok := CanonicalTemplateTag(entry.Content.Tags[idx])
			if !ok || tag != def.EN {
				t.Fatalf("template %q en tag[%d] = %q, want %q for canonical tag %q", entry.Key, idx, tag, def.EN, entry.Content.Tags[idx])
			}
		}

		// Verify {{placeholder}} tokens match canonical template instruction.
		wantPlaceholders := extractPlaceholders(entry.Content.Instruction)
		gotPlaceholders := extractPlaceholders(en.Instruction)
		if !slices.Equal(gotPlaceholders, wantPlaceholders) {
			t.Fatalf("template %q instruction placeholders = %v, want %v", entry.Key, gotPlaceholders, wantPlaceholders)
		}

		// Verify parameter keys match canonical template JSON.
		if len(en.Parameters) != len(entry.Content.Parameters) {
			t.Fatalf("template %q en parameters count = %d, want %d", entry.Key, len(en.Parameters), len(entry.Content.Parameters))
		}
		for _, p := range entry.Content.Parameters {
			pc, exists := en.Parameters[p.Key]
			if !exists {
				t.Fatalf("template %q missing en parameter %q", entry.Key, p.Key)
			}
			if strings.TrimSpace(pc.Label) == "" {
				t.Fatalf("template %q parameter %q missing en label", entry.Key, p.Key)
			}
			if len(p.Options) > 0 && len(pc.Options) != len(p.Options) {
				t.Fatalf("template %q parameter %q options len = %d, want %d", entry.Key, p.Key, len(pc.Options), len(p.Options))
			}
		}

		// Verify package keys match canonical template JSON.
		if len(en.Packages) != len(entry.Content.Packages) {
			t.Fatalf("template %q en packages count = %d, want %d", entry.Key, len(en.Packages), len(entry.Content.Packages))
		}
		for _, pkg := range entry.Content.Packages {
			pkc, exists := en.Packages[pkg.Key]
			if !exists {
				t.Fatalf("template %q missing en package %q", entry.Key, pkg.Key)
			}
			if strings.TrimSpace(pkc.Name) == "" || strings.TrimSpace(pkc.Description) == "" {
				t.Fatalf("template %q package %q has empty en copy", entry.Key, pkg.Key)
			}
		}

		// Verify example keys match canonical template JSON.
		if len(en.Examples) != len(entry.Content.Examples) {
			t.Fatalf("template %q en examples count = %d, want %d", entry.Key, len(en.Examples), len(entry.Content.Examples))
		}
		for _, ex := range entry.Content.Examples {
			exc, exists := en.Examples[ex.Key]
			if !exists {
				t.Fatalf("template %q missing en example %q", entry.Key, ex.Key)
			}
			if strings.TrimSpace(exc.Title) == "" || strings.TrimSpace(exc.Text) == "" || strings.TrimSpace(exc.Output) == "" {
				t.Fatalf("template %q example %q has empty en copy", entry.Key, ex.Key)
			}
		}
	}
}

func TestMatchingTemplateKeys(t *testing.T) {
	if got := MatchingTemplateKeys(""); len(got) != 0 {
		t.Fatalf("MatchingTemplateKeys(\"\") = %v, want empty", got)
	}
	if got := MatchingTemplateKeys("   "); len(got) != 0 {
		t.Fatalf("MatchingTemplateKeys(whitespace) = %v, want empty", got)
	}
	if got := MatchingTemplateKeys("nonexistent-xyz-token"); len(got) != 0 {
		t.Fatalf("MatchingTemplateKeys(unknown) = %v, want empty", got)
	}

	cases := []struct {
		query string
		want  []string
	}{
		{"analyst", []string{"business-analyst", "feedback-analyst"}},
		{"ANALYST", []string{"business-analyst", "feedback-analyst"}},
		{"release", []string{"release-assistant"}},
		{"Excel", []string{"business-analyst"}},
		{"excel", []string{"business-analyst"}},
		{"Knowledge Base", []string{"feedback-analyst", "meeting-coordinator"}},
		{"SKU breakdown", []string{"business-analyst"}},
		{"customer success", []string{"customer-followup"}},
		{"Web & Market Data", []string{"content-editor", "market-reporter"}},
		{"Image & Video AI", []string{"content-editor"}},
	}
	for _, tc := range cases {
		got := MatchingTemplateKeys(tc.query)
		if !slices.Equal(got, tc.want) {
			t.Errorf("MatchingTemplateKeys(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestResourceCardsHighlightsEN(t *testing.T) {
	for kind, entries := range cardCopy {
		if len(entries) == 0 {
			t.Fatalf("expected non-empty cardCopy for %q", kind)
		}
		for key, card := range entries {
			if card == nil || strings.TrimSpace(card.HighlightsEN) == "" {
				t.Fatalf("resource card %s/%s missing highlights_en", kind, key)
			}
		}
	}

	if got := MatchingCardKeys("skill", "variance sheets"); !slices.Contains(got, "reconciliation") {
		t.Fatalf("MatchingCardKeys(skill, variance sheets) = %v, want reconciliation", got)
	}
	if got := MatchingCardKeys("skill", "EXECUTIVE SLIDE DECKS"); !slices.Contains(got, "pptx-generator") {
		t.Fatalf("MatchingCardKeys(skill, EXECUTIVE SLIDE DECKS) = %v, want pptx-generator", got)
	}
	if got := MatchingCardKeys("plugin", "sitemaps & crawling"); !slices.Contains(got, "tavily") {
		t.Fatalf("MatchingCardKeys(plugin, sitemaps & crawling) = %v, want tavily", got)
	}
	if got := MatchingCardKeys("plugin", "PRICE HISTORY"); !slices.Contains(got, "hithink") {
		t.Fatalf("MatchingCardKeys(plugin, PRICE HISTORY) = %v, want hithink", got)
	}
}
