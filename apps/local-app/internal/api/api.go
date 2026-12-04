// Package api is the local REST + SSE API used by the embedded dashboard.
// The contract is documented in packages/api-contracts/openapi/local-api.yaml;
// the cloud API implements the same resource shapes.
package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/campaigns"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/license"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/queue"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/retention"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/security"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/server"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/importer"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

type Deps struct {
	DB        *sql.DB
	Settings  *config.Store
	Server    *server.Server
	Worker    *queue.Worker
	Campaigns *campaigns.Service
	Guard     *security.Guard
	Version   string
	DataDir   string
	Edition   func() string
	License   *license.Manager

	InstanceSecret string
	// OpenDashboard opens a fresh, signed-in dashboard tab (tray, 2nd launch).
	OpenDashboard func()
	// RequestExit asks the app to shut down gracefully.
	RequestExit func()
	// ApplySettings performs side effects of a settings change (autostart...).
	ApplySettings func(old, new config.Settings) error
	// PortChanged is called after a successful port change (open browser...).
	PortChanged func(newURL string)
}

func Routes(d *Deps, ui http.Handler) http.Handler {
	mux := http.NewServeMux()
	g := d.Guard

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "app": "wasync", "version": d.Version})
	})
	mux.HandleFunc("GET /auth/launch", g.LaunchPage)
	mux.HandleFunc("GET /auth/launch.js", g.LaunchScript)
	mux.HandleFunc("POST /auth/exchange", g.Exchange)
	mux.HandleFunc("POST /internal/activate", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-WASync-Instance-Secret")), []byte(d.InstanceSecret)) != 1 ||
			r.Header.Get("Origin") != "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if d.OpenDashboard != nil {
			go d.OpenDashboard()
		}
		w.WriteHeader(http.StatusNoContent)
	})

	authed := http.NewServeMux()
	authed.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		s, _ := security.SessionFrom(r.Context())
		writeJSON(w, 200, map[string]any{"csrfToken": s.CSRF, "edition": d.Edition(), "version": d.Version, "mode": "local"})
	})
	authed.HandleFunc("GET /api/status", d.status)
	authed.HandleFunc("GET /api/events", d.events)
	authed.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, d.settingsView())
	})
	authed.HandleFunc("PUT /api/settings", d.putSettings)
	authed.HandleFunc("POST /api/settings/port", d.changePort)
	authed.HandleFunc("PUT /api/credentials/waha", d.putWAHAKey)
	authed.HandleFunc("GET /api/license", func(w http.ResponseWriter, r *http.Request) {
		st := d.License.State()
		if r.URL.Query().Get("refresh") == "1" {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			st, _ = d.License.Sync(ctx) // offline: last known state + syncError
			cancel()
		}
		writeJSON(w, 200, st)
	})
	authed.HandleFunc("POST /api/license/activate", d.activateLicense)
	authed.HandleFunc("POST /api/license/deactivate", d.deactivateLicense)

	authed.HandleFunc("GET /api/campaigns", func(w http.ResponseWriter, r *http.Request) {
		list, err := d.Campaigns.List(r.Context())
		respond(w, list, err)
	})
	authed.HandleFunc("POST /api/campaigns", func(w http.ResponseWriter, r *http.Request) {
		if !d.licensed(w) {
			return
		}
		var c campaigns.Campaign
		if !decode(w, r, &c) {
			return
		}
		if c.Mode == "cloud" {
			writeErr(w, 400, "cloud campaigns are created in the WASync web app")
			return
		}
		id, err := d.Campaigns.Create(r.Context(), c)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		c, err = d.Campaigns.Get(r.Context(), id)
		respondCode(w, 201, c, err)
	})
	authed.HandleFunc("GET /api/campaigns/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		c, err := d.Campaigns.Get(r.Context(), id)
		respond(w, c, err)
	})
	authed.HandleFunc("GET /api/campaigns/{id}/recipients", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		page, err := d.Campaigns.Recipients(r.Context(), id, q.Get("status"), q.Get("q"), limit, offset)
		respond(w, page, err)
	})
	authed.HandleFunc("POST /api/campaigns/{id}/{action}", d.campaignAction)

	authed.HandleFunc("POST /api/lists", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		id, err := d.Campaigns.CreateList(r.Context(), in.Name)
		respondCode(w, 201, map[string]any{"id": id, "name": in.Name}, err)
	})
	authed.HandleFunc("GET /api/lists", d.lists)
	authed.HandleFunc("POST /api/lists/{id}/contacts", d.importContacts)
	authed.HandleFunc("POST /api/import/parse", d.parseImport)
	authed.HandleFunc("POST /api/attachments", d.uploadAttachment)
	authed.HandleFunc("GET /api/attachments/{id}", d.getAttachment)
	authed.HandleFunc("POST /api/test-message", d.testMessage)
	authed.HandleFunc("POST /api/templates", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Body string }
		if !decode(w, r, &in) {
			return
		}
		id, err := d.Campaigns.CreateTemplate(r.Context(), in.Name, in.Body)
		respondCode(w, 201, map[string]any{"id": id, "name": in.Name, "body": in.Body}, err)
	})
	authed.HandleFunc("GET /api/templates", d.templates)
	authed.HandleFunc("POST /api/suppressions", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Phone, Reason string }
		if !decode(w, r, &in) {
			return
		}
		respond(w, map[string]bool{"ok": true}, d.Campaigns.Suppress(r.Context(), in.Phone, in.Reason))
	})

	authed.HandleFunc("POST /api/queue/pause", func(w http.ResponseWriter, r *http.Request) {
		respond(w, d.Worker.Status(), d.Worker.SetPaused(r.Context(), true))
	})
	authed.HandleFunc("POST /api/queue/resume", func(w http.ResponseWriter, r *http.Request) {
		respond(w, d.Worker.Status(), d.Worker.SetPaused(r.Context(), false))
	})
	authed.HandleFunc("POST /api/maintenance/retention", func(w http.ResponseWriter, r *http.Request) {
		res, err := retention.Run(r.Context(), d.DB, d.Settings.Get().RetentionDays, time.Now())
		respond(w, res, err)
	})
	authed.HandleFunc("POST /api/app/exit", d.exit)

	// One-time WhatsApp setup: create/start the session, scan the QR code.
	authed.HandleFunc("GET /api/whatsapp", func(w http.ResponseWriter, r *http.Request) {
		c, ok := d.wahaClient(w)
		if ok {
			st, err := c.Status(r.Context())
			whatsappReply(w, st, err)
		}
	})
	authed.HandleFunc("POST /api/whatsapp/connect", func(w http.ResponseWriter, r *http.Request) {
		c, ok := d.wahaClient(w)
		if ok {
			st, err := c.Connect(r.Context())
			if err == nil {
				d.Worker.Nudge()
			}
			whatsappReply(w, st, err)
		}
	})
	authed.HandleFunc("GET /api/whatsapp/qr", func(w http.ResponseWriter, r *http.Request) {
		c, ok := d.wahaClient(w)
		if !ok {
			return
		}
		q, err := c.QRCode(r.Context())
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		writeJSON(w, 200, q)
	})
	authed.HandleFunc("POST /api/whatsapp/logout", func(w http.ResponseWriter, r *http.Request) {
		c, ok := d.wahaClient(w)
		if !ok {
			return
		}
		if err := c.Logout(r.Context()); err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		st, err := c.Status(r.Context())
		whatsappReply(w, st, err)
	})

	mux.Handle("/api/", g.RequireSession(authed))
	mux.Handle("/", ui)
	return g.Headers(mux)
}

