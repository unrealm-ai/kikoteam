package service

import (
	"context"
	"slices"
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
		if !IsValidTemplateIndustry(entry.Content.Industry) {
			t.Fatalf("template %s has invalid industry %q", entry.Key, entry.Content.Industry)
		}
		if !IsValidTemplateCategoryForIndustry(entry.Content.Industry, entry.Content.Category) {
			t.Fatalf("template %s has mismatched category %q for industry %q", entry.Key, entry.Content.Category, entry.Content.Industry)
		}
		if len(entry.Content.Tags) < MinPublishTemplateTags || len(entry.Content.Tags) > MaxTemplateTags {
			t.Fatalf("template %s tags count = %d, want %d..%d", entry.Key, len(entry.Content.Tags), MinPublishTemplateTags, MaxTemplateTags)
		}
		dims := map[string]bool{}
		for _, tag := range entry.Content.Tags {
			def, ok := CanonicalTemplateTag(tag)
			if !ok {
				t.Fatalf("template %s uses non-canonical tag %q", entry.Key, tag)
			}
			dims[def.Dimension] = true
		}
		if len(dims) < MinPublishTemplateTagDimensions {
			t.Fatalf("template %s covers %d tag dimensions, want at least %d", entry.Key, len(dims), MinPublishTemplateTagDimensions)
		}
	}
}

func TestTemplateIndustryAndTagValidation(t *testing.T) {
	base := TemplateContent{
		SchemaVersion: 1,
		Name:          "测试电商视觉设计师",
		Industry:      "  retail ",
		Category:      "ecommerce_visual_design",
		Tags:          []string{" im与文档 ", "视觉视频", "IM与文档", "人工审批", ""},
		Instruction:   "设计商品主图与详情视觉",
		Examples:      []TemplateExample{{Key: "ex1", Text: "生成主图", Output: "主图方案", PackageKeys: []string{}}},
	}
	norm := normalizeTemplate(base)
	if norm.Industry != "ecommerce" {
		t.Fatalf("expected legacy retail normalized to ecommerce, got %q", norm.Industry)
	}
	wantTags := []string{"视觉视频", "人工审批", "IM与文档"}
	if !slices.Equal(norm.Tags, wantTags) {
		t.Fatalf("unexpected normalized tags: got %#v, want %#v", norm.Tags, wantTags)
	}
	if err := validateTemplate(norm, true); err != nil {
		t.Fatalf("expected valid template, got %v", err)
	}

	// Infer industry from subcategory when omitted.
	inferred := normalizeTemplate(TemplateContent{
		SchemaVersion: 1,
		Name:          "全栈工程师",
		Category:      "software_fullstack",
		Tags:          []string{"代码研发", "代码与仓库"},
		Instruction:   "完成前后端开发",
	})
	if inferred.Industry != "software" {
		t.Fatalf("expected inferred industry software, got %q", inferred.Industry)
	}
	if err := validateTemplate(inferred, true); err != nil {
		t.Fatalf("expected inferred template valid, got %v", err)
	}

	// Legacy internet industry normalizes based on category.
	legacyMarketing := normalizeTemplate(TemplateContent{
		SchemaVersion: 1,
		Name:          "内容运营",
		Industry:      "internet",
		Category:      "marketing_content",
		Tags:          []string{"文案创作", "多渠道分发"},
		Instruction:   "撰写多渠道内容",
	})
	if legacyMarketing.Industry != "content_marketing" {
		t.Fatalf("expected content_marketing, got %q", legacyMarketing.Industry)
	}

	// Draft allows 0 tags and empty industry/category.
	draft := normalizeTemplate(TemplateContent{
		SchemaVersion: 1,
		Name:          "草稿模板",
	})
	if err := validateTemplate(draft, false); err != nil {
		t.Fatalf("expected draft without industry/category/tags valid, got %v", err)
	}
	if err := validateTemplate(draft, true); err == nil {
		t.Fatal("expected publish without industry/category/tags to fail")
	}

	// Reject unknown industry.
	badIndustry := norm
	badIndustry.Industry = "unknown_sector"
	if err := validateTemplate(badIndustry, false); err == nil {
		t.Fatal("expected invalid industry error")
	}

	// Reject mismatched industry + subcategory.
	mismatched := norm
	mismatched.Industry = "software"
	mismatched.Category = "ecommerce_operations"
	if err := validateTemplate(mismatched, false); err == nil {
		t.Fatal("expected mismatched industry/category error")
	}

	// Reject non-canonical freeform tag.
	freeformTag := norm
	freeformTag.Tags = []string{"视觉视频", "随便写的标签"}
	if err := validateTemplate(freeformTag, false); err == nil {
		t.Fatal("expected non-canonical tag error")
	}

	// Reject more than 5 tags.
	tooManyTags := norm
	tooManyTags.Tags = []string{"数据分析", "文案创作", "定时巡检", "人工审批", "开箱即用", "表格与PPT"}
	if err := validateTemplate(tooManyTags, false); err == nil {
		t.Fatal("expected max 5 tags error")
	}

	// Reject fewer than 2 tags on publish (allowed in draft).
	tooFewTags := norm
	tooFewTags.Tags = []string{"视觉视频"}
	if err := validateTemplate(tooFewTags, false); err != nil {
		t.Fatalf("expected 1 canonical tag allowed in draft, got %v", err)
	}
	if err := validateTemplate(tooFewTags, true); err == nil {
		t.Fatal("expected min 2 tags error on publish")
	}

	// Reject tags from only 1 dimension on publish (allowed in draft).
	singleDim := norm
	singleDim.Tags = []string{"数据分析", "文案创作"}
	if err := validateTemplate(singleDim, false); err != nil {
		t.Fatalf("expected single-dimension tags allowed in draft, got %v", err)
	}
	if err := validateTemplate(singleDim, true); err == nil {
		t.Fatal("expected multi-dimension requirement error on publish")
	}
}

func TestTemplateListQueryValidation(t *testing.T) {
	svc := &TemplateService{}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Industry: "invalid"}); err == nil {
		t.Fatal("expected invalid industry query error")
	}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Category: "invalid_subcat"}); err == nil {
		t.Fatal("expected invalid category query error")
	}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Tags: []string{strings.Repeat("a", 25)}}); err == nil {
		t.Fatal("expected invalid tag length query error")
	}
	tooMany := make([]string, MaxTemplateQueryTags+1)
	for i := range tooMany {
		tooMany[i] = "t" + strings.Repeat("x", i%3+1) + string(rune('a'+i))
	}
	if _, err := svc.List(context.Background(), "", "actor", TemplateQuery{Page: 1, PageSize: 20, Tags: tooMany}); err == nil {
		t.Fatal("expected too many tag filters error")
	}
}

func TestTemplateExamplesOptionalOnPublish(t *testing.T) {
	base := TemplateContent{
		SchemaVersion: 1,
		Name:          "测试员工",
		Industry:      "general",
		Category:      "general_meeting",
		Tags:          []string{"流程跟进", "开箱即用"},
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
