package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// TokenPrefix starts every API token, so a leaked one is easy to recognise.
const TokenPrefix = "wsk_"

const maxActiveTokens = 25

var (
	ErrTokenInvalid = errors.New("this API token is not valid")
	ErrTokenRevoked = errors.New("this API token was revoked")
	ErrTokenExpired = errors.New("this API token has expired")
	ErrDailyLimit   = errors.New("daily limit reached")
)

// APIToken is a workspace API token without its secret.
type APIToken struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Hint       string `json:"hint"`   // first and last characters
	Access     string `json:"access"` // read | full
	Status     string `json:"status"` // active | expired | revoked
	CreatedBy  string `json:"createdBy"`
	CreatedAt  int64  `json:"createdAt"`
	ExpiresAt  *int64 `json:"expiresAt,omitempty"`
	LastUsedAt *int64 `json:"lastUsedAt,omitempty"`
	RevokedAt  *int64 `json:"revokedAt,omitempty"`
	LastIP     string `json:"lastIp,omitempty"`
	// AllowedIPs are addresses or ranges (CIDR); empty = usable from anywhere.
	AllowedIPs []string `json:"allowedIps"`
	DeniedAt   *int64   `json:"deniedAt,omitempty"` // last request from another address
	DeniedIP   string   `json:"deniedIp,omitempty"`
	Requests   int64    `json:"requests"` // all time
	Messages   int64    `json:"messages"` // queued, campaigns included, all time
	Waiting    int64    `json:"waiting"`  // of those, not sent yet
	Last24h    int      `json:"last24h"`  // messages counted toward DailyLimit
	DailyLimit int      `json:"dailyLimit"`
	CanRevoke  bool     `json:"canRevoke"`
}

// TokenAuth is what a presented token may do.
type TokenAuth struct {
	ID          int64
	Name        string
	Access      string
	WorkspaceID string
	UserID      string // the member who created it
	WebApp      bool   // the workspace's plan includes the web app
	AllowedIPs  []string
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// managesTokens: owners and admins see and revoke every token of the
// workspace, other members only their own.
const managesTokens = `EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id=t.workspace_id AND wm.user_id=$2
	AND (wm.role IN ('owner','admin') OR t.created_by=$2))`

const tokenCols = `t.id, t.name, t.hint, t.access,
	CASE WHEN t.revoked_at IS NOT NULL THEN 'revoked' WHEN t.expires_at <= now() THEN 'expired' ELSE 'active' END,
	COALESCE(u.email,''), t.created_at, t.expires_at, t.last_used_at, t.revoked_at,
	COALESCE((SELECT sum(requests) FROM api_token_usage x WHERE x.token_id=t.id), 0),
	(SELECT count(*) FROM cloud_messages m WHERE m.api_token_id=t.id),
	(SELECT count(*) FROM cloud_messages m WHERE m.api_token_id=t.id AND m.status='pending'),
	(SELECT count(*) FROM cloud_messages m WHERE m.api_token_id=t.id AND ` + countsToday + `),
	workspace_api_daily_limit(t.workspace_id), COALESCE(t.last_ip,''), t.allowed_ips, t.denied_at, COALESCE(t.denied_ip,'')`

// countsToday: messages m that count toward the token's daily limit.
// Cancelled ones count, or queueing and cancelling would get around it.
const countsToday = `m.created_at > now() - interval '24 hours' AND m.status <> 'skipped'`

func scanToken(r pgx.Row) (APIToken, error) {
	var t APIToken
	var created time.Time
	var exp, used, rev, denied *time.Time
	err := r.Scan(&t.ID, &t.Name, &t.Hint, &t.Access, &t.Status, &t.CreatedBy, &created, &exp, &used, &rev, &t.Requests, &t.Messages, &t.Waiting, &t.Last24h, &t.DailyLimit,
		&t.LastIP, &t.AllowedIPs, &denied, &t.DeniedIP)
	t.CreatedAt, t.ExpiresAt, t.LastUsedAt, t.RevokedAt = ms(created), msp(exp), msp(used), msp(rev)
	t.DeniedAt = msp(denied)
	t.CanRevoke = t.RevokedAt == nil
	return t, err
}

func (s *Store) APITokens(ctx context.Context, ws, userID string) ([]APIToken, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+tokenCols+` FROM api_tokens t LEFT JOIN auth.users u ON u.id=t.created_by
		WHERE t.workspace_id=$1 AND `+managesTokens+` ORDER BY (t.revoked_at IS NOT NULL), t.id DESC`, ws, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIToken, error) { return scanToken(r) })
}

