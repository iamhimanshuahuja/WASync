package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
)

func TestMain(m *testing.M) {
	credentials.UseMock()
	os.Exit(m.Run())
}

type opened struct {
	mu   sync.Mutex
	urls []string
}

func (o *opened) open(u string) error {
	o.mu.Lock()
	o.urls = append(o.urls, u)
	o.mu.Unlock()
	return nil
}
func (o *opened) last() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.urls) == 0 {
		return ""
	}
	return o.urls[len(o.urls)-1]
}
func (o *opened) count() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.urls) }

func writeSettings(t *testing.T, dir string, port int, auto bool) {
	t.Helper()
	s := config.Defaults()
	s.PreferredPort, s.AutoSelectPort = port, auto
	b, _ := json.Marshal(s)
	os.WriteFile(dir+"/settings.json", b, 0o600)
}

func freePort(t *testing.T) int {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

func start(t *testing.T, dir string, o *opened) *App {
	t.Helper()
	a, err := Start(Options{DataDir: dir, Version: "test", OpenBrowser: o.open})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Exit)
	return a
}

// client simulates the browser: it follows the launch URL, exchanges the
// fragment token exactly like launch.js does, and keeps the cookie.
type client struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func signIn(t *testing.T, launchURL string) *client {
	t.Helper()
	u, _ := url.Parse(launchURL)
	base := u.Scheme + "://" + u.Host
	if u.Path != "/auth/launch" || !strings.HasPrefix(u.Fragment, "t=") {
		t.Fatalf("unexpected launch url %s", launchURL)
	}
	tok := strings.SplitN(strings.TrimPrefix(u.Fragment, "t="), "&", 2)[0]
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: base, http: &http.Client{Jar: jar}}
	resp := c.do("POST", "/auth/exchange", map[string]string{"token": tok}, true)
	if resp.StatusCode != 204 {
		t.Fatalf("exchange: %s", resp.Status)
	}
	var sess struct {
		CSRFToken string `json:"csrfToken"`
	}
	c.json("GET", "/api/session", nil, &sess)
	c.csrf = sess.CSRFToken
	return c
}

func (c *client) do(method, path string, body any, origin bool) *http.Response {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	if origin {
		req.Header.Set("Origin", c.base)
	}
	if c.csrf != "" {
		req.Header.Set("X-WASync-CSRF", c.csrf)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}

func (c *client) json(method, path string, body, out any) int {
	resp := c.do(method, path, body, method != "GET")
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func TestLaunchOpensBrowserAndSecondLaunchReusesInstance(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	if o.count() != 1 || !strings.HasPrefix(o.last(), a.Server.URL()+"/auth/launch#t=") {
		t.Fatalf("browser not opened with launch URL: %v", o.urls)
	}

	// Second "double-click".
	_, err := Start(Options{DataDir: dir, Version: "test", OpenBrowser: func(string) error { return nil }})
	if !errors.Is(err, ErrActivatedExisting) {
		t.Fatalf("expected ErrActivatedExisting, got %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for o.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if o.count() != 2 {
		t.Fatal("running instance should open a new dashboard tab")
	}
	signIn(t, o.last()) // the activation link works
}

func TestPortConflictFallsBack(t *testing.T) {
	blocker, _ := net.Listen("tcp", "127.0.0.1:0")
	defer blocker.Close()
	busy := blocker.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	writeSettings(t, dir, busy, true)
	a := start(t, dir, &opened{})
	if a.Server.Port() == busy || !a.Server.FellBack() {
		t.Fatal("expected fallback port")
	}
	if a.Settings.Get().PreferredPort != busy {
		t.Fatal("preferred port must be kept")
	}
}

func TestPortConflictWithoutAutoSelectFails(t *testing.T) {
	blocker, _ := net.Listen("tcp", "127.0.0.1:0")
	defer blocker.Close()
	dir := t.TempDir()
	writeSettings(t, dir, blocker.Addr().(*net.TCPAddr).Port, false)
	_, err := Start(Options{DataDir: dir, OpenBrowser: func(string) error { return nil }})
	if err == nil || !strings.Contains(err.Error(), "automatic port selection is disabled") {
		t.Fatalf("expected clear error, got %v", err)
	}
}

func TestSecurity(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	base := a.Server.URL()
	port := strconv.Itoa(a.Server.Port())

	// No session.
	resp, _ := http.Get(base + "/api/status")
	if resp.StatusCode != 401 {
		t.Fatalf("unauthenticated status: %d", resp.StatusCode)
	}
	// DNS rebinding: attacker hostname pointing at 127.0.0.1.
	req, _ := http.NewRequest("GET", base+"/api/health", nil)
	req.Host = "evil.example:" + port
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("rebinding host accepted: %d", resp.StatusCode)
	}
	// Launch tokens are single use.
	launch := o.last()
	c := signIn(t, launch)
	jar, _ := cookiejar.New(nil)
	replay := &client{t: t, base: base, http: &http.Client{Jar: jar}}
	tok := strings.SplitN(strings.TrimPrefix(strings.SplitN(launch, "#", 2)[1], "t="), "&", 2)[0]
	if r := replay.do("POST", "/auth/exchange", map[string]string{"token": tok}, true); r.StatusCode != 401 {
		t.Fatalf("replayed launch token accepted: %d", r.StatusCode)
	}
	// Signed in.
	if code := c.json("GET", "/api/status", nil, nil); code != 200 {
		t.Fatalf("status: %d", code)
	}
	// Cross-origin mutation with a valid cookie (CSRF from another site/port).
	req, _ = http.NewRequest("POST", base+"/api/queue/pause", nil)
	req.Header.Set("Origin", "http://127.0.0.1:9999")
	req.Header.Set("X-WASync-CSRF", c.csrf)
	resp, _ = c.http.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin POST: %d", resp.StatusCode)
	}
	// Same origin but missing CSRF token.
	saved := c.csrf
	c.csrf = ""
	if r := c.do("POST", "/api/queue/pause", nil, true); r.StatusCode != 403 {
		t.Fatalf("missing csrf: %d", r.StatusCode)
	}
	c.csrf = saved
	if code := c.json("POST", "/api/queue/pause", nil, nil); code != 200 {
		t.Fatalf("valid POST: %d", code)
	}
	// No CORS headers ever.
	r := c.do("GET", "/api/status", nil, false)
	if r.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS header present")
	}
	// Secrets never returned.
	c.json("PUT", "/api/credentials/waha", map[string]string{"apiKey": "super-secret"}, nil)
	r = c.do("GET", "/api/settings", nil, false)
	b, _ := io.ReadAll(r.Body)
	if strings.Contains(string(b), "super-secret") || !strings.Contains(string(b), `"wahaApiKeyConfigured":true`) {
		t.Fatalf("settings leaked or missing flag: %s", b)
	}
	// Instance activation endpoint needs the secret.
	req, _ = http.NewRequest("POST", base+"/internal/activate", nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("activate without secret: %d", resp.StatusCode)
	}
}

