package controller

import (
	"net/http/httptest"
	"slices"
	"testing"
)

func TestTemplateQueryIndustryAndRepeatedTags(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/official-agent-templates?industry=ecommerce&category=ecommerce_visual_design&tag=%E8%A7%86%E8%A7%89%E8%A7%86%E9%A2%91&tag=%E4%BA%BA%E5%B7%A5%E5%AE%A1%E6%89%B9", nil)
	q, err := templateQuery(req)
	if err != nil {
		t.Fatal(err)
	}
	if q.Industry != "ecommerce" || q.Category != "ecommerce_visual_design" {
		t.Fatalf("expected ecommerce/ecommerce_visual_design, got %q/%q", q.Industry, q.Category)
	}
	if !slices.Equal(q.Tags, []string{"视觉视频", "人工审批"}) {
		t.Fatalf("unexpected tags: %#v", q.Tags)
	}

	dupIndustry := httptest.NewRequest("GET", "/api/v1/official-agent-templates?industry=ecommerce&industry=software", nil)
	if _, err := templateQuery(dupIndustry); err == nil {
		t.Fatal("expected duplicate industry error")
	}
}
