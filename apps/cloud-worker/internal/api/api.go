// Package api serves the WASync web app's API. Paths and JSON shapes are the
// desktop app's (/api/...), so apps/web's CloudBackend differs from
// LocalBackend only in how it authenticates:
//
//	Authorization: Bearer <Supabase access token>
//	X-WASync-Workspace: <workspace id>   (the caller must be a member)
//
// Images are shown with <img src>, which cannot send headers, so attachment
// URLs carry a short-lived HMAC "media token" bound to the workspace instead.
//
// /api/v1 is the public API for customers' own systems; see v1.go.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/auth"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/worker"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/importer"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/message"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

type Verifier interface {
	Verify(ctx context.Context, token string) (auth.User, error)
}

type Deps struct {
	Store          *store.Store
	Worker         *worker.Worker
	Auth           Verifier
	MediaSecret    []byte
	AllowedOrigins []string
	// WebDir, if set, serves the built web app (apps/web dist) on the same origin.
	WebDir string
	// PublicURL is this service as WAHA reaches it, for incoming messages.
	PublicURL   string
	SupabaseURL string // allowed in the web app's CSP connect-src
	Location    *time.Location
	Version     string
	StartedAt   time.Time
	Log         *slog.Logger
}

type ctxKey int

const (
	userKey ctxKey = iota
	wsKey
	tokenKey
)

func user(r *http.Request) auth.User { return r.Context().Value(userKey).(auth.User) }
func ws(r *http.Request) string      { return r.Context().Value(wsKey).(string) }

