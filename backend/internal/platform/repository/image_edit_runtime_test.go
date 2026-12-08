package repository

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"testing"
)

const productPath = "uploads/product.png"
const recolorPrompt = "Edit the supplied product image. Recolor only the red body of the centered bottle to saturated green. Keep the black cap, white background, proportions and composition. Output a square PNG."

func productPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(384, 276, 640, 768), image.NewUniform(color.RGBA{R: 220, G: 30, B: 44, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(416, 226, 608, 276), image.Black, image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func uploadProduct(t *testing.T, call workRuntimeCall, server, base, token, conv string) (string, func()) {
	t.Helper()
	files := base + "/conversations/" + conv
	data := productPNG(t)
	name := path.Base(productPath)
	id := call("POST", files+"/attachments", map[string]any{"name": name, "size": len(data)}, "product-upload")["id"].(string)
	uploadRuntimeAttachment(t, server+files+"/attachments/"+id+"/upload", token, name, data)
	return id, func() {
		req, err := http.NewRequestWithContext(t.Context(), "GET", server+files+"/files/content?path="+url.QueryEscape(productPath), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "kiko_session", Value: token})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 || !bytes.Equal(raw, data) {
			t.Fatal("original product changed or inaccessible", res.StatusCode, err)
		}
	}
}

func mockEditImage(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	file, header, err := r.FormFile("image")
	if err != nil {
		t.Error(err)
		w.WriteHeader(400)
		return
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(file)
	if err != nil || header.Header.Get("Content-Type") != "image/png" || r.FormValue("n") != "1" || r.FormValue("size") != "1024x1024" || r.FormValue("response_format") != "b64_json" || r.FormValue("model") != "fixture" {
		t.Error("invalid multipart edit contract", err)
		w.WriteHeader(400)
		return
	}
	if r.FormValue("prompt") == recolorPrompt && !bytes.Equal(raw, productPNG(t)) {
		t.Error("supplier received different product bytes")
		w.WriteHeader(400)
		return
	}
	source, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Error(err)
		w.WriteHeader(400)
		return
	}
	out := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for y := range 1024 {
		for x := range 1024 {
			c := source.At(x*source.Bounds().Dx()/1024, y*source.Bounds().Dy()/1024)
			red, g, b, _ := c.RGBA()
			if red > 2*g && red > 2*b {
				c = color.RGBA{R: 22, G: 188, B: 53, A: 255}
			}
			out.Set(x, y, c)
		}
	}
	var encoded bytes.Buffer
	if err = png.Encode(&encoded, out); err != nil {
		t.Error(err)
		return
	}
	if err = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": encoded.Bytes()}}}); err != nil {
		t.Error(err)
	}
}

func verifyRecoloredProduct(t *testing.T, raw []byte) {
	t.Helper()
	img, e := png.Decode(bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	red, g, b, _ := img.At(512, 512).RGBA()
	if g <= red || g <= b {
		t.Fatalf("downloaded product body is not green: RGB %d %d %d", red>>8, g>>8, b>>8)
	}
	for _, p := range []image.Point{{64, 64}, {960, 960}} {
		r, g, b, _ := img.At(p.X, p.Y).RGBA()
		if min(r, g, b) < 0xc000 {
			t.Fatal("background changed", p)
		}
	}
}

func replyDesignerEdit(t *testing.T, w http.ResponseWriter, results []string, call func(string, any)) {
	t.Helper()
	if len(results) == 0 {
		call("work_item_get_current", map[string]string{})
		return
	}
	var item modelWorkItem
	if err := json.Unmarshal([]byte(results[0]), &item); err != nil || len(item.Files) != 1 || item.Version == "" {
		t.Errorf("missing transferred product file: %.300s", results[0])
		humanTextStream(t, w, "缺少商品图")
		return
	}
	args := map[string]any{"source": map[string]string{"kind": "work_file", "id": item.Files[0].ID}, "prompt": recolorPrompt, "request_key": "product-green-v1"}
	switch len(results) {
	case 1, 2:
		call("edit_image", args)
	case 3:
		p := generatedPath.FindString(results[1])
		if p == "" || !strings.Contains(results[1], "settled") || !strings.Contains(results[2], p) {
			t.Errorf("edit/replay mismatch: %.450s / %.450s", results[1], results[2])
			humanTextStream(t, w, "改色失败")
			return
		}
		call("save_artifact_to_task_card", map[string]string{"path": p})
	case 4:
		call("update_task_progress", map[string]string{"base_plan_version": "0", "summary": editProgressSummary})
	case 5:
		call("work_item_submit_result", map[string]any{"expected_version": item.Version, "result": "绿色瓶身", "completion_evidence": "已发布 PNG 原图", "file_paths": []string{generatedPath.FindString(results[1])}})
	default:
		humanTextStream(t, w, "已提交改色商品原图")
	}
}

const editProgressSummary = "已发布绿色瓶身商品原图。"
