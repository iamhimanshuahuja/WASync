package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/auth"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

// The public API, /api/v1: for customers' own systems, authenticated with a
// workspace API token (Authorization: Bearer wsk_...). A token names its
// workspace, so there is no workspace header. Tokens work only here, and
// only on the routes below: they can't manage tokens or the WhatsApp link.
//
// Contract: packages/api-contracts/openapi/public-api.json (a test keeps the
// two in step; the web app shows it with Swagger UI).

const (
	tokenPerMinute = 120
	tokenBurst     = 30
)

type v1Route struct {
	method, path string // path below /api/v1
	write        bool   // needs a token with full access
	// handler, if nil, is the web app's handler for the same path below /api.
	handler func(*Deps, http.ResponseWriter, *http.Request)
}

var v1Routes = []v1Route{
	{"GET", "/account", false, (*Deps).account},
	{"POST", "/messages", true, (*Deps).queueMessage},
	{"GET", "/messages", false, nil},
	{"GET", "/messages/{id}", false, (*Deps).getMessage},
	{"POST", "/messages/{id}/cancel", true, (*Deps).cancelMessage},
	{"GET", "/lists", false, nil},
	{"POST", "/lists", true, nil},
	{"POST", "/lists/{id}/contacts", true, nil},
	{"GET", "/templates", false, nil},
	{"POST", "/templates", true, nil},
	{"POST", "/attachments", true, nil},
	{"GET", "/campaigns", false, nil},
	{"POST", "/campaigns", true, nil},
	{"GET", "/campaigns/{id}", false, nil},
	{"GET", "/campaigns/{id}/recipients", false, nil},
	{"POST", "/campaigns/{id}/start", true, nil},
	{"POST", "/campaigns/{id}/schedule", true, nil},
	{"POST", "/campaigns/{id}/pause", true, nil},
	{"POST", "/campaigns/{id}/resume", true, nil},
	{"POST", "/campaigns/{id}/cancel", true, nil},
	{"POST", "/suppressions", true, nil},
}

func token(r *http.Request) store.TokenAuth { return r.Context().Value(tokenKey).(store.TokenAuth) }

// tokenID is 0 for a request of the web app.
func tokenID(r *http.Request) int64 {
	t, _ := r.Context().Value(tokenKey).(store.TokenAuth)
	return t.ID
}

func (d *Deps) v1(webApp http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range v1Routes {
		mux.HandleFunc(rt.method+" /api/v1"+rt.path, func(w http.ResponseWriter, r *http.Request) {
			if rt.write && token(r).Access != "full" {
				writeErr(w, 403, "this API token is read-only; create one with full access")
				return
			}
			if rt.handler != nil {
				rt.handler(d, w, r)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/api" + strings.TrimPrefix(r.URL.Path, "/api/v1")
			r2.URL.RawPath = ""
			webApp.ServeHTTP(w, r2)
		})
	}
	limits := &limiter{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearer(r)
		if !ok {
			writeErr(w, 401, "send your API token: Authorization: Bearer "+store.TokenPrefix+"...")
			return
		}
		if !strings.HasPrefix(raw, store.TokenPrefix) {
			writeErr(w, 401, store.ErrTokenInvalid.Error())
			return
		}
		t, err := d.Store.VerifyAPIToken(r.Context(), raw)
		switch {
		case errors.Is(err, store.ErrTokenInvalid), errors.Is(err, store.ErrTokenRevoked), errors.Is(err, store.ErrTokenExpired):
			writeErr(w, 401, err.Error())
			return
		case err != nil:
			respond(w, 0, nil, err)
			return
		}
		ip := clientIP(r)
		if !t.AllowsIP(ip) {
			if err := d.Store.RecordDenied(r.Context(), t.ID, ip); err != nil {
				d.Log.Error("record refused address", "err", err)
			}
			writeErr(w, 403, "this API token can't be used from "+ip+"; its allowed addresses are set in the web app")
			return
		}
		if wait := limits.take(t.ID, time.Now()); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			writeErr(w, 429, "too many requests: at most "+strconv.Itoa(tokenPerMinute)+" a minute per token")
			return
		}
		rec := &statusRecorder{ResponseWriter: w, code: 200}
		_, route := mux.Handler(r)
		if !t.WebApp {
			writeErr(rec, 403, "this workspace's plan doesn't include the API; ask your WASync administrator to add the web app")
		} else if route == "" {
			writeErr(rec, 404, "no such endpoint; see the API docs in the web app")
		} else {
			ctx := context.WithValue(r.Context(), tokenKey, t)
			ctx = context.WithValue(ctx, userKey, auth.User{ID: t.UserID})
			ctx = context.WithValue(ctx, wsKey, t.WorkspaceID)
			mux.ServeHTTP(rec, r.WithContext(ctx))
		}
		if route == "" {
			route = "unknown endpoint"
		}
		uctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		if err := d.Store.RecordAPIUse(uctx, t.ID, strings.Replace(route, " /api/v1", " ", 1), ip, rec.code >= 400); err != nil {
			d.Log.Error("record API use", "err", err)
		}
	})
}

