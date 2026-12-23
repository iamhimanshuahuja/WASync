package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/auth"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/testdb"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/worker"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

type tokens map[string]string // token -> user id

func (t tokens) Verify(_ context.Context, tok string) (auth.User, error) {
	if id, ok := t[tok]; ok {
		return auth.User{ID: id}, nil
	}
	return auth.User{}, auth.ErrUnauthorized
}

type sender struct{ texts []string }

func (s *sender) SendText(_ context.Context, chat, text, _ string) (string, error) {
	s.texts = append(s.texts, chat+"|"+text)
	return "m1", nil
}
func (s *sender) SendImage(_ context.Context, chat, caption string, _ waha.Media, _ string) (string, error) {
	s.texts = append(s.texts, chat+"|img|"+caption)
	return "m2", nil
}
func (s *sender) Ping(context.Context) error { return nil }

type client struct {
	t   *testing.T
	srv *httptest.Server
	tok string
	ws  string
}

func (c client) do(method, path string, body any) (int, map[string]any, []any) {
	c.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *multipart.Writer:
		c.t.Fatal("use upload")
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	return c.send(req)
}

func (c client) send(req *http.Request) (int, map[string]any, []any) {
	if c.tok != "" {
		req.Header.Set("Authorization", "Bearer "+c.tok)
	}
	if c.ws != "" {
		req.Header.Set("X-WASync-Workspace", c.ws)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	var a []any
	if json.Unmarshal(raw, &m) != nil {
		json.Unmarshal(raw, &a)
	}
	return resp.StatusCode, m, a
}

func pngBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestCloudAPI(t *testing.T) {
	pool := testdb.New(t)
	uid, ws := testdb.Seed(t, pool, 50)
	other, otherWS := testdb.Seed(t, pool, 50)
	_ = other
	st := &store.Store{DB: pool}
	snd := &sender{}
	wk := &worker.Worker{DB: pool, Store: st, ID: "t", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sender: func(context.Context, string) (waha.Sender, error) { return snd, nil }}
	srv := httptest.NewServer(Routes(&Deps{Store: st, Worker: wk, Auth: tokens{"good": uid}, MediaSecret: bytes.Repeat([]byte{7}, 32),
		AllowedOrigins: []string{"https://app.example.com"}, StartedAt: time.Now(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer srv.Close()

	anon := client{t: t, srv: srv}
	if code, _, _ := anon.do("GET", "/api/campaigns", nil); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	bad := client{t: t, srv: srv, tok: "nope", ws: ws}
	if code, _, _ := bad.do("GET", "/api/campaigns", nil); code != 401 {
		t.Fatalf("bad token: %d", code)
	}
	noWS := client{t: t, srv: srv, tok: "good"}
	code, me, _ := noWS.do("GET", "/api/me", nil)
	if code != 200 || len(me["workspaces"].([]any)) != 1 {
		t.Fatalf("me %d %v", code, me)
	}
	if me["superadmin"] != false {
		t.Fatalf("superadmin flag %v", me["superadmin"])
	}
	pool.Exec(context.Background(), `INSERT INTO superadmins(user_id) VALUES ($1)`, uid)
	if _, me2, _ := noWS.do("GET", "/api/me", nil); me2["superadmin"] != true {
		t.Fatalf("superadmin flag after grant %v", me2["superadmin"])
	}
	pool.Exec(context.Background(), `DELETE FROM superadmins WHERE user_id=$1`, uid)
	w0 := me["workspaces"].([]any)[0].(map[string]any)
	if w0["id"] != ws || w0["license"].(map[string]any)["quota"].(float64) != 50 {
		t.Fatalf("workspace %v", w0)
	}
	if code, _, _ := noWS.do("GET", "/api/campaigns", nil); code != 400 {
		t.Fatalf("missing workspace: %d", code)
	}
	if code, _, _ := (client{t: t, srv: srv, tok: "good", ws: otherWS}).do("GET", "/api/campaigns", nil); code != 403 {
		t.Fatalf("other workspace: %d", code)
	}

	// A workspace on a desktop-only plan is listed but can't be opened in the web app.
	var deskWS string
	ctx := context.Background()
	pool.Exec(ctx, `INSERT INTO plans VALUES ('desk','Desktop only',10,1,'{}')`)
	pool.QueryRow(ctx, `INSERT INTO workspaces(name,owner_id) VALUES ('Desk',$1) RETURNING id::text`, uid).Scan(&deskWS)
	pool.Exec(ctx, `INSERT INTO workspace_members VALUES ($1,$2,'owner')`, deskWS, uid)
	pool.Exec(ctx, `INSERT INTO licenses(workspace_id,plan_id,period_start,period_end,expires_at) VALUES ($1,'desk',now(),now()+interval '30 days',now()+interval '30 days')`, deskWS)
	_, me, _ = noWS.do("GET", "/api/me", nil)
	web := map[string]bool{}
	for _, x := range me["workspaces"].([]any) {
		web[x.(map[string]any)["id"].(string)] = x.(map[string]any)["webApp"].(bool)
	}
	if !web[ws] || web[deskWS] {
		t.Fatalf("webApp flags %v", web)
	}
	if code, body, _ := (client{t: t, srv: srv, tok: "good", ws: deskWS}).do("GET", "/api/campaigns", nil); code != 403 || !strings.Contains(body["error"].(string), "desktop app only") {
		t.Fatalf("desktop-only workspace: %d %v", code, body)
	}

	c := client{t: t, srv: srv, tok: "good", ws: ws}
	_, list, _ := c.do("POST", "/api/lists", map[string]any{"name": "VIP"})
	listID := int(list["id"].(float64))
	_, imp, _ := c.do("POST", "/api/lists/"+itoa(listID)+"/contacts", map[string]any{
		"consentSource": "form", "defaultCountryCode": "91",
		"contacts": []map[string]any{{"phone": "94132 32225", "name": "Ravi", "attributes": map[string]string{"city": "Jaipur"}}, {"phone": "12"}},
	})
	if imp["imported"].(float64) != 1 || len(imp["errors"].([]any)) != 1 {
		t.Fatalf("import %v", imp)
	}
	_, tpl, _ := c.do("POST", "/api/templates", map[string]any{"name": "Hello", "body": "Hi {{name}} from {{attr.city}}"})

	// image upload + media token
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "logo.png")
	fw.Write(pngBytes())
	mw.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/api/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	code, att, _ := c.send(req)
	if code != 201 || att["mimeType"] != "image/png" {
		t.Fatalf("upload %d %v", code, att)
	}
	attID := itoa(int(att["id"].(float64)))
	_, status, _ := c.do("GET", "/api/status", nil)
	mt := status["mediaToken"].(string)
	if status["edition"] != "cloud" || mt == "" {
		t.Fatalf("status %v", status)
	}
	for q, want := range map[string]int{"?ws=" + ws + "&mt=" + mt: 200, "?ws=" + otherWS + "&mt=" + mt: 403, "?ws=" + ws + "&mt=1.abc": 403, "": 403} {
		resp, _ := http.Get(srv.URL + "/api/attachments/" + attID + q)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("attachment %q: %d want %d", q, resp.StatusCode, want)
		}
	}

	// test message renders variables and goes through quota
	code, tm, _ := c.do("POST", "/api/test-message", map[string]any{"phone": "9413232225", "defaultCountryCode": "91", "body": "Hi {{name}}", "name": "Ravi"})
	if code != 200 || tm["to"] != "+919413232225" || snd.texts[0] != "919413232225@c.us|Hi Ravi" {
		t.Fatalf("test %d %v %v", code, tm, snd.texts)
	}

	// campaign lifecycle
	code, camp, _ := c.do("POST", "/api/campaigns", map[string]any{"name": "Diwali", "templateId": tpl["id"], "listId": listID,
		"minDelayMs": 3000, "maxDelayMs": 3000, "attachmentId": att["id"], "mode": "cloud"})
	if code != 201 || camp["mode"] != "cloud" || camp["status"] != "draft" {
		t.Fatalf("create %d %v", code, camp)
	}
	cid := itoa(int(camp["id"].(float64)))
	_, rec, _ := c.do("GET", "/api/campaigns/"+cid+"/recipients", nil)
	if rec["total"].(float64) != 1 || rec["items"].([]any)[0].(map[string]any)["status"] != "draft" {
		t.Fatalf("draft recipients %v", rec)
	}
	if code, _, _ := c.do("POST", "/api/campaigns/"+cid+"/resume", nil); code != 409 {
		t.Fatalf("resume draft: %d", code)
	}
	if code, camp, _ = c.do("POST", "/api/campaigns/"+cid+"/start", nil); code != 200 || camp["status"] != "running" {
		t.Fatalf("start %d %v", code, camp)
	}
	// the other workspace's member cannot see it
	if code, _, _ := (client{t: t, srv: srv, tok: "good", ws: otherWS}).do("GET", "/api/campaigns/"+cid, nil); code != 403 {
		t.Fatal("cross-workspace read")
	}
	if _, err := wk.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, camp, _ = c.do("GET", "/api/campaigns/"+cid, nil)
	if camp["status"] != "completed" || camp["counts"].(map[string]any)["sent"].(float64) != 1 {
		t.Fatalf("after send %v", camp)
	}
	if snd.texts[1] != "919413232225@c.us|img|Hi Ravi from Jaipur" {
		t.Fatalf("sent %v", snd.texts)
	}
	_, rec, _ = c.do("GET", "/api/campaigns/"+cid+"/recipients?status=sent&q=Ravi", nil)
	if rec["total"].(float64) != 1 {
		t.Fatalf("sent recipients %v", rec)
	}
	_, _, all := c.do("GET", "/api/campaigns", nil)
	if len(all) != 1 {
		t.Fatalf("list %v", all)
	}
	_, ps, _ := c.do("POST", "/api/queue/pause", nil)
	if ps["state"] != "paused" {
		t.Fatalf("pause %v", ps)
	}

	// CORS: only configured origins
	for origin, want := range map[string]string{"https://app.example.com": "https://app.example.com", "https://evil.example": ""} {
		req, _ := http.NewRequest("OPTIONS", srv.URL+"/api/campaigns", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		resp, _ := http.DefaultClient.Do(req)
		resp.Body.Close()
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != want {
			t.Fatalf("cors %s: %q", origin, got)
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
