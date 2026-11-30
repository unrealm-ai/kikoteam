package xiaohongshu

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestQRAndAccountUseSeparateRoutes(t *testing.T) {
	var scans atomic.Int32
	image := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/login/qrcode":
			scans.Add(1)
			if _, err := fmt.Fprintf(w, `{"success":true,"data":{"timeout":"4m0s","img":%q}}`, image); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		case "/api/v1/login/status":
			if _, err := fmt.Fprint(w, `{"success":true,"data":{"is_logged_in":true,"user_id":"account123","username":"测试号"}}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	client, err := NewClient(upstream.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	qr, err := client.NewQRCode(context.Background())
	if err != nil || qr.ExpiresInSeconds != 240 || qr.Image != image {
		t.Fatalf("unexpected QR: %+v, %v", qr, err)
	}
	for range 2 {
		a, err := client.Account(context.Background())
		if err != nil || !a.Verified() || a.ID != "account123" || a.Name != "测试号" {
			t.Fatalf("unexpected account: %+v, %v", a, err)
		}
	}
	if scans.Load() != 1 {
		t.Fatal("polling reissued QR")
	}
}

func TestRejectRedirectAndInvalidQR(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Store(true)
	}))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/login/status" {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
			return
		}
		if _, err := fmt.Fprint(w, `{"success":true,"data":{"timeout":"240","img":"data:image/svg+xml,<svg/>"}}`); err != nil {
			t.Errorf("write fixture response: %v", err)
		}
	}))
	defer upstream.Close()
	c, err := NewClient(upstream.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	if _, err = c.Account(context.Background()); !errors.Is(err, ErrUpstream) || redirected.Load() {
		t.Fatalf("redirect should not be followed: %v", err)
	}
	if _, err = c.NewQRCode(context.Background()); !errors.Is(err, ErrUpstream) {
		t.Fatalf("expected invalid QR error: %v", err)
	}
}

func TestLoggedInWithoutResolvedIdentity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/login/qrcode" {
			if _, err := fmt.Fprint(w, `{"success":true,"data":{"is_logged_in":true,"timeout":"0s"}}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
			return
		}
		if _, err := fmt.Fprint(w, `{"success":true,"data":{"is_logged_in":true,"username":"尚未核对"}}`); err != nil {
			t.Errorf("write fixture response: %v", err)
		}
	}))
	defer upstream.Close()
	c, err := NewClient(upstream.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	qr, err := c.NewQRCode(context.Background())
	if err != nil || !qr.LoggedIn || qr.Verified() || qr.ExpiresInSeconds != 0 || qr.Image != "" {
		t.Fatalf("invalid already-logged-in result: %+v, %v", qr, err)
	}
	a, err := c.Account(context.Background())
	if err != nil || !a.LoggedIn || a.Verified() {
		t.Fatalf("login without stable identity is not a verified account: %+v, %v", a, err)
	}
}
