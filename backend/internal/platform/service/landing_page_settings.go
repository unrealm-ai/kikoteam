package service

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxLandingPageSuffixLength = 128
	MaxLandingPageHTMLBytes    = 2 << 20
)

type LandingPageSettings struct {
	Version      int64  `json:"version"`
	Enabled      bool   `json:"enabled"`
	ServeAtRoot  bool   `json:"serve_at_root"`
	PathSuffix   string `json:"path_suffix"`
	HTML         string `json:"html"`
	PublicOrigin string `json:"public_origin"`
	URL          string `json:"url"`
}

type LandingPageSettingsPatch struct {
	ExpectedVersion *int64  `json:"expected_version"`
	Enabled         *bool   `json:"enabled"`
	ServeAtRoot     *bool   `json:"serve_at_root"`
	PathSuffix      *string `json:"path_suffix"`
	HTML            *string `json:"html"`
}

type PublicLandingPage struct {
	Version    int64
	PathSuffix string
	HTML       string
	UpdatedAt  time.Time
}

type LandingPageSettingsRepository interface {
	ReadAdmin(context.Context, string) (LandingPageSettings, error)
	SaveAdmin(context.Context, string, int64, bool, *bool, string, string) (LandingPageSettings, error)
	ResolvePublic(context.Context, string) (PublicLandingPage, bool, error)
	ResolveRoot(context.Context) (PublicLandingPage, bool, error)
}

type LandingPageSettingsService struct {
	Store        LandingPageSettingsRepository
	PublicOrigin string
}

func (s *LandingPageSettingsService) Get(ctx context.Context, actor string) (LandingPageSettings, error) {
	out, err := s.Store.ReadAdmin(ctx, actor)
	if err != nil {
		return LandingPageSettings{}, err
	}
	return s.decorate(out), nil
}

func (s *LandingPageSettingsService) Save(ctx context.Context, actor string, p LandingPageSettingsPatch) (LandingPageSettings, error) {
	if p.ExpectedVersion == nil || *p.ExpectedVersion < 0 || p.Enabled == nil || p.PathSuffix == nil || p.HTML == nil {
		return LandingPageSettings{}, Fail("invalid_request", 400, "请提供当前版本、启用状态、路径后缀和 HTML 内容")
	}
	suffix, err := NormalizeLandingPageSuffix(*p.PathSuffix)
	if err != nil {
		return LandingPageSettings{}, err
	}
	html, err := NormalizeLandingPageHTML(*p.HTML)
	if err != nil {
		return LandingPageSettings{}, err
	}
	if *p.Enabled {
		if suffix == "" {
			return LandingPageSettings{}, Fail("landing_page_incomplete", 400, "启用落地页前请先配置访问路径后缀")
		}
		if html == "" {
			return LandingPageSettings{}, Fail("landing_page_incomplete", 400, "启用落地页前请先填写或上传 HTML 内容")
		}
	}
	out, err := s.Store.SaveAdmin(ctx, actor, *p.ExpectedVersion, *p.Enabled, p.ServeAtRoot, suffix, html)
	if err != nil {
		return LandingPageSettings{}, err
	}
	return s.decorate(out), nil
}

func (s *LandingPageSettingsService) ResolvePublic(ctx context.Context, suffix string) (PublicLandingPage, bool, error) {
	return s.Store.ResolvePublic(ctx, suffix)
}

func (s *LandingPageSettingsService) ResolveRoot(ctx context.Context) (PublicLandingPage, bool, error) {
	return s.Store.ResolveRoot(ctx)
}

func (s *LandingPageSettingsService) decorate(v LandingPageSettings) LandingPageSettings {
	origin := strings.TrimRight(strings.TrimSpace(s.PublicOrigin), "/")
	v.PublicOrigin = origin
	if origin != "" && v.PathSuffix != "" {
		v.URL = origin + "/" + v.PathSuffix
	} else {
		v.URL = ""
	}
	return v
}

var landingPageSegmentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

