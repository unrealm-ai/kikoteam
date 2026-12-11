package service

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeLandingPageSuffix(t *testing.T) {
	valid := map[string]string{
		"":                  "",
		"   ":               "",
		"landing":           "landing",
		" /Landing/ ":       "landing",
		"promo/spring-2026": "promo/spring-2026",
		"/Promo/Q1_launch/": "promo/q1_launch",
		"a":                 "a",
		strings.Repeat("a", MaxLandingPageSuffixLength): strings.Repeat("a", MaxLandingPageSuffixLength),
	}
	for input, want := range valid {
		got, err := NormalizeLandingPageSuffix(input)
		if err != nil || got != want {
			t.Errorf("NormalizeLandingPageSuffix(%q) = (%q, %v), want (%q, nil)", input, got, err, want)
		}
	}

	invalid := []struct {
		input string
		code  string
	}{
		{"/", "invalid_landing_page_suffix"},
		{"///", "invalid_landing_page_suffix"},
		{"landing//page", "invalid_landing_page_suffix"},
		{"landing.html", "invalid_landing_page_suffix"},
		{"../landing", "invalid_landing_page_suffix"},
		{".well-known/test", "invalid_landing_page_suffix"},
		{"-landing", "invalid_landing_page_suffix"},
		{"_landing", "invalid_landing_page_suffix"},
		{"landing page", "invalid_landing_page_suffix"},
		{"landing?x=1", "invalid_landing_page_suffix"},
		{"landing#top", "invalid_landing_page_suffix"},
		{"https://kikoteam.com/landing", "invalid_landing_page_suffix"},
		{"http://kikoteam.com/landing", "invalid_landing_page_suffix"},
		{`landing\page`, "invalid_landing_page_suffix"},
		{"落地页", "invalid_landing_page_suffix"},
		{strings.Repeat("a", MaxLandingPageSuffixLength+1), "invalid_landing_page_suffix"},
		{"angel", "reserved_landing_page_suffix"},
		{"angel/apply", "reserved_landing_page_suffix"},
		{"en/angel", "reserved_landing_page_suffix"},
		{"api", "reserved_landing_page_suffix"},
		{"api/v1", "reserved_landing_page_suffix"},
		{"API/custom", "reserved_landing_page_suffix"},
		{"assets", "reserved_landing_page_suffix"},
		{"assets/landing", "reserved_landing_page_suffix"},
		{"blog", "reserved_landing_page_suffix"},
		{"blog/ai-employee-guide", "reserved_landing_page_suffix"},
		{"brand", "reserved_landing_page_suffix"},
		{"channel-logos", "reserved_landing_page_suffix"},
		{"content-assets", "reserved_landing_page_suffix"},
		{"directory-guides", "reserved_landing_page_suffix"},
		{"docs", "reserved_landing_page_suffix"},
		{"docs/quickstart", "reserved_landing_page_suffix"},
		{"employee-avatars", "reserved_landing_page_suffix"},
		{"en", "reserved_landing_page_suffix"},
		{"en/docs", "reserved_landing_page_suffix"},
		{"en/blog", "reserved_landing_page_suffix"},
		{"healthz", "reserved_landing_page_suffix"},
		{"readyz", "reserved_landing_page_suffix"},
		{"livez", "reserved_landing_page_suffix"},
		{"status", "reserved_landing_page_suffix"},
		{"invite", "reserved_landing_page_suffix"},
		{"invite/abc", "reserved_landing_page_suffix"},
		{"login", "reserved_landing_page_suffix"},
		{"login/sso", "reserved_landing_page_suffix"},
		{"register", "reserved_landing_page_suffix"},
		{"register/new", "reserved_landing_page_suffix"},
		{"tasks", "reserved_landing_page_suffix"},
		{"tasks/123", "reserved_landing_page_suffix"},
		{"templates", "reserved_landing_page_suffix"},
		{"templates/business-analyst", "reserved_landing_page_suffix"},
		{"en/templates", "reserved_landing_page_suffix"},
		{"r", "reserved_landing_page_suffix"},
		{"r/code", "reserved_landing_page_suffix"},
		{"mcp/custom", "reserved_landing_page_suffix"},
		{"webhooks/feishu", "reserved_landing_page_suffix"},
		{"model-proxy/v1", "reserved_landing_page_suffix"},
	}
	for _, tc := range invalid {
		got, err := NormalizeLandingPageSuffix(tc.input)
		var svcErr *Error
		if !errors.As(err, &svcErr) || svcErr.Status != 400 || svcErr.Code != tc.code {
			t.Errorf("NormalizeLandingPageSuffix(%q) = (%q, %v), want 400 %s", tc.input, got, err, tc.code)
		}
	}
}

