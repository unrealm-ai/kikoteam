package xiaohongshu

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestWriteProviderContractDoesNotFetchArbitraryPaths(t *testing.T) {
	wantComment := Comment{FeedID: "123456789012345678901234", Token: "share-token", Content: "fixture"}
	wantPublish := StagedPublish{Title: "题", Content: "正文", Paths: []string{"/tmp/kiko-publication-fixture-0.png"}}
	calls := make(chan string, 3)
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "fixture auth", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/feeds/comment":
			var got Comment
			if json.NewDecoder(r.Body).Decode(&got) != nil || got != wantComment {
				http.Error(w, "fixture comment", 400)
				return
			}
			if _, err := fmt.Fprint(w, `{"success":true,"data":{"success":true,"feed_id":"123456789012345678901234"}}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		case "/api/v1/publish":
			var got StagedPublish
			if json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(got, wantPublish) {
				http.Error(w, "fixture publish", 400)
				return
			}
			if _, err := fmt.Fprint(w, `{"success":true,"data":{"status":"发布完成"}}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer r.Close()
	c, err := NewClient(r.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	if err := c.SendComment(t.Context(), wantComment); err != nil {
		t.Fatal(err)
	}
	if err := c.SendStagedPublish(t.Context(), wantPublish); err != nil {
		t.Fatal(err)
	}
	unsafe := wantPublish
	unsafe.Paths = []string{"http://localhost/image.png"}
	if err := c.SendStagedPublish(t.Context(), unsafe); err == nil || len(calls) != 2 {
		t.Fatal("arbitrary URL dispatched")
	}
}

func TestStagedVideoProviderContract(t *testing.T) {
	calls := 0
	const staged = "/tmp/kiko-publication-fixture.mp4"
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		var got map[string]string
		if req.URL.Path != "/api/v1/publish_video" || req.Method != "POST" ||
			req.Header.Get("Authorization") != "Bearer fixture" || json.NewDecoder(req.Body).Decode(&got) != nil ||
			!reflect.DeepEqual(got, map[string]string{"video": staged, "title": "题", "content": "正文"}) {
			http.Error(w, "wrong request", 400)
			return
		}
		if _, err := fmt.Fprint(w, `{"success":true,"data":{"status":"发布完成"}}`); err != nil {
			t.Errorf("write fixture response: %v", err)
		}
	}))
	defer r.Close()
	c, err := NewClient(r.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	if err := c.SendStagedVideo(t.Context(), "题", "正文", staged); err != nil {
		t.Fatal(err)
	}
	if err := c.SendStagedVideo(t.Context(), "题", "正文", "/tmp/other.mp4"); err == nil || calls != 1 {
		t.Fatal("untrusted video path dispatched")
	}
}

func TestMediaLimitsPerFile(t *testing.T) {
	req := MediaRequest{AccountID: "account", Title: "题", Content: "正文"}
	image := MediaSpec{Size: 32_000_000, SHA256: strings.Repeat("a", 64), Extension: ".png"}
	for range 9 {
		req.Files = append(req.Files, image)
	}
	if n, ok := req.Size(); !ok || n != 288_000_000 {
		t.Fatalf("nine exact-size images: %d %v", n, ok)
	}
	req.Files[8].Size++
	if _, ok := req.Size(); ok {
		t.Fatal("oversize image accepted")
	}
	req.Files = []MediaSpec{{Size: 500_000_000, SHA256: image.SHA256, Extension: ".mp4"}}
	if n, ok := req.Size(); !ok || n != 500_000_000 {
		t.Fatalf("exact-size video: %d %v", n, ok)
	}
	req.Files = append(req.Files, image)
	if _, ok := req.Size(); ok {
		t.Fatal("mixed media accepted")
	}
	req.Files = req.Files[:1]
	req.Files[0].Size++
	if _, ok := req.Size(); ok {
		t.Fatal("oversize video accepted")
	}
}

func TestRuntimePublishStreamsRawMedia(t *testing.T) {
	png := []byte{137, 80, 78, 71, 13, 10, 26, 10, 1}
	digest := sha256.Sum256(png)
	file := MediaSpec{Size: int64(len(png)), SHA256: hex.EncodeToString(digest[:]), Extension: ".png"}
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var meta MediaRequest
		raw, err := base64.RawURLEncoding.DecodeString(req.Header.Get(MediaMetadataHeader))
		got, readErr := io.ReadAll(req.Body)
		if err != nil || readErr != nil || json.Unmarshal(raw, &meta) != nil ||
			req.Method != "POST" || req.URL.Path != "/v1/employees/01234567-89ab-cdef-0123-456789abcdef/write-media" ||
			req.Header.Get("Content-Type") != "application/octet-stream" || req.ContentLength != file.Size ||
			req.Header.Get("Authorization") != "Bearer fixture" || meta.AccountID != "account" ||
			len(meta.Files) != 1 || meta.Files[0] != file || !bytes.Equal(got, png) {
			http.Error(w, "wrong media transport", 400)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer r.Close()
	c, err := NewRuntimeClient(r.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	err = c.Write(t.Context(), "01234567-89ab-cdef-0123-456789abcdef", Write{
		AccountID: "account", Publish: &Publish{Title: "题", Content: "正文",
			Media: []Media{{MediaSpec: file, Reader: io.NopCloser(bytes.NewReader(png))}}},
	})
	if err != nil {
		t.Fatal(err)
	}
}