func Routes(d *Deps) http.Handler {
	if d.Location == nil {
		d.Location = time.UTC
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/attachments/{id}", d.getAttachment) // media token, no bearer
	mux.HandleFunc("POST /api/hooks/waha/{ws}", d.incoming)      // signed by WAHA, no bearer
	mux.Handle("GET /api/me", d.signedIn(http.HandlerFunc(d.me)))

	ws := http.NewServeMux()
	ws.HandleFunc("GET /api/status", d.status)
	ws.HandleFunc("GET /api/campaigns", func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Store.Campaigns(r.Context(), wsID(r))
		respond(w, 200, list, err)
	})
	ws.HandleFunc("POST /api/campaigns", d.createCampaign)
	ws.HandleFunc("GET /api/campaigns/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r); ok {
			c, err := d.Store.Campaign(r.Context(), wsID(r), id)
			respond(w, 200, c, err)
		}
	})
	ws.HandleFunc("GET /api/campaigns/{id}/recipients", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		page, err := d.Store.Recipients(r.Context(), wsID(r), id, q.Get("status"), q.Get("q"), limit, offset)
		respond(w, 200, page, err)
	})
	ws.HandleFunc("POST /api/campaigns/{id}/{action}", d.campaignAction)
	ws.HandleFunc("GET /api/lists", func(w http.ResponseWriter, r *http.Request) {
		l, err := d.Store.Lists(r.Context(), wsID(r))
		respond(w, 200, nonNil(l), err)
	})
	ws.HandleFunc("POST /api/lists", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if decode(w, r, &in) {
			id, err := d.Store.CreateList(r.Context(), wsID(r), in.Name)
			respond(w, 201, map[string]any{"id": id, "name": in.Name}, err)
		}
	})
	ws.HandleFunc("POST /api/lists/{id}/contacts", d.importContacts)
	ws.HandleFunc("POST /api/import/parse", func(w http.ResponseWriter, r *http.Request) {
		if name, data, ok := readUpload(w, r, 20<<20); ok {
			sheet, err := importer.Parse(name, data)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			writeJSON(w, 200, sheet)
		}
	})
	ws.HandleFunc("POST /api/attachments", func(w http.ResponseWriter, r *http.Request) {
		if name, data, ok := readUpload(w, r, store.MaxImageBytes); ok {
			a, err := d.Store.SaveImage(r.Context(), wsID(r), name, data)
			respond(w, 201, a, err)
		}
	})
	ws.HandleFunc("POST /api/test-message", d.testMessage)
	ws.HandleFunc("GET /api/templates", func(w http.ResponseWriter, r *http.Request) {
		t, err := d.Store.Templates(r.Context(), wsID(r))
		respond(w, 200, nonNil(t), err)
	})
	ws.HandleFunc("POST /api/templates", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Body string }
		if decode(w, r, &in) {
			id, err := d.Store.CreateTemplate(r.Context(), wsID(r), in.Name, in.Body)
			respond(w, 201, map[string]any{"id": id, "name": in.Name, "body": in.Body}, err)
		}
	})
	ws.HandleFunc("POST /api/suppressions", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Phone, Reason string }
		if decode(w, r, &in) {
			respond(w, 200, map[string]bool{"ok": true}, d.Store.Suppress(r.Context(), wsID(r), in.Phone, in.Reason))
		}
	})
	ws.HandleFunc("GET /api/whatsapp", d.whatsapp(func(ctx context.Context, c *waha.Client) (waha.Connection, error) { return c.Status(ctx) }))
	ws.HandleFunc("POST /api/whatsapp/connect", d.whatsapp(func(ctx context.Context, c *waha.Client) (waha.Connection, error) { return c.Connect(ctx) }))
	ws.HandleFunc("POST /api/whatsapp/logout", d.whatsapp(func(ctx context.Context, c *waha.Client) (waha.Connection, error) {
		if err := c.Logout(ctx); err != nil {
			return waha.Connection{Configured: true, Session: c.Session}, err
		}
		return c.Status(ctx)
	}))
	ws.HandleFunc("GET /api/whatsapp/qr", func(w http.ResponseWriter, r *http.Request) {
		c, err := d.Store.WAHA(r.Context(), wsID(r))
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		q, err := c.QRCode(r.Context())
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		writeJSON(w, 200, q)
	})
	ws.HandleFunc("POST /api/queue/pause", func(w http.ResponseWriter, r *http.Request) { d.setPaused(w, r, true) })
	ws.HandleFunc("POST /api/queue/resume", func(w http.ResponseWriter, r *http.Request) { d.setPaused(w, r, false) })
	ws.HandleFunc("GET /api/messages", d.listMessages)
	ws.HandleFunc("GET /api/tokens", d.listTokens)
	ws.HandleFunc("POST /api/tokens", d.createToken)
	ws.HandleFunc("POST /api/tokens/{id}/revoke", d.revokeToken)
	ws.HandleFunc("GET /api/tokens/{id}/usage", d.tokenUsage)
	ws.HandleFunc("POST /api/tokens/{id}/allowed-ips", d.setAllowedIPs)
	ws.HandleFunc("GET /api/opt-outs", d.optOuts)
	ws.HandleFunc("POST /api/opt-outs/automatic", d.optOutsOn)
	ws.HandleFunc("POST /api/opt-outs/remove", d.removeOptOut)
	mux.Handle("/api/v1/", d.v1(ws))
	mux.Handle("/api/", d.signedIn(d.inWorkspace(ws)))

	if d.WebDir != "" {
		mux.Handle("/", d.web())
	}
	return d.headers(d.cors(mux))
}

func wsID(r *http.Request) string { return ws(r) }

// ---- middleware ----

func bearer(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(token), ok
}

func (d *Deps) signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearer(r)
		if !ok {
			writeErr(w, 401, "sign in to continue")
			return
		}
		u, err := d.Auth.Verify(r.Context(), token)
		if errors.Is(err, auth.ErrUnauthorized) {
			writeErr(w, 401, "your session has ended; sign in again")
			return
		}
		if err != nil {
			d.Log.Error("verify token", "err", err)
			writeErr(w, 503, "cannot reach the sign-in service, try again shortly")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func (d *Deps) inWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-WASync-Workspace")
		if id == "" {
			writeErr(w, 400, "choose a workspace (X-WASync-Workspace header)")
			return
		}
		member, web, err := d.Store.Access(r.Context(), user(r).ID, id)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if !member {
			writeErr(w, 403, "you are not a member of this workspace")
			return
		}
		if !web {
			writeErr(w, 403, "this workspace's plan includes the desktop app only; ask your WASync administrator to add the web app")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), wsKey, id)))
	})
}

func (d *Deps) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range d.AllowedOrigins {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && allowed[o] && strings.HasPrefix(r.URL.Path, "/api/") {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Add("Vary", "Origin")
			if r.Method == http.MethodOptions {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-WASync-Workspace")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (d *Deps) headers(next http.Handler) http.Handler {
	csp := "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'"
	if d.SupabaseURL != "" {
		csp += " " + strings.TrimRight(d.SupabaseURL, "/")
	}
	csp += "; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Content-Security-Policy", csp)
		}
		next.ServeHTTP(w, r)
	})
}

