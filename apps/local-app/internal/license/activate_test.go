package license

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateCloudURL(t *testing.T) {
	for in, ok := range map[string]bool{
		"https://x.supabase.co/functions/v1/": true,
		"http://127.0.0.1:54321/functions/v1": true,
		"http://localhost:54321/functions/v1": true,
		"http://example.com/functions/v1":     false,
		"ftp://x":                             false,
		"not a url":                           false,
	} {
		_, err := ValidateCloudURL(in)
		if (err == nil) != ok {
			t.Errorf("%q: err=%v, want ok=%v", in, err, ok)
		}
	}
}

func TestActivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/activate-device" {
			http.NotFound(w, r)
			return
		}
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch in["code"] {
		case "GOOD":
			if in["platform"] != Platform() || in["name"] != "mac" {
				t.Errorf("bad request body %v", in)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"deviceToken": "tok", "workspaceName": "Acme"})
		case "FULL":
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "device_limit_reached"})
		default:
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_code"})
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	a, err := Activate(ctx, srv.URL, " GOOD ", "mac", "1.0")
	if err != nil || a.DeviceToken != "tok" || a.Config.WorkspaceName != "Acme" {
		t.Fatalf("activate: %+v %v", a, err)
	}
	if _, err := Activate(ctx, srv.URL, "BAD", "mac", "1.0"); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("want ErrInvalidCode, got %v", err)
	}
	if _, err := Activate(ctx, srv.URL, "FULL", "mac", "1.0"); !errors.Is(err, ErrDeviceLimit) {
		t.Fatalf("want ErrDeviceLimit, got %v", err)
	}
	if _, err := Activate(ctx, "http://example.com", "GOOD", "mac", "1.0"); !errors.Is(err, ErrInsecureURL) {
		t.Fatalf("want ErrInsecureURL, got %v", err)
	}
}
