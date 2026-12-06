package service

import (
	"context"
	"strings"
	"testing"
)

func TestBuiltinCatalogHasIndustryAndTags(t *testing.T) {
	catalog, err := BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Entries) == 0 {
		t.Fatal("expected built-in templates")
	}
	for _, entry := range catalog.Entries {
		if entry.Content.Industry == "" {
			t.Fatalf("template %s missing industry", entry.Key)
		}
		if len(entry.Content.Tags) == 0 {
			t.Fatalf("template %s missing tags", entry.Key)
		}
	}
}

func TestTemplateIndustryAndTagValidation(t *testing.T) {
	base := TemplateContent{
		SchemaVersion: 1,
		Name:          "测试员工",
		Category:      "analytics",
		Industry:      "  finance ",
		Tags:          []string{" A股 ", "行情", "a股", ""},
		Instruction:   "整理行情",
		Examples:      []TemplateExample{{Key: "ex1", Text: "查询", Output: "结果", PackageKeys: []string{}}},
	}
	norm := normalizeTemplate(base)
	if norm.Industry != "finance" {
		t.Fatalf("expected trimmed industry, got %q", norm.Industry)
	}
	if len(norm.Tags) != 2 || norm.Tags[0] != "A股" || norm.Tags[1] != "行情" {
		t.Fatalf("unexpected normalized tags: %#v", norm.Tags)
	}
	if err := validateTemplate(norm, true); err != nil {
		t.Fatalf("expected valid template, got %v", err)
	}

	badIndustry := norm
	badIndustry.Industry = "unknown_sector"
	if err := validateTemplate(badIndustry, false); err == nil {
		t.Fatal("expected invalid industry error")
	}

	tooManyTags := norm
	tooManyTags.Tags = []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9", "t10", "t11"}
	if err := validateTemplate(tooManyTags, false); err == nil {
		t.Fatal("expected max tags error")
	}

	longTag := norm
	longTag.Tags = []string{strings.Repeat("标", 25)}
	if err := validateTemplate(longTag, false); err == nil {
		t.Fatal("expected overly long tag error")
	}
}

func TestTemplateListQueryValidation(t *testing.T) {
	svc := &TemplateService{}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Industry: "invalid"}); err == nil {
		t.Fatal("expected invalid industry query error")
	}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Tags: []string{strings.Repeat("a", 25)}}); err == nil {
		t.Fatal("expected invalid tag length query error")
	}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Tags: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}); err == nil {
		t.Fatal("expected too many tag filters error")
	}
}

func TestTemplateExamplesOptionalOnPublish(t *testing.T) {
	base := TemplateContent{
		SchemaVersion: 1,
		Name:          "测试员工",
		Category:      "office",
		Instruction:   "协助整理文档",
	}
	norm := normalizeTemplate(base)
	if norm.Examples == nil || len(norm.Examples) != 0 {
		t.Fatalf("expected empty non-nil default examples, got %#v", norm.Examples)
	}
	if err := validateTemplate(norm, true); err != nil {
		t.Fatalf("expected publish without examples to pass, got %v", err)
	}
	if err := validateTemplate(base, true); err != nil {
		t.Fatalf("expected publish with nil examples to pass, got %v", err)
	}

	incomplete := norm
	incomplete.Examples = []TemplateExample{{Key: "ex1", Title: "示例", Text: "任务", Output: "", PackageKeys: []string{}}}
	if err := validateTemplate(incomplete, false); err != nil {
		t.Fatalf("expected incomplete draft example to pass, got %v", err)
	}
	if err := validateTemplate(incomplete, true); err == nil {
		t.Fatal("expected incomplete published example to fail")
	}

	missingInstruction := norm
	missingInstruction.Instruction = "   "
	err := validateTemplate(missingInstruction, true)
	if err == nil || !strings.Contains(err.Error(), "请补齐岗位、分类和指令") {
		t.Fatalf("expected updated missing fields error, got %v", err)
	}
}
