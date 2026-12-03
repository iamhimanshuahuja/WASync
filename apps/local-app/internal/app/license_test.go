package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
)

const testKey = "WASYNC-ABCDE-FGHJK-MNPQR-STUVW-XYZ23"

// fakeLicenseServer stands in for the activate-device and device-config edge functions.
func fakeLicenseServer(t *testing.T, revoked *bool) *httptest.Server {
	cfg := map[string]any{
		"deviceName": "mac", "workspaceName": "Acme",
		"license": map[string]any{"status": "active", "planId": "starter", "planName": "Starter", "quota": 5000, "used": 12, "maxDevices": 2,
			"periodStart": "2026-12-01T00:00:00Z", "periodEnd": "2027-01-01T00:00:00Z", "expiresAt": "2027-12-01T00:00:00Z"},
		"waha": map[string]any{"baseUrl": "https://waha.acme.test", "session": "acme", "apiKey": "waha-secret"},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/activate-device":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["code"] != testKey {
				w.WriteHeader(403)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_code"})
				return
			}
			out := map[string]any{"deviceToken": "device-secret"}
			for k, v := range cfg {
				out[k] = v
			}
			_ = json.NewEncoder(w).Encode(out)
		case "/device-config":
			if r.Header.Get("Authorization") != "Bearer device-secret" || *revoked {
				w.WriteHeader(403)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "device_not_active"})
				return
			}
			_ = json.NewEncoder(w).Encode(cfg)
		default:
			http.NotFound(w, r)
		}
	}))
}

// License key from the portal -> device token in the keychain, plan details,
// operator-managed WAHA applied and locked; campaigns blocked until then.
func TestLicenseActivationFlow(t *testing.T) {
	revoked := false
	cloud := fakeLicenseServer(t, &revoked)
	defer cloud.Close()
	t.Cleanup(func() {
		_ = credentials.Set(credentials.DeviceToken, "")
		_ = credentials.Set(credentials.WAHAAPIKey, "")
	})

	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	c := signIn(t, o.last())
	if _, err := a.Settings.Update(func(s *config.Settings) { s.CloudURL = cloud.URL }); err != nil {
		t.Fatal(err)
	}

	type plan struct {
		PlanName    string
		Quota, Used int
	}
	type state struct {
		Edition       string
		Activated     bool
		Revoked       bool
		WorkspaceName string
		WAHAManaged   bool
		License       *plan
	}
	var st state
	if c.json("GET", "/api/license", nil, &st); st.Edition != "cloud" || st.Activated {
		t.Fatalf("initial: %+v", st)
	}
	// Not activated: campaigns can't be created.
	if code := c.json("POST", "/api/campaigns", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("campaign before activation: %d", code)
	}
	if code := c.json("POST", "/api/license/activate", map[string]string{"key": "WRONG"}, nil); code != 400 {
		t.Fatalf("wrong key: %d", code)
	}
	if code := c.json("POST", "/api/license/activate", map[string]string{"key": testKey}, &st); code != 200 {
		t.Fatalf("activate: %d", code)
	}
	if !st.Activated || st.WorkspaceName != "Acme" || st.License == nil || st.License.PlanName != "Starter" || st.License.Quota != 5000 || !st.WAHAManaged {
		t.Fatalf("after activation: %+v %+v", st, st.License)
	}
	if tok, _ := credentials.Get(credentials.DeviceToken); tok != "device-secret" {
		t.Fatalf("token not in keychain: %q", tok)
	}
	// WAHA connection applied from the server and locked for the user.
	s := a.Settings.Get()
	if key, _ := credentials.Get(credentials.WAHAAPIKey); s.WAHABaseURL != "https://waha.acme.test" || s.WAHASession != "acme" || key != "waha-secret" {
		t.Fatalf("waha not applied: %s %s %q", s.WAHABaseURL, s.WAHASession, key)
	}
	if code := c.json("PUT", "/api/credentials/waha", map[string]string{"apiKey": "mine"}, nil); code != 403 {
		t.Fatalf("managed WAHA key editable: %d", code)
	}
	s.WAHABaseURL = "http://evil.test"
	c.json("PUT", "/api/settings", s, nil)
	if a.Settings.Get().WAHABaseURL != "https://waha.acme.test" {
		t.Fatal("managed WAHA URL editable via settings")
	}
	// Activated: campaigns allowed (fails on validation, not on license).
	if code := c.json("POST", "/api/campaigns", map[string]any{"name": "x"}, nil); code == 403 {
		t.Fatal("campaign still blocked after activation")
	}
	// Revoked in the portal: the next check asks for a new key again.
	revoked = true
	if c.json("GET", "/api/license?refresh=1", nil, &st); !st.Revoked || st.WAHAManaged {
		t.Fatalf("revocation not detected: %+v", st)
	}
	if code := c.json("POST", "/api/campaigns", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("campaign after revoke: %d", code)
	}
	if c.json("POST", "/api/license/deactivate", nil, &st); st.Activated {
		t.Fatalf("deactivate: %+v", st)
	}
}