// ---- handlers ----

type settingsView struct {
	config.Settings
	WAHAKeyConfigured bool   `json:"wahaApiKeyConfigured"`
	WAHAManaged       bool   `json:"wahaManaged"`
	ActiveHost        string `json:"activeHost"`
	ActivePort        int    `json:"activePort"`
	ActiveURL         string `json:"activeUrl"`
	PortFellBack      bool   `json:"portFellBack"`
	DataDir           string `json:"dataDir"`
	DatabasePath      string `json:"databasePath"`
}

func (d *Deps) settingsView() settingsView {
	return settingsView{
		Settings:          d.Settings.Get(),
		WAHAKeyConfigured: credentials.IsSet(credentials.WAHAAPIKey),
		WAHAManaged:       d.License.WAHAManaged(),
		ActiveHost:        d.Server.Host(),
		ActivePort:        d.Server.Port(),
		ActiveURL:         d.Server.URL(),
		PortFellBack:      d.Server.FellBack(),
		DataDir:           d.DataDir,
		DatabasePath:      filepath.Join(d.DataDir, "wasync.db"),
	}
}

func (d *Deps) status(w http.ResponseWriter, r *http.Request) {
	started := d.Server.StartedAt()
	writeJSON(w, 200, map[string]any{
		"server": map[string]any{
			"status": "running", "host": d.Server.Host(), "activePort": d.Server.Port(),
			"preferredPort": d.Settings.Get().PreferredPort, "url": d.Server.URL(),
			"startedAt": started.UnixMilli(), "uptimeSeconds": int(time.Since(started).Seconds()),
		},
		"worker":  d.Worker.Status(),
		"version": d.Version,
		"edition": d.Edition(),
	})
}