func (s *Store) apiToken(ctx context.Context, ws, userID string, id int64) (APIToken, error) {
	t, err := scanToken(s.DB.QueryRow(ctx, `SELECT `+tokenCols+` FROM api_tokens t LEFT JOIN auth.users u ON u.id=t.created_by
		WHERE t.workspace_id=$1 AND `+managesTokens+` AND t.id=$3`, ws, userID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// CreateAPIToken returns the new token's details and, only here, the token.
// expiresAt is unix ms, nil for no expiry.
func (s *Store) CreateAPIToken(ctx context.Context, ws, userID, name, access string, expiresAt *int64, allowedIPs []string) (APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return APIToken{}, "", fmt.Errorf("%w: give the token a name (up to 80 characters)", ErrInvalid)
	}
	if access != "read" && access != "full" {
		return APIToken{}, "", fmt.Errorf("%w: access must be read or full", ErrInvalid)
	}
	ips, err := cleanIPs(allowedIPs)
	if err != nil {
		return APIToken{}, "", err
	}
	var exp any
	if expiresAt != nil {
		if *expiresAt <= time.Now().UnixMilli() {
			return APIToken{}, "", fmt.Errorf("%w: the expiry date has already passed", ErrInvalid)
		}
		exp = time.UnixMilli(*expiresAt)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return APIToken{}, "", err
	}
	tok := TokenPrefix + hex.EncodeToString(secret)
	hint := tok[:8] + "…" + tok[len(tok)-4:]

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return APIToken{}, "", err
	}
	defer tx.Rollback(ctx)
	// The row lock serializes the count below.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM workspaces WHERE id=$1 FOR UPDATE`, ws); err != nil {
		return APIToken{}, "", err
	}
	var active int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM api_tokens WHERE workspace_id=$1 AND revoked_at IS NULL
		AND (expires_at IS NULL OR expires_at > now())`, ws).Scan(&active); err != nil {
		return APIToken{}, "", err
	}
	if active >= maxActiveTokens {
		return APIToken{}, "", fmt.Errorf("%w: this workspace already has %d active tokens; revoke one first", ErrInvalid, maxActiveTokens)
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO api_tokens(workspace_id,name,token_hash,hint,access,created_by,expires_at,allowed_ips)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, ws, name, hashToken(tok), hint, access, userID, exp, ips).Scan(&id); err != nil {
		return APIToken{}, "", err
	}
	if err := auditToken(ctx, tx, userID, "api_token.create", ws, id, name); err != nil {
		return APIToken{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return APIToken{}, "", err
	}
	t, err := s.apiToken(ctx, ws, userID, id)
	return t, tok, err
}

func auditToken(ctx context.Context, tx pgx.Tx, userID, action, ws string, id int64, name string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(actor_id,action,target,details)
		VALUES($1,$2,$3,jsonb_build_object('tokenId',$4::bigint,'name',$5::text))`, userID, action, ws, id, name)
	return err
}