var reservedLandingPageSegments = map[string]struct{}{
	"angel":            {},
	"api":              {},
	"assets":           {},
	"blog":             {},
	"brand":            {},
	"channel-logos":    {},
	"content-assets":   {},
	"directory-guides": {},
	"docs":             {},
	"employee-avatars": {},
	"en":               {},
	"healthz":          {},
	"invite":           {},
	"livez":            {},
	"login":            {},
	"mcp":              {},
	"model-proxy":      {},
	"r":                {},
	"readyz":           {},
	"register":         {},
	"status":           {},
	"tasks":            {},
	"templates":        {},
	"webhooks":         {},
}

// IsReservedLandingPageSegment reports whether the first path segment belongs
// to KIKO's own API, protocol, health, static asset, auth, or SPA entry routes.
func IsReservedLandingPageSegment(segment string) bool {
	_, reserved := reservedLandingPageSegments[strings.ToLower(segment)]
	return reserved
}

// NormalizeLandingPageSuffix validates and canonicalizes a custom landing page
// path suffix such as "landing" or "promo/2026". Empty input stays empty so a
// disabled draft can be saved without a suffix; root "/" is explicitly rejected.
func NormalizeLandingPageSuffix(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", nil
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.ContainsAny(raw, "?#\\") {
		return "", Fail("invalid_landing_page_suffix", 400, "路径后缀只需填写域名后的路径部分，例如 landing，不能包含协议、参数或反斜杠")
	}
	trimmed := strings.Trim(lower, "/")
	if trimmed == "" {
		return "", Fail("invalid_landing_page_suffix", 400, "不能将根路径 / 配置为落地页后缀，请填写具体路径，例如 landing")
	}
	if len(trimmed) > MaxLandingPageSuffixLength {
		return "", Fail("invalid_landing_page_suffix", 400, "落地页路径后缀不能超过 128 个字符")
	}
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if !landingPageSegmentPattern.MatchString(seg) {
			return "", Fail("invalid_landing_page_suffix", 400, "路径后缀仅支持字母、数字、连字符（-）、下划线（_）及单斜杠（/），且不支持文件扩展名")
		}
	}
	if IsReservedLandingPageSegment(segments[0]) {
		return "", Fail("reserved_landing_page_suffix", 400, "该路径前缀为系统保留路径，请更换其他后缀")
	}
	return trimmed, nil
}

// NormalizeLandingPageHTML validates UTF-8 text bounds for stored landing HTML.
// Whitespace-only input normalizes to empty so disabled drafts do not retain
// invisible content.
func NormalizeLandingPageHTML(value string) (string, error) {
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", Fail("invalid_landing_page_html", 400, "HTML 内容必须是有效的 UTF-8 文本，且不能包含空字节")
	}
	if len(value) > MaxLandingPageHTMLBytes {
		return "", Fail("landing_page_html_too_large", 400, "落地页 HTML 内容不能超过 2 MB")
	}
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return value, nil
}

// LandingPageCandidateSuffix extracts an exact canonical landing page suffix
// from an incoming HTTP request path. It rejects root "/", repeated slashes,
// non-canonical uppercase paths, dotted/file-extension paths, and reserved
// system prefixes before any database lookup is attempted.
func LandingPageCandidateSuffix(reqPath string) (suffix string, trailingSlash bool, ok bool) {
	if len(reqPath) < 2 || reqPath[0] != '/' || strings.Contains(reqPath, "//") {
		return "", false, false
	}
	body := reqPath[1:]
	if strings.HasSuffix(body, "/") {
		trailingSlash = true
		body = strings.TrimSuffix(body, "/")
	}
	if body == "" || len(body) > MaxLandingPageSuffixLength {
		return "", false, false
	}
	segments := strings.Split(body, "/")
	for _, seg := range segments {
		if !landingPageSegmentPattern.MatchString(seg) {
			return "", false, false
		}
	}
	if IsReservedLandingPageSegment(segments[0]) {
		return "", false, false
	}
	return body, trailingSlash, true
}
