package xiaohongshu

import "testing"

func TestParseNoteLink(t *testing.T) {
	const id = "0123456789abcdef01234567"
	base := "https://www.xiaohongshu.com/explore/" + id
	for _, link := range []string{
		base + "?xsec_token=token_123%3D",
		"https://xiaohongshu.com/discovery/item/" + id + "?xsec_token=token_123=",
	} {
		got, err := ParseNoteLink(link)
		if err != nil || got != (NoteTarget{ID: id, Token: "token_123="}) {
			t.Fatalf("parse %q: %#v, %v", link, got, err)
		}
	}
	for _, link := range []string{
		id, base, base + "?xsec_token=", base + "?xsec_token=one&xsec_token=two",
		"https://xhslink.com/example",
		"https://www.xiaohongshu.com.example/explore/" + id + "?xsec_token=one",
		"https://userinfo@www.xiaohongshu.com/explore/" + id + "?xsec_token=one",
		base + "/extra?xsec_token=one",
	} {
		if _, err := ParseNoteLink(link); err == nil {
			t.Errorf("accepted invalid or unresolved target %q", link)
		}
	}
}
