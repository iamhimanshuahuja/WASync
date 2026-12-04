// Package security protects the local HTTP API.
//
// "It only listens on 127.0.0.1" is not enough: any website the user visits
// can make the browser send requests to localhost, and DNS rebinding can make
// an attacker's hostname resolve to 127.0.0.1. Defences, in order:
//
//  1. Host header must be a loopback name with the port the request arrived
//     on (defeats DNS rebinding).
//  2. Requests carrying an Origin must come from our exact origin; no CORS
//     headers are ever emitted, so cross-origin reads are impossible.
//  3. API calls need a session cookie, created only by exchanging a
//     single-use launch token that the launcher/tray puts in a URL fragment
//     (fragments never reach server logs, and the page strips it from the
//     address bar immediately).
//  4. State-changing calls also need an X-WASync-CSRF header holding the
//     per-session token, which the SPA reads from /api/session (a same-origin
//     read other localhost ports cannot perform).
//  5. Rate limiting, strict CSP and no-store on auth endpoints.
package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	CookieName      = "wasync_session"
	CSRFHeader      = "X-WASync-CSRF"
	launchTokenTTL  = 2 * time.Minute
	sessionLifetime = 30 * 24 * time.Hour
)

type Guard struct {
	db  *sql.DB
	now func() time.Time

	mu     sync.Mutex
	launch map[string]time.Time // token -> expiry (single use)

	limiter *limiter
}

func NewGuard(db *sql.DB) *Guard {
	return &Guard{db: db, now: time.Now, launch: map[string]time.Time{}, limiter: newLimiter(30, 120)}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// NewLaunchURL returns base + "/auth/launch#t=<token>[&n=<path>]". next is an
// optional in-app path (e.g. "/settings") to land on after sign-in.
func (g *Guard) NewLaunchURL(base, next string) string {
	tok := randomHex(32)
	g.mu.Lock()
	now := g.now()
	for k, exp := range g.launch {
		if now.After(exp) {
			delete(g.launch, k)
		}
	}
	g.launch[tok] = now.Add(launchTokenTTL)
	g.mu.Unlock()
	u := base + "/auth/launch#t=" + tok
	if strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") {
		u += "&n=" + next
	}
	return u
}

func (g *Guard) consumeLaunch(tok string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	exp, ok := g.launch[tok]
	if !ok {
		return false
	}
	delete(g.launch, tok)
	return g.now().Before(exp)
}

// ---- Host / Origin checks ----

func localPort(r *http.Request) string {
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if tcp, ok := a.(*net.TCPAddr); ok {
			return strconv.Itoa(tcp.Port)
		}
	}
	return ""
}

// ValidHost enforces loopback host names with the port this request hit.
func ValidHost(r *http.Request) bool {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		return false
	}
	if lp := localPort(r); lp != "" && port != lp {
		return false
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// SameOrigin is true if Origin is absent or exactly http://<Host>.
func SameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		// Non-browser clients and same-origin GETs may omit it; Sec-Fetch-Site
		// (sent by all modern browsers) catches cross-site navigations.
		sfs := r.Header.Get("Sec-Fetch-Site")
		return sfs == "" || sfs == "same-origin" || sfs == "none"
	}
	return o == "http://"+r.Host
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// ---- Middleware ----

// Headers adds security headers to every response and enforces Host checks.
func (g *Guard) Headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !ValidHost(r) {
			http.Error(w, "invalid host", http.StatusMisdirectedRequest)
			return
		}
		if !g.limiter.allow(clientKey(r)) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}

type Session struct {
	CSRF string
}

func SessionFrom(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(Session)
	return s, ok
}

// RequireSession protects /api/*.
func (g *Guard) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !SameOrigin(r) {
			writeErr(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		c, err := r.Cookie(CookieName)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "not signed in: open WASync from its icon or tray menu")
			return
		}
		sess, err := g.lookup(r.Context(), c.Value)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "session expired: open WASync from its icon or tray menu")
			return
		}
		if !isSafeMethod(r.Method) {
			if r.Header.Get("Origin") == "" {
				writeErr(w, http.StatusForbidden, "origin required")
				return
			}
			got := r.Header.Get(CSRFHeader)
			if subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRF)) != 1 {
				writeErr(w, http.StatusForbidden, "invalid CSRF token")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess)))
	})
}

func (g *Guard) lookup(ctx context.Context, cookie string) (Session, error) {
	var s Session
	var exp int64
	err := g.db.QueryRowContext(ctx, `SELECT csrf_token, expires_at FROM local_sessions WHERE token_hash=?`, hash(cookie)).Scan(&s.CSRF, &exp)
	if err != nil {
		return s, err
	}
	if g.now().UnixMilli() > exp {
		return s, errors.New("expired")
	}
	return s, nil
}

// ---- Auth endpoints ----

// LaunchPage serves the page that reads the fragment token and exchanges it.
func (g *Guard) LaunchPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>WASync</title>` +
		`<body style="font-family:system-ui;padding:2rem">Signing in…<script src="/auth/launch.js"></script></body>`))
}

func (g *Guard) LaunchScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write([]byte(`(function(){var h=location.hash,m=h.match(/t=([0-9a-f]+)/),n=(h.match(/n=(\/[A-Za-z0-9\/_-]*)/)||[])[1]||"/";` +
		`if(n.indexOf("//")===0){n="/";}history.replaceState(null,"","/auth/launch");` +
		`if(!m){location.replace("/");return;}` +
		`fetch("/auth/exchange",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({token:m[1]}),credentials:"same-origin"})` +
		`.then(function(r){if(r.ok){location.replace(n);}else{document.body.textContent="This sign-in link has expired. Open WASync again from its icon or tray menu.";}});})();`))
}

// Exchange trades a launch token for a session cookie.
func (g *Guard) Exchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost || r.Header.Get("Origin") != "http://"+r.Host {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil || !g.consumeLaunch(body.Token) {
		writeErr(w, http.StatusUnauthorized, "invalid or expired launch token")
		return
	}
	cookie := randomHex(32)
	now := g.now()
	if _, err := g.db.ExecContext(r.Context(), `INSERT INTO local_sessions(token_hash,csrf_token,created_at,expires_at) VALUES(?,?,?,?)`,
		hash(cookie), randomHex(32), now.UnixMilli(), now.Add(sessionLifetime).UnixMilli()); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not create session")
		return
	}
	_, _ = g.db.ExecContext(r.Context(), `DELETE FROM local_sessions WHERE expires_at < ?`, now.UnixMilli())
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: cookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds()),
	})
	w.WriteHeader(http.StatusNoContent)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// ---- rate limiting ----

func clientKey(r *http.Request) string {
	if c, err := r.Cookie(CookieName); err == nil {
		return "s:" + hash(c.Value)[:16]
	}
	return "anon"
}

type bucket struct {
	tokens float64
	last   time.Time
}

type limiter struct {
	mu    sync.Mutex
	rate  float64
	burst float64
	b     map[string]*bucket
}

func newLimiter(perSec, burst float64) *limiter {
	return &limiter{rate: perSec, burst: burst, b: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	bk, ok := l.b[key]
	if !ok {
		if len(l.b) > 1000 {
			l.b = map[string]*bucket{}
		}
		bk = &bucket{tokens: l.burst, last: now}
		l.b[key] = bk
	}
	bk.tokens += now.Sub(bk.last).Seconds() * l.rate
	if bk.tokens > l.burst {
		bk.tokens = l.burst
	}
	bk.last = now
	if bk.tokens < 1 {
		return false
	}
	bk.tokens--
	return true
}
