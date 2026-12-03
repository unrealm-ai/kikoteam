package controller

import (
	"net/http/httptest"
	"slices"
	"testing"
)

func TestTemplateQueryIndustryAndRepeatedTags(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/official-agent-templates?industry=finance&tag=A%E8%82%A1&tag=%E8%A1%8C%E6%83%85", nil)
	q, err := templateQuery(req)
	if err != nil {
		t.Fatal(err)
	}
	if q.Industry != "finance" {
		t.Fatalf("expected industry=finance, got %q", q.Industry)
	}
	if !slices.Equal(q.Tags, []string{"A股", "行情"}) {
		t.Fatalf("unexpected tags: %#v", q.Tags)
	}

	dupIndustry := httptest.NewRequest("GET", "/api/v1/official-agent-templates?industry=finance&industry=retail", nil)
	if _, err := templateQuery(dupIndustry); err == nil {
		t.Fatal("expected duplicate industry error")
	}
}
