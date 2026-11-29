package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
)

func specFor(b []byte, ext string) xiaohongshu.MediaSpec {
	digest := sha256.Sum256(b)
	return xiaohongshu.MediaSpec{Size: int64(len(b)), Extension: ext, SHA256: hex.EncodeToString(digest[:])}
}

func TestStreamPublicationStagesOnlyGeneratedNamesAndValidatedBytes(t *testing.T) {
	png := []byte{137, 80, 78, 71, 13, 10, 26, 10, 1}
	mp4 := []byte{0, 0, 0, 20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0, 'm', 'p', '4', '2'}
	for _, tc := range []struct {
		data  []byte
		specs []xiaohongshu.MediaSpec
	}{
		{append(bytes.Clone(png), png...), []xiaohongshu.MediaSpec{specFor(png, ".png"), specFor(png, ".png")}},
		{mp4, []xiaohongshu.MediaSpec{specFor(mp4, ".mp4")}},
	} {
		names, err := publicationPaths(tc.specs)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := streamPublicationArchive(&b, bytes.NewReader(tc.data), tc.specs, names); err != nil {
			t.Fatal(err)
		}
		r := tar.NewReader(&b)
		offset := 0
		for i, name := range names {
			head, err := r.Next()
			if err != nil || head.Name != strings.TrimPrefix(name, "/tmp/") || strings.Contains(head.Name, "/") || head.Mode != 0644 {
				t.Fatalf("wrong staging entry: %v %v", head, err)
			}
			got, err := io.ReadAll(r)
			offsetEnd := offset + int(tc.specs[i].Size)
			if err != nil || !bytes.Equal(got, tc.data[offset:offsetEnd]) {
				t.Fatal("wrong staged content")
			}
			offset = offsetEnd
		}
		for _, broken := range [][]byte{append(bytes.Clone(tc.data), 'x'), tc.data[:len(tc.data)-1], append(bytes.Clone(tc.data[:len(tc.data)-1]), 'x')} {
			if err := streamPublicationArchive(io.Discard, bytes.NewReader(broken), tc.specs, names); err == nil {
				t.Fatal("unexpected bytes accepted")
			}
		}
	}
	if _, err := publicationPaths([]xiaohongshu.MediaSpec{{Extension: "../cookies.json"}}); err == nil {
		t.Fatal("invalid extension accepted")
	}
}

type zeroes struct{}

func (zeroes) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestStreamPublicationExact500MBWithoutBuffering(t *testing.T) {
	prefix := []byte{0, 0, 0, 20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0, 'm', 'p', '4', '2'}
	const size = 500_000_000
	body := func() io.Reader {
		return io.MultiReader(bytes.NewReader(prefix), io.LimitReader(zeroes{}, size-int64(len(prefix))))
	}
	h := sha256.New()
	if n, err := io.Copy(h, body()); err != nil || n != size {
		t.Fatalf("%d %v", n, err)
	}
	files := []xiaohongshu.MediaSpec{{Size: size, Extension: ".mp4", SHA256: hex.EncodeToString(h.Sum(nil))}}
	paths, err := publicationPaths(files)
	if err != nil {
		t.Fatal(err)
	}
	if err := streamPublicationArchive(io.Discard, body(), files, paths); err != nil {
		t.Fatal(err)
	}
}
