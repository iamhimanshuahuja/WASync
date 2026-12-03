package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
)

// Activation from the dashboard: code -> device token in the keychain,
// cloud URL in settings, edition switches to cloud without a restart.
func TestActivateLicense(t *testing.T) {
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["code"] != "ABCDE-FGHJK-MNPQR" {
			w.WriteHeader(403)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_code"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"deviceToken": "device-secret", "workspaceName": "Acme"})
	}))
	defer cloud.Close()
	t.Cleanup(func() { _ = credentials.Set(credentials.DeviceToken, "") })

	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	c := signIn(t, o.last())

	type view struct {
		Edition       string
		CloudURL      string
		Activated     bool
		WorkspaceName string
	}
	var v view
	if c.json("GET", "/api/license", nil, &v); v.Edition != "community" || v.Activated {
		t.Fatalf("initial: %+v", v)
	}
	if code := c.json("POST", "/api/license/activate", map[string]string{"cloudUrl": "http://example.com", "code": "x"}, nil); code != 400 {
		t.Fatalf("insecure cloud URL accepted: %d", code)
	}
	if code := c.json("POST", "/api/license/activate", map[string]string{"cloudUrl": cloud.URL, "code": "WRONG"}, nil); code != 400 {
		t.Fatalf("wrong code: %d", code)
	}
	if code := c.json("POST", "/api/license/activate", map[string]string{"cloudUrl": cloud.URL, "code": "ABCDE-FGHJK-MNPQR"}, &v); code != 200 {
		t.Fatalf("activate: %d", code)
	}
	if !v.Activated || v.Edition != "cloud" || v.WorkspaceName != "Acme" || v.CloudURL != cloud.URL {
		t.Fatalf("after activation: %+v", v)
	}
	if tok, _ := credentials.Get(credentials.DeviceToken); tok != "device-secret" {
		t.Fatalf("token not in keychain: %q", tok)
	}
	if a.Settings.Get().CloudURL != cloud.URL {
		t.Fatal("cloud URL not saved")
	}
	if c.json("POST", "/api/license/deactivate", nil, &v); v.Activated {
		t.Fatalf("deactivate: %+v", v)
	}
}