// events streams worker status via Server-Sent Events. The dashboard is a
// passive observer: closing it has no effect on the worker.
func (d *Deps) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, unsub := d.Worker.Subscribe()
	defer unsub()
	send := func(st queue.Status) {
		b, _ := json.Marshal(st)
		fmt.Fprintf(w, "event: status\ndata: %s\n\n", b)
		fl.Flush()
	}
	send(d.Worker.Status())
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case st := <-ch:
			send(st)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func (d *Deps) putSettings(w http.ResponseWriter, r *http.Request) {
	var in config.Settings
	if !decode(w, r, &in) {
		return
	}
	old := d.Settings.Get()
	managed := d.License.WAHAManaged()
	if in.PreferredPort != 0 && in.PreferredPort != old.PreferredPort {
		writeErr(w, 400, "use POST /api/settings/port to change the port")
		return
	}
	next, err := d.Settings.Update(func(s *config.Settings) {
		port := s.PreferredPort
		host := s.Host
		waha, session, cloud := s.WAHABaseURL, s.WAHASession, s.CloudURL
		*s = in
		s.PreferredPort, s.Host = port, host // host is not editable from the UI
		s.CloudURL = cloud                   // changed only by license activation
		if managed {                         // set by the WASync administrator
			s.WAHABaseURL, s.WAHASession = waha, session
		}
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if d.ApplySettings != nil {
		if err := d.ApplySettings(old, next); err != nil {
			writeErr(w, 500, "saved, but applying failed: "+err.Error())
			return
		}
	}
	writeJSON(w, 200, d.settingsView())
}

// changePort binds the new port first; settings are persisted only if that
// works. The queue worker is not involved, so no message can be lost or sent
// twice by a port change.
func (d *Deps) changePort(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Port int `json:"port"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := config.ValidatePort(in.Port); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if in.Port == d.Server.Port() {
		if _, err := d.Settings.Update(func(s *config.Settings) { s.PreferredPort = in.Port }); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"url": d.Server.URL(), "activePort": in.Port})
		return
	}
	newPort, err := d.Server.Rebind(in.Port)
	if err != nil {
		code := 500
		if errors.Is(err, server.ErrPortInUse) {
			code = 409
		}
		writeErr(w, code, err.Error()+"; the current address keeps working")
		return
	}
	if _, err := d.Settings.Update(func(s *config.Settings) { s.PreferredPort = newPort }); err != nil {
		writeErr(w, 500, "listening on new port but could not save preference: "+err.Error())
		return
	}
	if d.PortChanged != nil {
		go d.PortChanged(d.Server.URL())
	}
	writeJSON(w, 200, map[string]any{"url": d.Server.URL(), "activePort": newPort})
}

func (d *Deps) putWAHAKey(w http.ResponseWriter, r *http.Request) {
	if d.License.WAHAManaged() {
		writeErr(w, 403, "the WAHA connection is managed by your WASync administrator")
		return
	}
	var in struct {
		APIKey string `json:"apiKey"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := credentials.Set(credentials.WAHAAPIKey, in.APIKey); err != nil {
		writeErr(w, 500, "could not store key in the OS credential store: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"wahaApiKeyConfigured": in.APIKey != ""})
}

func (d *Deps) campaignAction(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if a := r.PathValue("action"); (a == "start" || a == "resume" || a == "schedule") && !d.licensed(w) {
		return
	}
	var err error
	switch r.PathValue("action") {
	case "start":
		err = d.Campaigns.Start(r.Context(), id)
	case "pause":
		err = d.Campaigns.Pause(r.Context(), id)
	case "resume":
		err = d.Campaigns.Resume(r.Context(), id)
	case "cancel":
		err = d.Campaigns.Cancel(r.Context(), id)
	case "schedule": // {"scheduledAt": ms} or {"scheduledAt": null} to unschedule
		var in struct {
			ScheduledAt *int64 `json:"scheduledAt"`
		}
		if !decode(w, r, &in) {
			return
		}
		err = d.Campaigns.Schedule(r.Context(), id, in.ScheduledAt)
	default:
		writeErr(w, 404, "unknown action")
		return
	}
	if err == nil {
		d.Worker.Nudge()
	}
	c, gerr := d.Campaigns.Get(r.Context(), id)
	if err == nil {
		err = gerr
	}
	respond(w, c, err)
}

func (d *Deps) lists(w http.ResponseWriter, r *http.Request) {
	rows, err := d.DB.QueryContext(r.Context(), `SELECT l.id, l.name, (SELECT COUNT(*) FROM contact_list_members m WHERE m.list_id=l.id)
		FROM contact_lists l ORDER BY l.id DESC`)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name string
		var n int
		rows.Scan(&id, &name, &n)
		out = append(out, map[string]any{"id": id, "name": name, "contactCount": n})
	}
	writeJSON(w, 200, out)
}

func (d *Deps) templates(w http.ResponseWriter, r *http.Request) {
	rows, err := d.DB.QueryContext(r.Context(), `SELECT id, name, body FROM templates ORDER BY id DESC`)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, body string
		rows.Scan(&id, &name, &body)
		out = append(out, map[string]any{"id": id, "name": name, "body": body})
	}
	writeJSON(w, 200, out)
}

func (d *Deps) importContacts(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ConsentSource string              `json:"consentSource"`
		Contacts      []campaigns.Contact `json:"contacts"`
		// Added to national numbers without a country code, e.g. "91".
		DefaultCountryCode string `json:"defaultCountryCode"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ConsentSource == "" {
		writeErr(w, 400, "consentSource is required (how these contacts opted in)")
		return
	}
	type rowErr struct {
		Index int    `json:"index"`
		Error string `json:"error"`
	}
	var imported int
	errs := []rowErr{}
	for i, c := range in.Contacts {
		phone, err := campaigns.NormalizePhone(c.Phone, in.DefaultCountryCode)
		if err != nil {
			errs = append(errs, rowErr{i, fmt.Sprintf("%q: %v", c.Phone, err)})
			continue
		}
		c.Phone = phone
		if _, err := d.Campaigns.UpsertContact(r.Context(), id, c, in.ConsentSource); err != nil {
			errs = append(errs, rowErr{i, err.Error()})
			continue
		}
		imported++
	}
	writeJSON(w, 200, map[string]any{"imported": imported, "errors": errs})
}

// readUpload reads one multipart file field, capped at max bytes.
func readUpload(w http.ResponseWriter, r *http.Request, max int64) (name string, data []byte, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, max+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "upload a file in the \"file\" field (max "+strconv.FormatInt(max>>20, 10)+" MB)")
		return "", nil, false
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		writeErr(w, 400, err.Error())
		return "", nil, false
	}
	if int64(len(data)) > max {
		writeErr(w, 413, "file is larger than "+strconv.FormatInt(max>>20, 10)+" MB")
		return "", nil, false
	}
	return hdr.Filename, data, true
}

// parseImport turns an uploaded CSV/Excel file into headers + rows; the
// dashboard maps columns and then calls POST /api/lists/{id}/contacts.
func (d *Deps) parseImport(w http.ResponseWriter, r *http.Request) {
	name, data, ok := readUpload(w, r, 20<<20)
	if !ok {
		return
	}
	sheet, err := importer.Parse(name, data)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, sheet)
}

func (d *Deps) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	name, data, ok := readUpload(w, r, campaigns.MaxImageBytes)
	if !ok {
		return
	}
	a, err := d.Campaigns.SaveImage(r.Context(), filepath.Join(d.DataDir, "attachments"), name, data)
	if errors.Is(err, campaigns.ErrUnsupportedImage) {
		writeErr(w, 400, err.Error())
		return
	}
	respondCode(w, 201, a, err)
}

// getAttachment serves an uploaded image for the dashboard preview.
func (d *Deps) getAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a, err := d.Campaigns.GetAttachment(r.Context(), id)
	if err != nil {
		respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", a.MimeType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, a.LocalPath)
}

// testMessage sends the message (and image) to one number immediately.
func (d *Deps) testMessage(w http.ResponseWriter, r *http.Request) {
	if !d.licensed(w) {
		return
	}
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
	phone, err := campaigns.NormalizePhone(in.Phone, in.DefaultCountryCode)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	text := campaigns.Render(in.Body, in.Name, in.Attributes)
	var img *waha.Media
	if in.AttachmentID > 0 {
		a, err := d.Campaigns.GetAttachment(r.Context(), in.AttachmentID)
		if err != nil {
			writeErr(w, 400, "attachment not found")
			return
		}
		data, err := os.ReadFile(a.LocalPath)
		if err != nil {
			writeErr(w, 500, "attachment missing: "+err.Error())
			return
		}
		img = &waha.Media{FileName: a.FileName, MimeType: a.MimeType, Data: data}
	} else if strings.TrimSpace(text) == "" {
		writeErr(w, 400, "the message is empty")
		return
	}
	id, err := d.Worker.SendTest(r.Context(), waha.ChatID(phone), text, img)
	if err != nil {
		code := 502
		switch {
		case errors.Is(err, license.ErrQuota), errors.Is(err, license.ErrExpired), errors.Is(err, license.ErrNotActive):
			code = 403
		}
		writeErr(w, code, "test message not sent: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"to": phone, "messageId": id, "text": text})
}

func (d *Deps) exit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
	n, err := d.Campaigns.ActiveCount(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if n > 0 && !in.Force {
		writeJSON(w, 409, map[string]any{"activeCampaigns": n,
			"error": "campaigns are running; pending messages will not be sent until WASync is started again"})
		return
	}
	writeJSON(w, 202, map[string]bool{"exiting": true})
	if d.RequestExit != nil {
		go d.RequestExit()
	}
}

// ---- helpers ----

// licensed refuses campaign changes until this computer is activated (when a
// license server is configured). The worker enforces quota per message anyway.
func (d *Deps) licensed(w http.ResponseWriter) bool {
	if d.License.State().NeedsActivation() {
		writeJSON(w, 403, map[string]string{"code": "license_required", "error": "Activate WASync with your license key to create and send campaigns."})
		return false
	}
	return true
}

// activateLicense exchanges a license key from the web app's admin area for a
// device token (kept in the OS keychain) and applies the plan and WAHA
// connection that come with it.
func (d *Deps) activateLicense(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CloudURL string `json:"cloudUrl"`
		Key      string `json:"key"`
		Code     string `json:"code"` // older name for key
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Key == "" {
		in.Key = in.Code
	}
	if strings.TrimSpace(in.Key) == "" {
		writeErr(w, 400, "enter your license key")
		return
	}
	name, _ := os.Hostname()
	st, err := d.License.Activate(r.Context(), in.CloudURL, in.Key, name)
	switch {
	case errors.Is(err, license.ErrUnavailable):
		writeErr(w, 502, "could not reach the license server: "+err.Error())
		return
	case err != nil:
		writeErr(w, 400, err.Error())
		return
	}
	d.Worker.Nudge()
	writeJSON(w, 200, st)
}

// deactivateLicense forgets the device token. The device stays listed in the
// portal until an operator revokes it.
func (d *Deps) deactivateLicense(w http.ResponseWriter, r *http.Request) {
	st, err := d.License.Deactivate()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, st)
}

// wahaClient is the WhatsApp server and session from settings (set by the
// operator when the license manages them) with the key from the keychain.
func (d *Deps) wahaClient(w http.ResponseWriter) (*waha.Client, bool) {
	s := d.Settings.Get()
	if strings.TrimSpace(s.WAHABaseURL) == "" {
		writeJSON(w, 200, waha.Connection{Configured: false, Status: waha.SessionMissing,
			Error: "No WhatsApp server is set up yet. Your WASync administrator adds it to your license."})
		return nil, false
	}
	key, _ := credentials.Get(credentials.WAHAAPIKey)
	return waha.New(s.WAHABaseURL, s.WAHASession, key), true
}

// whatsappReply answers 200 with the connection state; a WAHA problem is
// reported in "error" so the page can show it next to the status.
func whatsappReply(w http.ResponseWriter, st waha.Connection, err error) {
	if err != nil {
		st.Error = err.Error()
	}
	writeJSON(w, 200, st)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func respond(w http.ResponseWriter, v any, err error) { respondCode(w, 200, v, err) }

func respondCode(w http.ResponseWriter, code int, v any, err error) {
	switch {
	case err == nil:
		writeJSON(w, code, v)
	case errors.Is(err, campaigns.ErrNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, campaigns.ErrInvalidState):
		writeErr(w, 409, err.Error())
	case errors.Is(err, campaigns.ErrInvalidPhone), errors.Is(err, campaigns.ErrEmptyAudience),
		errors.Is(err, campaigns.ErrPastSchedule):
		writeErr(w, 400, err.Error())
	default:
		writeErr(w, 500, err.Error())
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(v); err != nil {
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