// lockToken holds the token's row until tx ends, so that queueing, the daily
// limit and revoking can't overlap. Take it before any campaign row.
func lockToken(ctx context.Context, tx pgx.Tx, id int64) error {
	var revoked bool
	err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM api_tokens WHERE id=$1 FOR UPDATE`, id).Scan(&revoked)
	if errors.Is(err, pgx.ErrNoRows) || revoked {
		return ErrTokenRevoked
	}
	return err
}

// checkDailyLimit fails if the messages tx added put the token over its limit.
func checkDailyLimit(ctx context.Context, tx pgx.Tx, id int64) error {
	n, limit, err := tokenAllowance(ctx, tx, id)
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("%w: this API token may queue %d messages in 24 hours", ErrDailyLimit, limit)
	}
	return nil
}

// RevokeAPIToken stops a token at once and cancels everything it queued that
// hasn't been sent, campaigns included. Revoking twice is harmless.
func (s *Store) RevokeAPIToken(ctx context.Context, ws, userID string, id int64) (APIToken, error) {
	t, err := s.apiToken(ctx, ws, userID, id)
	if err != nil || t.RevokedAt != nil {
		return t, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return t, err
	}
	defer tx.Rollback(ctx)
	var revoked bool
	if err := tx.QueryRow(ctx, `SELECT revoke_api_token($1)`, id).Scan(&revoked); err != nil {
		return t, err
	}
	if revoked {
		if err := auditToken(ctx, tx, userID, "api_token.revoke", ws, id, t.Name); err != nil {
			return t, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return t, err
	}
	return s.apiToken(ctx, ws, userID, id)
}

// VerifyAPIToken looks the token up on every request, so a revoked token, or
// one of a blocked user, stops working immediately.
func (s *Store) VerifyAPIToken(ctx context.Context, tok string) (TokenAuth, error) {
	var a TokenAuth
	var revoked, expired, member bool
	err := s.DB.QueryRow(ctx, `SELECT t.id, t.name, t.access, t.workspace_id::text, t.created_by::text,
		t.revoked_at IS NOT NULL, COALESCE(t.expires_at <= now(), false),
		EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id=t.workspace_id AND m.user_id=t.created_by)
		  AND NOT EXISTS (SELECT 1 FROM auth.users u WHERE u.id=t.created_by AND u.banned_until > now()),
		workspace_web_access(t.workspace_id), t.allowed_ips
		FROM api_tokens t WHERE t.token_hash=$1`, hashToken(tok)).
		Scan(&a.ID, &a.Name, &a.Access, &a.WorkspaceID, &a.UserID, &revoked, &expired, &member, &a.WebApp, &a.AllowedIPs)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return a, ErrTokenInvalid
	case err != nil:
		return a, err
	case revoked:
		return a, ErrTokenRevoked
	case expired:
		return a, ErrTokenExpired
	case !member:
		return a, ErrTokenInvalid
	}
	return a, nil
}

// RecordAPIUse counts one request of a token.
func (s *Store) RecordAPIUse(ctx context.Context, id int64, route, ip string, failed bool) error {
	e := 0
	if failed {
		e = 1
	}
	_, err := s.DB.Exec(ctx, `WITH u AS (UPDATE api_tokens SET last_used_at=now(), last_ip=NULLIF($4,'') WHERE id=$1)
		INSERT INTO api_token_usage(token_id,day,route,requests,errors) VALUES($1,(now() AT TIME ZONE 'utc')::date,$2,1,$3)
		ON CONFLICT (token_id,day,route) DO UPDATE SET requests=api_token_usage.requests+1, errors=api_token_usage.errors+excluded.errors`, id, route, e, ip)
	return err
}

type DayUse struct {
	Day      string `json:"day"` // YYYY-MM-DD, UTC
	Requests int    `json:"requests"`
	Errors   int    `json:"errors"`
}

type RouteUse struct {
	Route    string `json:"route"`
	Requests int    `json:"requests"`
	Errors   int    `json:"errors"`
}

// TokenUsage covers the last 30 days, oldest day first, without gaps.
type TokenUsage struct {
	Token  APIToken   `json:"token"`
	Days   []DayUse   `json:"days"`
	Routes []RouteUse `json:"routes"`
}

func (s *Store) APITokenUsage(ctx context.Context, ws, userID string, id int64) (TokenUsage, error) {
	var u TokenUsage
	var err error
	if u.Token, err = s.apiToken(ctx, ws, userID, id); err != nil {
		return u, err
	}
	rows, err := s.DB.Query(ctx, `SELECT to_char(d,'YYYY-MM-DD'), COALESCE(sum(x.requests),0), COALESCE(sum(x.errors),0)
		FROM generate_series((now() AT TIME ZONE 'utc')::date - 29, (now() AT TIME ZONE 'utc')::date, interval '1 day') d
		LEFT JOIN api_token_usage x ON x.token_id=$1 AND x.day=d::date GROUP BY d ORDER BY d`, id)
	if err != nil {
		return u, err
	}
	if u.Days, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DayUse]); err != nil {
		return u, err
	}
	rows, err = s.DB.Query(ctx, `SELECT route, sum(requests), sum(errors) FROM api_token_usage
		WHERE token_id=$1 AND day > (now() AT TIME ZONE 'utc')::date - 30 GROUP BY route ORDER BY 2 DESC, 1`, id)
	if err != nil {
		return u, err
	}
	u.Routes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RouteUse])
	return u, err
}

// TokenAllowance returns the messages a token queued in the last 24 hours and
// how many it may.
func (s *Store) TokenAllowance(ctx context.Context, id int64) (used, limit int, err error) {
	return tokenAllowance(ctx, s.DB, id)
}

func tokenAllowance(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int64) (used, limit int, err error) {
	err = q.QueryRow(ctx, `SELECT (SELECT count(*) FROM cloud_messages m WHERE m.api_token_id=t.id AND `+countsToday+`),
		workspace_api_daily_limit(t.workspace_id) FROM api_tokens t WHERE t.id=$1`, id).Scan(&used, &limit)
	return used, limit, err
}

// cleanIPs checks and normalizes a token's allowed addresses.
func cleanIPs(in []string) ([]string, error) {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if a, err := netip.ParseAddr(v); err == nil && a.Zone() == "" {
			out = append(out, a.Unmap().String())
		} else if p, err := netip.ParsePrefix(v); err == nil && p.Bits() > 0 {
			out = append(out, p.Masked().String())
		} else {
			return nil, fmt.Errorf("%w: %q is not an IP address or range such as 203.0.113.7 or 203.0.113.0/24", ErrInvalid, v)
		}
	}
	if len(out) > 20 {
		return nil, fmt.Errorf("%w: at most 20 addresses per token", ErrInvalid)
	}
	return out, nil
}

// AllowsIP reports whether the token may be used from ip.
func (a TokenAuth) AllowsIP(ip string) bool {
	if len(a.AllowedIPs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, v := range a.AllowedIPs {
		if one, err := netip.ParseAddr(v); err == nil && one == addr {
			return true
		}
		if p, err := netip.ParsePrefix(v); err == nil && p.Contains(addr) {
			return true
		}
	}
	return false
}

// SetAllowedIPs replaces the addresses a token may be used from.
func (s *Store) SetAllowedIPs(ctx context.Context, ws, userID string, id int64, in []string) (APIToken, error) {
	ips, err := cleanIPs(in)
	if err != nil {
		return APIToken{}, err
	}
	t, err := s.apiToken(ctx, ws, userID, id)
	if err != nil {
		return t, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return t, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE api_tokens SET allowed_ips=$2, denied_at=NULL, denied_ip=NULL WHERE id=$1`, id, ips); err != nil {
		return t, err
	}
	if err := auditToken(ctx, tx, userID, "api_token.allowed_ips", ws, id, t.Name); err != nil {
		return t, err
	}
	if err := tx.Commit(ctx); err != nil {
		return t, err
	}
	return s.apiToken(ctx, ws, userID, id)
}

// RecordDenied remembers a request refused because of its address: a sign
// that the token has leaked.
func (s *Store) RecordDenied(ctx context.Context, id int64, ip string) error {
	_, err := s.DB.Exec(ctx, `UPDATE api_tokens SET denied_at=now(), denied_ip=$2 WHERE id=$1`, id, ip)
	return err
}