func TestNormalizeLandingPageHTML(t *testing.T) {
	if got, err := NormalizeLandingPageHTML("  \n\t  "); err != nil || got != "" {
		t.Fatalf("whitespace-only HTML = (%q, %v), want empty", got, err)
	}
	const sample = "<!doctype html><html><body><h1>KIKO</h1></body></html>"
	if got, err := NormalizeLandingPageHTML(sample); err != nil || got != sample {
		t.Fatalf("valid HTML = (%q, %v), want exact match", got, err)
	}
	exactMax := strings.Repeat("a", MaxLandingPageHTMLBytes)
	if got, err := NormalizeLandingPageHTML(exactMax); err != nil || len(got) != MaxLandingPageHTMLBytes {
		t.Fatalf("exact max HTML failed: len=%d err=%v", len(got), err)
	}
	if _, err := NormalizeLandingPageHTML(exactMax + "a"); !isServiceErrorCode(err, "landing_page_html_too_large") {
		t.Fatalf("oversize HTML err = %v, want landing_page_html_too_large", err)
	}
	if _, err := NormalizeLandingPageHTML("<p>\x00</p>"); !isServiceErrorCode(err, "invalid_landing_page_html") {
		t.Fatalf("NUL byte HTML err = %v, want invalid_landing_page_html", err)
	}
	if _, err := NormalizeLandingPageHTML(string([]byte{0xff, 0xfe})); !isServiceErrorCode(err, "invalid_landing_page_html") {
		t.Fatalf("invalid UTF-8 HTML err = %v, want invalid_landing_page_html", err)
	}
}

func TestLandingPageCandidateSuffix(t *testing.T) {
	cases := []struct {
		path         string
		wantSuffix   string
		wantTrailing bool
		wantOK       bool
	}{
		{"/", "", false, false},
		{"/landing", "landing", false, true},
		{"/landing/", "landing", true, true},
		{"/promo/spring-2026", "promo/spring-2026", false, true},
		{"/promo/spring-2026/", "promo/spring-2026", true, true},
		{"/Landing", "", false, false},
		{"/landing//", "", false, false},
		{"//landing", "", false, false},
		{"/landing.html", "", false, false},
		{"/assets/app.js", "", false, false},
		{"/docs", "", false, false},
		{"/docs/quickstart/", "", false, false},
		{"/blog", "", false, false},
		{"/blog/post/", "", false, false},
		{"/en/docs/", "", false, false},
		{"/en/blog/", "", false, false},
		{"/content-assets/site.css", "", false, false},
		{"/tasks/token", "", false, false},
		{"/templates", "", false, false},
		{"/templates/business-analyst/", "", false, false},
		{"/en/templates/", "", false, false},
		{"/r/code", "", false, false},
		{"/invite/token", "", false, false},
		{"/login", "", false, false},
		{"/login/", "", false, false},
		{"/register", "", false, false},
		{"/register/", "", false, false},
		{"/api/v1/me", "", false, false},
		{"/healthz", "", false, false},
		{"/webhooks/feishu", "", false, false},
		{"/mcp/task-delegation", "", false, false},
		{"/model-proxy/v1/chat", "", false, false},
	}
	for _, tc := range cases {
		suffix, trailing, ok := LandingPageCandidateSuffix(tc.path)
		if suffix != tc.wantSuffix || trailing != tc.wantTrailing || ok != tc.wantOK {
			t.Errorf("LandingPageCandidateSuffix(%q) = (%q, %t, %t), want (%q, %t, %t)",
				tc.path, suffix, trailing, ok, tc.wantSuffix, tc.wantTrailing, tc.wantOK)
		}
	}
}

func isServiceErrorCode(err error, code string) bool {
	var svcErr *Error
	return errors.As(err, &svcErr) && svcErr.Code == code
}