// web serves the single-page app: files when they exist, else index.html.
func (d *Deps) web() http.Handler {
	fs := http.FileServer(http.Dir(d.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(d.WebDir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, filepath.Join(d.WebDir, "index.html"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fs.ServeHTTP(w, r)
	})
}

// ---- media tokens ----

const mediaTTL = 12 * time.Hour

func (d *Deps) mediaToken(ws string, exp time.Time) string {
	m := hmac.New(sha256.New, d.MediaSecret)
	fmt.Fprintf(m, "%s|%d", ws, exp.Unix())
	return fmt.Sprintf("%d.%s", exp.Unix(), hex.EncodeToString(m.Sum(nil)))
}

func (d *Deps) validMedia(ws, tok string) bool {
	expS, _, ok := strings.Cut(tok, ".")
	exp, err := strconv.ParseInt(expS, 10, 64)
	if !ok || err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(tok), []byte(d.mediaToken(ws, time.Unix(exp, 0))))
}

// ---- handlers ----

func (d *Deps) me(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.Workspaces(r.Context(), user(r).ID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	// Superadmins also get the admin area (/admin) of the web app.
	admin, err := d.Store.IsSuperadmin(r.Context(), user(r).ID)
	respond(w, 200, map[string]any{"user": user(r), "workspaces": list, "superadmin": admin}, err)
}

func (d *Deps) status(w http.ResponseWriter, r *http.Request) {
	st, err := d.Store.Status(r.Context(), wsID(r), d.Location)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// The hour boundary keeps the token (and so image URLs) stable between polls.
	exp := time.Now().Truncate(time.Hour).Add(mediaTTL)
	writeJSON(w, 200, map[string]any{
		"server": map[string]any{
			"status": "running", "host": r.Host, "activePort": 443, "preferredPort": 443, "url": "https://" + r.Host,
			"startedAt": d.StartedAt.UnixMilli(), "uptimeSeconds": int(time.Since(d.StartedAt).Seconds()),
		},
		"worker":     st,
		"version":    d.Version,
		"edition":    "cloud",
		"mediaToken": d.mediaToken(wsID(r), exp),
	})
}

func (d *Deps) createCampaign(w http.ResponseWriter, r *http.Request) {
	// Left out, the delays are the same safe defaults as in the database.
	c := store.Campaign{MinDelayMs: 8000, MaxDelayMs: 20000}
	if !decode(w, r, &c) {
		return
	}
	if c.MinDelayMs < store.MinCampaignDelayMs {
		writeErr(w, 400, fmt.Sprintf("minDelayMs must be at least %d: sending faster can get your WhatsApp number banned", store.MinCampaignDelayMs))
		return
	}
	c.APITokenID = tokenID(r)
	id, err := d.Store.CreateCampaign(r.Context(), wsID(r), user(r).ID, c)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	c, err = d.Store.Campaign(r.Context(), wsID(r), id)
	respond(w, 201, c, err)
}

func (d *Deps) campaignAction(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx, w0 := r.Context(), wsID(r)
	var err error
	switch r.PathValue("action") {
	case "start":
		err = d.Store.Start(ctx, w0, id, tokenID(r))
	case "pause":
		err = d.Store.Pause(ctx, w0, id)
	case "resume":
		err = d.Store.Resume(ctx, w0, id)
	case "cancel":
		err = d.Store.Cancel(ctx, w0, id)
	case "schedule": // {"scheduledAt": ms} or {"scheduledAt": null} to unschedule
		var in struct {
			ScheduledAt *int64 `json:"scheduledAt"`
		}
		if !decode(w, r, &in) {
			return
		}
		err = d.Store.Schedule(ctx, w0, id, in.ScheduledAt, tokenID(r))
	default:
		writeErr(w, 404, "unknown action")
		return
	}
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	c, err := d.Store.Campaign(ctx, w0, id)
	respond(w, 200, c, err)
}

func (d *Deps) importContacts(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ConsentSource      string                `json:"consentSource"`
		Contacts           []store.ImportContact `json:"contacts"`
		DefaultCountryCode string                `json:"defaultCountryCode"`
	}
	if !decode(w, r, &in) {
		return
	}
	res, err := d.Store.ImportContacts(r.Context(), wsID(r), id, in.ConsentSource, in.DefaultCountryCode, in.Contacts)
	respond(w, 200, res, err)
}

func (d *Deps) getAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if !d.validMedia(q.Get("ws"), q.Get("mt")) {
		writeErr(w, 403, "link expired")
		return
	}
	a, err := d.Store.Attachment(r.Context(), q.Get("ws"), id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	w.Header().Set("Content-Type", a.MimeType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = w.Write(a.Data)
}

func (d *Deps) testMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone              string            `json:"phone"`
		DefaultCountryCode string            `json:"defaultCountryCode"`
		Body               string            `json:"body"`
		Name               string            `json:"name"`
		Attributes         map[string]string `json:"attributes"`
		AttachmentID       int64             `json:"attachmentId"`
	}
	if !decode(w, r, &in) {
		return
	}
	phone, err := message.NormalizePhone(in.Phone, in.DefaultCountryCode)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	text := message.Render(in.Body, in.Name, in.Attributes)
	var img *waha.Media
	if in.AttachmentID > 0 {
		a, err := d.Store.Attachment(r.Context(), wsID(r), in.AttachmentID)
		if err != nil {
			writeErr(w, 400, "attachment not found")
			return
		}
		img = &waha.Media{FileName: a.FileName, MimeType: a.MimeType, Data: a.Data}
	} else if strings.TrimSpace(text) == "" {
		writeErr(w, 400, "the message is empty")
		return
	}
	rnd := make([]byte, 8)
	_, _ = rand.Read(rnd)
	id, err := d.Worker.SendTest(r.Context(), wsID(r), waha.ChatID(phone), text, img, "test-"+hex.EncodeToString(rnd))
	if err != nil {
		code := 502
		var qe worker.QuotaError
		if errors.As(err, &qe) {
			code = 403
		}
		writeErr(w, code, "test message not sent: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"to": phone, "messageId": id, "text": text})
}

// whatsapp runs one step of the WhatsApp setup against the workspace's
// session. WAHA problems come back in "error" with status 200 so the page can
// show them next to the state.
func (d *Deps) whatsapp(step func(context.Context, *waha.Client) (waha.Connection, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := d.Store.WAHA(r.Context(), wsID(r))
		if errors.Is(err, store.ErrNoWAHA) {
			writeJSON(w, 200, waha.Connection{Status: waha.SessionMissing, Error: err.Error()})
			return
		}
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		c.Webhook = d.hook(wsID(r))
		st, err := step(r.Context(), c)
		if err != nil {
			st.Error = err.Error()
		}
		writeJSON(w, 200, st)
	}
}

func (d *Deps) setPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	if err := d.Store.SetPaused(r.Context(), wsID(r), paused); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	st, err := d.Store.Status(r.Context(), wsID(r), d.Location)
	respond(w, 200, st, err)
}

// ---- helpers ----

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func respond(w http.ResponseWriter, code int, v any, err error) {
	switch {
	case err == nil:
		writeJSON(w, code, v)
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, store.ErrTokenRevoked):
		writeErr(w, 401, err.Error())
	case errors.Is(err, store.ErrDailyLimit):
		writeErr(w, 429, err.Error())
	case errors.Is(err, store.ErrInvalidState), errors.Is(err, store.ErrKeyReused), errors.Is(err, store.ErrMessageNotPending):
		writeErr(w, 409, err.Error())
	case errors.Is(err, store.ErrInvalid), errors.Is(err, store.ErrEmptyAudience), errors.Is(err, store.ErrUnsupportedImage),
		errors.Is(err, message.ErrInvalidPhone):
		writeErr(w, 400, err.Error())
	default:
		writeErr(w, 500, "internal error")
		slog.Error("request failed", "err", err)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(v); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "invalid id")
		return 0, false
	}
	return id, true
}

func readUpload(w http.ResponseWriter, r *http.Request, max int64) (string, []byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, max+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, fmt.Sprintf("upload a file in the \"file\" field (max %d MB)", max>>20))
		return "", nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		writeErr(w, 400, err.Error())
		return "", nil, false
	}
	if int64(len(data)) > max {
		writeErr(w, 413, fmt.Sprintf("file is larger than %d MB", max>>20))
		return "", nil, false
	}
	return hdr.Filename, data, true
}
