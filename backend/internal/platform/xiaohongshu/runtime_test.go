package xiaohongshu

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRuntimeClient(t *testing.T) {
	const employee = "68982fd9-7257-44ba-b0ad-c05fac681449"
	var requests atomic.Int32
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Header.Get("Authorization") != "Bearer private-runtime-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch req.Method + " " + req.URL.Path {
		case "POST /v1/employees/" + employee + "/scan":
			if _, err := fmt.Fprint(w, `{"img":"data:image/png;base64,fixture","expires_in_seconds":240}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		case "GET /v1/employees/" + employee + "/account":
			if _, err := fmt.Fprint(w, `{"is_logged_in":true,"username":"demo","user_id":"account-1"}`); err != nil {
				t.Errorf("write fixture response: %v", err)
			}
		default:
			http.NotFound(w, req)
		}
	}))
	defer r.Close()
	client, err := NewRuntimeClient(r.URL, "private-runtime-token")
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	if _, err := client.Account(context.Background(), "../account"); err == nil || requests.Load() != 0 {
		t.Fatal("invalid employee must not issue HTTP requests")
	}
	scan, err := client.Scan(context.Background(), employee)
	if err != nil || scan.ExpiresInSeconds != 240 {
		t.Fatalf("scan: %#v, %v", scan, err)
	}
	a, err := client.Account(context.Background(), employee)
	if err != nil || !a.Verified() || a.ID != "account-1" || requests.Load() != 2 {
		t.Fatalf("account: %#v, %v", a, err)
	}
}