// clientIP is the caller's address. The service sits behind a reverse proxy
// on the same machine or private network; the last X-Forwarded-For entry is
// the one that proxy added, earlier ones can be made up by the caller.
func clientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	ip := ap.Addr().Unmap()
	if ip.IsLoopback() || ip.IsPrivate() {
		xff := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
		if a, err := netip.ParseAddr(strings.TrimSpace(xff[strings.LastIndex(xff, ",")+1:])); err == nil {
			ip = a.Unmap()
		}
	}
	return ip.String()
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.code = code
	s.ResponseWriter.WriteHeader(code)
}

// limiter is a token bucket per API token, in memory.
type limiter struct {
	mu sync.Mutex
	m  map[int64]*bucket
}

type bucket struct {
	left float64
	at   time.Time
}

// take uses one request, or returns how long to wait for the next one.
func (l *limiter) take(id int64, now time.Time) time.Duration {
	const perSecond = tokenPerMinute / 60.0
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil || len(l.m) > 10000 {
		l.m = map[int64]*bucket{}
	}
	b := l.m[id]
	if b == nil {
		b = &bucket{left: tokenBurst, at: now}
		l.m[id] = b
	}
	b.left = min(tokenBurst, b.left+now.Sub(b.at).Seconds()*perSecond)
	b.at = now
	if b.left < 1 {
		return time.Duration((1 - b.left) / perSecond * float64(time.Second))
	}
	b.left--
	return 0
}

// ---- /api/v1 handlers ----

// account is the call to check a token with: whose it is, what is left of
// the quota, and whether WhatsApp is ready to send.
func (d *Deps) account(w http.ResponseWriter, r *http.Request) {
	t := token(r)
	list, err := d.Store.Workspaces(r.Context(), t.UserID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	st, err := d.Store.Status(r.Context(), t.WorkspaceID, d.Location)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	used, limit, err := d.Store.TokenAllowance(r.Context(), t.ID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	out := map[string]any{"token": map[string]any{"name": t.Name, "access": t.Access, "dailyLimit": limit, "last24h": used}, "sender": st, "ip": clientIP(r)}
	for _, x := range list {
		if x.ID == t.WorkspaceID {
			out["workspace"] = map[string]string{"id": x.ID, "name": x.Name}
			out["license"] = x.License
		}
	}
	wa := waha.Connection{Status: waha.SessionMissing}
	if c, err := d.Store.WAHA(r.Context(), t.WorkspaceID); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if wa, err = c.Status(ctx); err != nil {
			wa.Status = waha.SessionMissing
		}
	}
	out["whatsapp"] = map[string]any{"connected": wa.Status == waha.SessionWorking, "phone": wa.Phone}
	writeJSON(w, 200, out)
}

func (d *Deps) queueMessage(w http.ResponseWriter, r *http.Request) {
	var in store.NewMessage
	if !decode(w, r, &in) {
		return
	}
	var out any
	var created bool
	var err error
	key := r.Header.Get("Idempotency-Key")
	if in.Phones != nil {
		out, created, err = d.Store.QueueMessages(r.Context(), wsID(r), token(r).ID, key, in)
	} else {
		out, created, err = d.Store.QueueMessage(r.Context(), wsID(r), token(r).ID, key, in)
	}
	code := 202
	if !created {
		code = 200
	}
	respond(w, code, out, err)
}

func (d *Deps) getMessage(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		m, err := d.Store.Message(r.Context(), wsID(r), id)
		respond(w, 200, m, err)
	}
}

func (d *Deps) cancelMessage(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		m, err := d.Store.CancelMessage(r.Context(), wsID(r), id)
		respond(w, 200, m, err)
	}
}

// ---- web app: messages sent through the API, and token management ----

func (d *Deps) listMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	page, err := d.Store.Messages(r.Context(), wsID(r), q.Get("status"), limit, offset)
	respond(w, 200, page, err)
}

func (d *Deps) listTokens(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.APITokens(r.Context(), wsID(r), user(r).ID)
	respond(w, 200, nonNil(list), err)
}

func (d *Deps) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string   `json:"name"`
		Access     string   `json:"access"`
		ExpiresAt  *int64   `json:"expiresAt"`
		AllowedIPs []string `json:"allowedIps"`
	}
	if !decode(w, r, &in) {
		return
	}
	t, secret, err := d.Store.CreateAPIToken(r.Context(), wsID(r), user(r).ID, in.Name, in.Access, in.ExpiresAt, in.AllowedIPs)
	respond(w, 201, map[string]any{"token": t, "secret": secret}, err)
}

func (d *Deps) revokeToken(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		t, err := d.Store.RevokeAPIToken(r.Context(), wsID(r), user(r).ID, id)
		respond(w, 200, t, err)
	}
}

func (d *Deps) setAllowedIPs(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		AllowedIPs []string `json:"allowedIps"`
	}
	if decode(w, r, &in) {
		t, err := d.Store.SetAllowedIPs(r.Context(), wsID(r), user(r).ID, id, in.AllowedIPs)
		respond(w, 200, t, err)
	}
}

func (d *Deps) tokenUsage(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		u, err := d.Store.APITokenUsage(r.Context(), wsID(r), user(r).ID, id)
		respond(w, 200, u, err)
	}
}