func TestChangePortKeepsQueueAndSession(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	c := signIn(t, o.last())

	// Busy target: rejected, old address keeps working, setting unchanged.
	blocker, _ := net.Listen("tcp", "127.0.0.1:0")
	defer blocker.Close()
	busy := blocker.Addr().(*net.TCPAddr).Port
	before := a.Settings.Get().PreferredPort
	var e map[string]any
	if code := c.json("POST", "/api/settings/port", map[string]int{"port": busy}, &e); code != 409 {
		t.Fatalf("busy port: %d %v", code, e)
	}
	if a.Settings.Get().PreferredPort != before {
		t.Fatal("preference must not change when bind fails")
	}
	// Invalid port.
	if code := c.json("POST", "/api/settings/port", map[string]int{"port": 80}, nil); code != 400 {
		t.Fatalf("privileged port: %d", code)
	}

	// Real change.
	target := freePort(t)
	var out struct {
		URL string `json:"url"`
	}
	if code := c.json("POST", "/api/settings/port", map[string]int{"port": target}, &out); code != 200 {
		t.Fatalf("change port: %d", code)
	}
	if a.Settings.Get().PreferredPort != target || !strings.HasSuffix(out.URL, ":"+strconv.Itoa(target)) {
		t.Fatalf("not persisted: %+v %s", a.Settings.Get(), out.URL)
	}
	// Same cookie works on the new origin (cookies are not port-scoped).
	c.base = out.URL
	if code := c.json("GET", "/api/status", nil, nil); code != 200 {
		t.Fatalf("session on new port: %d", code)
	}
	if st := a.Worker.Status().State; st == "stopped" {
		t.Fatal("worker must keep running across port change")
	}
	// Instance file follows the new port so a second launch finds us.
	b, _ := os.ReadFile(dir + "/instance.json")
	if !strings.Contains(string(b), `"port":`+strconv.Itoa(target)) {
		t.Fatalf("instance.json not updated: %s", b)
	}
}

func TestExitRequiresConfirmationWhenCampaignsActive(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, freePort(t), true)
	o := &opened{}
	a := start(t, dir, o)
	c := signIn(t, o.last())

	var list struct{ ID int64 }
	c.json("POST", "/api/lists", map[string]string{"name": "L"}, &list)
	c.json("POST", "/api/lists/"+strconv.FormatInt(list.ID, 10)+"/contacts", map[string]any{
		"consentSource": "test", "contacts": []map[string]string{{"phone": "+911111111111", "name": "A"}}}, nil)
	var tpl struct{ ID int64 }
	c.json("POST", "/api/templates", map[string]string{"name": "t", "body": "hi"}, &tpl)
	a.Worker.SetPaused(t.Context(), true) // don't actually call WAHA
	var camp struct{ ID int64 }
	c.json("POST", "/api/campaigns", map[string]any{"name": "C", "templateId": tpl.ID, "listId": list.ID, "minDelayMs": 0, "maxDelayMs": 0}, &camp)
	if code := c.json("POST", "/api/campaigns/"+strconv.FormatInt(camp.ID, 10)+"/start", nil, nil); code != 200 {
		t.Fatalf("start: %d", code)
	}
	if code := c.json("POST", "/api/app/exit", map[string]bool{"force": false}, nil); code != 409 {
		t.Fatalf("exit without confirmation: %d", code)
	}
	if code := c.json("POST", "/api/app/exit", map[string]bool{"force": true}, nil); code != 202 {
		t.Fatalf("confirmed exit: %d", code)
	}
	select {
	case <-a.Exited:
	case <-time.After(10 * time.Second):
		t.Fatal("app did not exit")
	}

	// Restart: campaign state survives and lock is free again.
	a2 := start(t, dir, &opened{})
	cs, _ := a2.Campaigns.List(t.Context())
	if len(cs) != 1 || cs[0].Status != "running" || cs[0].Counts.Pending != 1 {
		t.Fatalf("state after restart: %+v", cs)
	}
}
