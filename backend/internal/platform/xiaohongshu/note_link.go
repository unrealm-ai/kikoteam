package xiaohongshu

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	ErrNoteLink = errors.New("请提供包含完整分享信息的小红书笔记链接")
	noteID      = regexp.MustCompile(`^[0-9a-f]{24}$`)
	noteToken   = regexp.MustCompile(`^[A-Za-z0-9_=-]+$`)
)

// NoteTarget contains provider identifiers. Do not expose Token in tool
// results, logs, or confirmation cards.
type NoteTarget struct {
	ID    string
	Token string
}

// ParseNoteLink accepts a resolved Xiaohongshu note URL. This function does
// not fetch the URL or guess missing credentials. Short links must be
// resolved separately by a Xiaohongshu-only resolver.
func ParseNoteLink(raw string) (NoteTarget, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Port() != "" {
		return NoteTarget{}, ErrNoteLink
	}
	switch strings.ToLower(u.Host) {
	case "www.xiaohongshu.com", "xiaohongshu.com":
	default:
		return NoteTarget{}, ErrNoteLink
	}
	if u.RawPath != "" {
		return NoteTarget{}, ErrNoteLink
	}
	path := strings.TrimSuffix(u.Path, "/")
	id, ok := strings.CutPrefix(path, "/explore/")
	if !ok {
		id, ok = strings.CutPrefix(path, "/discovery/item/")
	}
	if !ok || !noteID.MatchString(id) {
		return NoteTarget{}, ErrNoteLink
	}
	q, err := url.ParseQuery(u.RawQuery)
	tokens := q["xsec_token"]
	if err != nil || len(tokens) != 1 || len(tokens[0]) > 1024 || !noteToken.MatchString(tokens[0]) {
		return NoteTarget{}, ErrNoteLink
	}
	return NoteTarget{ID: id, Token: tokens[0]}, nil
}
