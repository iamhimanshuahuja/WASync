// Package store is the cloud service's Postgres access. Every method is
// scoped to one workspace; callers check membership first (see api).
//
// JSON shapes match the desktop API (packages/api-contracts/openapi/local-api.yaml)
// so the same React pages work against both.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/message"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound         = errors.New("not found")
	ErrInvalidState     = errors.New("campaign is not in a state that allows this action")
	ErrEmptyAudience    = errors.New("campaign list has no contacts")
	ErrUnsupportedImage = errors.New("only JPEG, PNG or WebP images up to 5 MB are supported")
	ErrInvalid          = errors.New("invalid input")
	ErrPastSchedule     = fmt.Errorf("%w: the scheduled time has already passed; pick a time in the future", ErrInvalid)
	ErrNoWAHA           = errors.New("No WhatsApp server is set up for this workspace yet. Your WASync administrator adds it.")
)

const MaxImageBytes = 5 << 20

type Store struct{ DB *pgxpool.Pool }

func ms(t time.Time) int64 { return t.UnixMilli() }
func msp(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	v := t.UnixMilli()
	return &v
}

// ---- workspaces ----

type License struct {
	Status    string `json:"status"`
	PlanName  string `json:"planName"`
	Quota     int    `json:"quota"`
	Used      int    `json:"used"`
	ExpiresAt int64  `json:"expiresAt"`
}

type Workspace struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Role          string   `json:"role"`
	License       *License `json:"license"`
	WAHAConnected bool     `json:"wahaConnected"`
	// WebApp: the plan includes the web app and cloud sending. Desktop-only
	// workspaces are listed (so the web app can say why) but can't be opened.
	WebApp bool `json:"webApp"`
}

// Workspaces lists the workspaces a user belongs to, with license summary.
// IsSuperadmin reports whether the user operates WASync (public.superadmins).
func (s *Store) IsSuperadmin(ctx context.Context, userID string) (bool, error) {
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM superadmins WHERE user_id=$1)`, userID).Scan(&ok)
	return ok, err
}

func (s *Store) Workspaces(ctx context.Context, userID string) ([]Workspace, error) {
	rows, err := s.DB.Query(ctx, `SELECT w.id::text, w.name, m.role,
		l.status, p.name, license_quota(l.id), l.expires_at,
		(SELECT count(*) FROM quota_reservations q WHERE q.license_id=l.id AND q.status IN ('reserved','consumed') AND q.created_at >= l.period_start),
		EXISTS (SELECT 1 FROM workspace_waha ww WHERE ww.workspace_id=w.id), workspace_web_access(w.id)
		FROM workspace_members m JOIN workspaces w ON w.id=m.workspace_id
		LEFT JOIN LATERAL (SELECT * FROM licenses l WHERE l.workspace_id=w.id AND l.status='active' ORDER BY expires_at DESC LIMIT 1) l ON true
		LEFT JOIN plans p ON p.id=l.plan_id
		WHERE m.user_id=$1 ORDER BY w.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Workspace{}
	for rows.Next() {
		var w Workspace
		var st, plan *string
		var quota, used *int
		var exp *time.Time
		if err := rows.Scan(&w.ID, &w.Name, &w.Role, &st, &plan, &quota, &exp, &used, &w.WAHAConnected, &w.WebApp); err != nil {
			return nil, err
		}
		if st != nil {
			w.License = &License{Status: *st, PlanName: *plan, Quota: *quota, Used: *used, ExpiresAt: exp.UnixMilli()}
			if exp.Before(time.Now()) {
				w.License.Status = "expired"
			}
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Access reports whether user belongs to workspace and whether its plan
// includes the web app.
func (s *Store) Access(ctx context.Context, userID, workspaceID string) (member, webApp bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_members WHERE user_id=$1 AND workspace_id::text=$2),
		workspace_id IS NOT NULL AND workspace_web_access(workspace_id)
		FROM (SELECT (SELECT id FROM workspaces WHERE id::text=$2) AS workspace_id) x`, userID, workspaceID).Scan(&member, &webApp)
	return member, webApp && member, err
}

// WAHA returns the workspace's WhatsApp server (set by an operator) and its
// own session (named after the workspace, linked by QR in the app).
func (s *Store) WAHA(ctx context.Context, ws string) (*waha.Client, error) {
	var url, session string
	var key *string
	err := s.DB.QueryRow(ctx, `SELECT base_url, workspace_waha_session(workspace_id), api_key FROM workspace_waha WHERE workspace_id=$1`, ws).Scan(&url, &session, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoWAHA
	}
	if err != nil {
		return nil, err
	}
	k := ""
	if key != nil {
		k = *key
	}
	return waha.New(url, session, k), nil
}

// ---- lists, contacts, templates ----

type List struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	ContactCount int    `json:"contactCount"`
}

func (s *Store) Lists(ctx context.Context, ws string) ([]List, error) {
	rows, err := s.DB.Query(ctx, `SELECT l.id, l.name, (SELECT count(*) FROM cloud_list_members m WHERE m.list_id=l.id)
		FROM cloud_contact_lists l WHERE l.workspace_id=$1 ORDER BY l.id DESC`, ws)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (List, error) {
		var l List
		err := r.Scan(&l.ID, &l.Name, &l.ContactCount)
		return l, err
	})
}

func (s *Store) CreateList(ctx context.Context, ws, name string) (int64, error) {
	if strings.TrimSpace(name) == "" {
		return 0, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	var id int64
	err := s.DB.QueryRow(ctx, `INSERT INTO cloud_contact_lists(workspace_id,name) VALUES($1,$2) RETURNING id`, ws, name).Scan(&id)
	return id, err
}

type ImportContact struct {
	Phone      string            `json:"phone"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes"`
}

type RowError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type ImportResult struct {
	Imported int        `json:"imported"`
	Errors   []RowError `json:"errors"`
}

// ImportContacts normalizes numbers and upserts contacts into a list, in one
// transaction. Bad rows are reported, not fatal.
func (s *Store) ImportContacts(ctx context.Context, ws string, listID int64, consent, defaultCC string, in []ImportContact) (ImportResult, error) {
	res := ImportResult{Errors: []RowError{}}
	if strings.TrimSpace(consent) == "" {
		return res, fmt.Errorf("%w: consentSource is required (how these contacts opted in)", ErrInvalid)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_contact_lists WHERE id=$1 AND workspace_id=$2)`, listID, ws).Scan(&ok); err != nil {
		return res, err
	}
	if !ok {
		return res, ErrNotFound
	}
	for i, c := range in {
		phone, err := message.NormalizePhone(c.Phone, defaultCC)
		if err != nil {
			res.Errors = append(res.Errors, RowError{i, fmt.Sprintf("%q: %v", c.Phone, err)})
			continue
		}
		attrs := c.Attributes
		if attrs == nil {
			attrs = map[string]string{}
		}
		b, _ := json.Marshal(attrs)
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO cloud_contacts(workspace_id,phone_e164,name,attributes,consent_source)
			VALUES($1,$2,$3,$4,$5) ON CONFLICT (workspace_id,phone_e164) DO UPDATE SET name=excluded.name,
			attributes=excluded.attributes, consent_source=excluded.consent_source, updated_at=now() RETURNING id`,
			ws, phone, c.Name, b, consent).Scan(&id); err != nil {
			return res, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cloud_list_members(list_id,contact_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, listID, id); err != nil {
			return res, err
		}
		res.Imported++
	}
	return res, tx.Commit(ctx)
}

func (s *Store) Suppress(ctx context.Context, ws, phone, reason string) error {
	if !message.IsE164(phone) {
		return message.ErrInvalidPhone
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO cloud_suppressions(workspace_id,phone_e164,reason) VALUES($1,$2,$3)
		ON CONFLICT (workspace_id,phone_e164) DO UPDATE SET reason=excluded.reason
		WHERE cloud_suppressions.reason<>$4`, ws, phone, reason, StopReason)
	return err
}

type Template struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Body string `json:"body"`
}

func (s *Store) Templates(ctx context.Context, ws string) ([]Template, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, body FROM cloud_templates WHERE workspace_id=$1 ORDER BY id DESC`, ws)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Template, error) {
		var t Template
		err := r.Scan(&t.ID, &t.Name, &t.Body)
		return t, err
	})
}

func (s *Store) CreateTemplate(ctx context.Context, ws, name, body string) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `INSERT INTO cloud_templates(workspace_id,name,body) VALUES($1,$2,$3) RETURNING id`, ws, name, body).Scan(&id)
	return id, err
}

// ---- attachments ----

type Attachment struct {
	ID       int64  `json:"id"`
	FileName string `json:"fileName"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	Data     []byte `json:"-"`
}

// SaveImage stores an image after sniffing its type from the bytes.
func (s *Store) SaveImage(ctx context.Context, ws, fileName string, data []byte) (Attachment, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return Attachment{}, ErrUnsupportedImage
	}
	mime := http.DetectContentType(data)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		return Attachment{}, ErrUnsupportedImage
	}
	name := filepath.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if name == "" || name == "." || name == "/" {
		name = "image"
	}
	a := Attachment{FileName: name, MimeType: mime, Size: int64(len(data))}
	err := s.DB.QueryRow(ctx, `INSERT INTO cloud_attachments(workspace_id,file_name,mime_type,size_bytes,data)
		VALUES($1,$2,$3,$4,$5) RETURNING id`, ws, a.FileName, a.MimeType, len(data), data).Scan(&a.ID)
	return a, err
}

func (s *Store) Attachment(ctx context.Context, ws string, id int64) (Attachment, error) {
	a := Attachment{ID: id}
	err := s.DB.QueryRow(ctx, `SELECT file_name, mime_type, size_bytes, data FROM cloud_attachments WHERE id=$1 AND workspace_id=$2`, id, ws).
		Scan(&a.FileName, &a.MimeType, &a.Size, &a.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// ---- campaigns ----

type Counts struct {
	Pending   int `json:"pending"`
	Sent      int `json:"sent"`
	Failed    int `json:"failed"`
	Unknown   int `json:"unknown"`
	Skipped   int `json:"skipped"`
	Cancelled int `json:"cancelled"`
}

type Campaign struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	TemplateID   int64  `json:"templateId"`
	ListID       int64  `json:"listId"`
	Status       string `json:"status"`
	Mode         string `json:"mode"`
	MinDelayMs   int64  `json:"minDelayMs"`
	MaxDelayMs   int64  `json:"maxDelayMs"`
	AttachmentID int64  `json:"attachmentId,omitempty"`
	// ScheduledAt (unix ms) makes a draft start by itself at that time.
	ScheduledAt   *int64 `json:"scheduledAt,omitempty"`
	ScheduleError string `json:"scheduleError,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	StartedAt     *int64 `json:"startedAt,omitempty"`
	CompletedAt   *int64 `json:"completedAt,omitempty"`
	Counts        Counts `json:"counts"`
	// APITokenID is set when the campaign is created through the public API.
	APITokenID int64 `json:"-"`
}

// MinCampaignDelayMs is the shortest pause the cloud API accepts between two
// messages of a campaign; faster sending gets WhatsApp numbers banned.
const MinCampaignDelayMs = 3000

const campaignCols = `c.id, c.name, COALESCE(c.template_id,0), COALESCE(c.list_id,0), c.status, c.min_delay_ms, c.max_delay_ms,
	COALESCE(c.attachment_id,0), c.scheduled_at, COALESCE(c.schedule_error,''), c.created_at, c.started_at, c.completed_at,
	count(m.id) FILTER (WHERE m.status IN ('pending','sending')), count(m.id) FILTER (WHERE m.status='sent'),
	count(m.id) FILTER (WHERE m.status='failed'), count(m.id) FILTER (WHERE m.status='unknown'),
	count(m.id) FILTER (WHERE m.status='skipped'), count(m.id) FILTER (WHERE m.status='cancelled')`

func scanCampaign(r pgx.Row) (Campaign, error) {
	c := Campaign{Mode: "cloud"}
	var created time.Time
	var sched, started, completed *time.Time
	k := &c.Counts
	err := r.Scan(&c.ID, &c.Name, &c.TemplateID, &c.ListID, &c.Status, &c.MinDelayMs, &c.MaxDelayMs, &c.AttachmentID,
		&sched, &c.ScheduleError, &created, &started, &completed, &k.Pending, &k.Sent, &k.Failed, &k.Unknown, &k.Skipped, &k.Cancelled)
	c.CreatedAt, c.StartedAt, c.CompletedAt, c.ScheduledAt = ms(created), msp(started), msp(completed), msp(sched)
	return c, err
}

func (s *Store) Campaigns(ctx context.Context, ws string) ([]Campaign, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+campaignCols+` FROM cloud_campaigns c LEFT JOIN cloud_messages m ON m.campaign_id=c.id
		WHERE c.workspace_id=$1 GROUP BY c.id ORDER BY c.id DESC LIMIT 200`, ws)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Campaign, error) { return scanCampaign(r) })
}

func (s *Store) Campaign(ctx context.Context, ws string, id int64) (Campaign, error) {
	c, err := scanCampaign(s.DB.QueryRow(ctx, `SELECT `+campaignCols+` FROM cloud_campaigns c LEFT JOIN cloud_messages m ON m.campaign_id=c.id
		WHERE c.workspace_id=$1 AND c.id=$2 GROUP BY c.id`, ws, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) CreateCampaign(ctx context.Context, ws, userID string, c Campaign) (int64, error) {
	if strings.TrimSpace(c.Name) == "" {
		return 0, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if c.MinDelayMs < 0 || c.MaxDelayMs < c.MinDelayMs {
		return 0, fmt.Errorf("%w: invalid delay range", ErrInvalid)
	}
	var sched any
	if c.ScheduledAt != nil {
		if *c.ScheduledAt <= time.Now().UnixMilli() {
			return 0, ErrPastSchedule
		}
		sched = time.UnixMilli(*c.ScheduledAt)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	// References must belong to the same workspace.
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_templates WHERE id=$1 AND workspace_id=$3)
		AND EXISTS(SELECT 1 FROM cloud_contact_lists WHERE id=$2 AND workspace_id=$3)`, c.TemplateID, c.ListID, ws).Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("%w: template or list not found", ErrInvalid)
	}
	var att any
	if c.AttachmentID > 0 {
		tag, err := tx.Exec(ctx, `UPDATE cloud_attachments SET temporary=false WHERE id=$1 AND workspace_id=$2`, c.AttachmentID, ws)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, fmt.Errorf("%w: attachment not found", ErrInvalid)
		}
		att = c.AttachmentID
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO cloud_campaigns(workspace_id,name,template_id,list_id,attachment_id,min_delay_ms,max_delay_ms,created_by,scheduled_at,api_token_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10::bigint,0)) RETURNING id`, ws, c.Name, c.TemplateID, c.ListID, att, c.MinDelayMs, c.MaxDelayMs, userID, sched, c.APITokenID).Scan(&id); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// Start materializes one message per list member and marks the campaign
// running, in one transaction. Idempotency keys make a double start harmless.
// tokenID is the API token that starts it, 0 for the web app.
func (s *Store) Start(ctx context.Context, ws string, id, tokenID int64) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if tokenID > 0 {
		if err := lockToken(ctx, tx, tokenID); err != nil {
			return err
		}
	}
	var status, body string
	var listID int64
	err = tx.QueryRow(ctx, `SELECT c.status, COALESCE(t.body,''), COALESCE(c.list_id,0) FROM cloud_campaigns c
		LEFT JOIN cloud_templates t ON t.id=c.template_id WHERE c.id=$1 AND c.workspace_id=$2 FOR UPDATE OF c`, id, ws).Scan(&status, &body, &listID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "draft" {
		return ErrInvalidState
	}
	rows, err := tx.Query(ctx, `SELECT ct.id, ct.phone_e164, ct.name, ct.attributes, ct.opted_out
		FROM cloud_contacts ct JOIN cloud_list_members m ON m.contact_id=ct.id WHERE m.list_id=$1 ORDER BY ct.id`, listID)
	if err != nil {
		return err
	}
	type rcpt struct {
		id          int64
		phone, name string
		attrs       map[string]string
		optedOut    bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
		var x rcpt
		err := r.Scan(&x.id, &x.phone, &x.name, &x.attrs, &x.optedOut)
		return x, err
	})
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return ErrEmptyAudience
	}
	b := &pgx.Batch{}
	for _, r := range list {
		st, lastErr := "pending", any(nil)
		if r.optedOut {
			st, lastErr = "skipped", "contact opted out"
		}
		b.Queue(`INSERT INTO cloud_messages(workspace_id,campaign_id,contact_id,phone_e164,name,chat_id,body,status,idempotency_key,last_error,api_token_id)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11::bigint,0)) ON CONFLICT DO NOTHING`,
			ws, id, r.id, r.phone, r.name, waha.ChatID(r.phone), message.Render(body, r.name, r.attrs), st,
			fmt.Sprintf("cloud-c%d-ct%d", id, r.id), lastErr, tokenID)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return err
	}
	if tokenID > 0 {
		if err := checkDailyLimit(ctx, tx, tokenID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE cloud_campaigns SET status='running', api_token_id=NULLIF($2::bigint,0), started_at=now(), scheduled_at=null,
		schedule_error=null, updated_at=now() WHERE id=$1`, id, tokenID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cloud_workspace_state(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, ws); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Schedule sets (at != nil) or clears the start time of a draft. tokenID is
// the API token that does so, 0 for the web app.
func (s *Store) Schedule(ctx context.Context, ws string, id int64, at *int64, tokenID int64) error {
	var v any
	if at != nil {
		if *at <= time.Now().UnixMilli() {
			return ErrPastSchedule
		}
		v = time.UnixMilli(*at)
	}
	tag, err := s.DB.Exec(ctx, `UPDATE cloud_campaigns SET scheduled_at=$1, schedule_error=null, api_token_id=NULLIF($4::bigint,0), updated_at=now()
		WHERE id=$2 AND workspace_id=$3 AND status='draft'`, v, id, ws, tokenID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Campaign(ctx, ws, id); err != nil {
			return err
		}
		return ErrInvalidState
	}
	return nil
}

// StartDue starts scheduled drafts whose time has come, in any workspace.
// Several workers may run it at once: Start locks the campaign row and only
// starts a draft, so each campaign starts exactly once. A campaign that can't
// start (empty list) loses its schedule and records why.
func (s *Store) StartDue(ctx context.Context) (int, error) {
	type due struct {
		ws    string
		id    int64
		token int64
	}
	rows, err := s.DB.Query(ctx, `SELECT workspace_id::text, id, COALESCE(api_token_id,0) FROM cloud_campaigns
		WHERE status='draft' AND scheduled_at <= now() ORDER BY scheduled_at, id LIMIT 100`)
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.ws, &d.id, &d.token)
	})
	if err != nil {
		return 0, err
	}
	started := 0
	for _, d := range list {
		err := s.Start(ctx, d.ws, d.id, d.token)
		switch {
		case err == nil:
			started++
		case errors.Is(err, ErrInvalidState), errors.Is(err, ErrNotFound):
		case errors.Is(err, ErrEmptyAudience):
			if _, err := s.DB.Exec(ctx, `UPDATE cloud_campaigns SET scheduled_at=null, updated_at=now(),
				schedule_error='Not started at the scheduled time: the contact list is empty.' WHERE id=$1 AND status='draft'`, d.id); err != nil {
				return started, err
			}
		case errors.Is(err, ErrDailyLimit), errors.Is(err, ErrTokenRevoked):
			if _, err := s.DB.Exec(ctx, `UPDATE cloud_campaigns SET scheduled_at=null, updated_at=now(),
				schedule_error=$2 WHERE id=$1 AND status='draft'`, d.id, "Not started at the scheduled time: "+err.Error()+"."); err != nil {
				return started, err
			}
		default:
			return started, err
		}
	}
	return started, nil
}

func (s *Store) transition(ctx context.Context, ws string, id int64, from []string, to string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE cloud_campaigns SET status=$1, updated_at=now() WHERE id=$2 AND workspace_id=$3 AND status = ANY($4)`, to, id, ws, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Campaign(ctx, ws, id); err != nil {
			return err
		}
		return ErrInvalidState
	}
	return nil
}

func (s *Store) Pause(ctx context.Context, ws string, id int64) error {
	return s.transition(ctx, ws, id, []string{"running"}, "paused")
}

func (s *Store) Resume(ctx context.Context, ws string, id int64) error {
	return s.transition(ctx, ws, id, []string{"paused"}, "running")
}

// Cancel stops a campaign; pending messages become cancelled. A message
// already 'sending' finishes normally.
func (s *Store) Cancel(ctx context.Context, ws string, id int64) error {
	if err := s.transition(ctx, ws, id, []string{"draft", "running", "paused"}, "cancelled"); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `UPDATE cloud_messages SET status='cancelled', updated_at=now() WHERE campaign_id=$1 AND status='pending'`, id)
	return err
}

// ---- recipients ----

type Recipient struct {
	Phone     string `json:"phone"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	SentAt    *int64 `json:"sentAt,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type RecipientPage struct {
	Total int64       `json:"total"`
	Items []Recipient `json:"items"`
}

var recipientStatuses = map[string]bool{"pending": true, "sending": true, "sent": true, "failed": true, "unknown": true, "skipped": true, "cancelled": true}

func (s *Store) Recipients(ctx context.Context, ws string, id int64, status, search string, limit, offset int) (RecipientPage, error) {
	c, err := s.Campaign(ctx, ws, id)
	if err != nil {
		return RecipientPage{}, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset = max(offset, 0)
	like := "%" + strings.TrimSpace(search) + "%"
	page := RecipientPage{Items: []Recipient{}}
	var started bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_messages WHERE campaign_id=$1)`, id).Scan(&started); err != nil {
		return page, err
	}
	var rows pgx.Rows
	if !started {
		if status != "" && status != "draft" {
			return page, nil
		}
		where := `FROM cloud_list_members m JOIN cloud_contacts ct ON ct.id=m.contact_id WHERE m.list_id=$1 AND (ct.phone_e164 ILIKE $2 OR ct.name ILIKE $2)`
		if err := s.DB.QueryRow(ctx, `SELECT count(*) `+where, c.ListID, like).Scan(&page.Total); err != nil {
			return page, err
		}
		rows, err = s.DB.Query(ctx, `SELECT ct.phone_e164, ct.name, 'draft', '', NULL::timestamptz, ct.updated_at `+where+
			` ORDER BY ct.name, ct.phone_e164 LIMIT $3 OFFSET $4`, c.ListID, like, limit, offset)
	} else {
		args := []any{id, like}
		where := `FROM cloud_messages m WHERE m.campaign_id=$1 AND (m.phone_e164 ILIKE $2 OR m.name ILIKE $2)`
		if recipientStatuses[status] {
			where += ` AND m.status=$3`
			args = append(args, status)
		}
		if err := s.DB.QueryRow(ctx, `SELECT count(*) `+where, args...).Scan(&page.Total); err != nil {
			return page, err
		}
		n := len(args)
		rows, err = s.DB.Query(ctx, fmt.Sprintf(`SELECT m.phone_e164, m.name, m.status, COALESCE(m.last_error,''), m.sent_at, m.updated_at %s
			ORDER BY m.updated_at DESC, m.id LIMIT $%d OFFSET $%d`, where, n+1, n+2), append(args, limit, offset)...)
	}
	if err != nil {
		return page, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Recipient, error) {
		var x Recipient
		var sent *time.Time
		var upd time.Time
		err := r.Scan(&x.Phone, &x.Name, &x.Status, &x.Error, &sent, &upd)
		x.SentAt, x.UpdatedAt = msp(sent), ms(upd)
		return x, err
	})
	if items != nil {
		page.Items = items
	}
	return page, err
}

// ---- worker status ----

type WorkerStatus struct {
	State          string `json:"state"`
	Detail         string `json:"detail,omitempty"`
	ActiveCampaign int64  `json:"activeCampaignId,omitempty"`
	Pending        int    `json:"pending"`
	SentToday      int    `json:"sentToday"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// Status reports the cloud sender's state for a workspace. "Today" is in loc.
func (s *Store) Status(ctx context.Context, ws string, loc *time.Location) (WorkerStatus, error) {
	st := WorkerStatus{State: "idle"}
	now := time.Now().In(loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var paused, single bool // single: API messages without a campaign are waiting
	var upd *time.Time
	err := s.DB.QueryRow(ctx, `SELECT
		COALESCE((SELECT paused FROM cloud_workspace_state WHERE workspace_id=$1), false),
		COALESCE((SELECT state FROM cloud_workspace_state WHERE workspace_id=$1), 'idle'),
		COALESCE((SELECT detail FROM cloud_workspace_state WHERE workspace_id=$1), ''),
		(SELECT max(updated_at) FROM cloud_messages WHERE workspace_id=$1),
		(SELECT count(*) FROM cloud_messages m LEFT JOIN cloud_campaigns c ON c.id=m.campaign_id
		  WHERE m.workspace_id=$1 AND m.status='pending' AND (m.campaign_id IS NULL OR c.status IN ('running','paused'))),
		EXISTS (SELECT 1 FROM cloud_messages WHERE workspace_id=$1 AND campaign_id IS NULL AND status='pending'),
		(SELECT count(*) FROM cloud_messages WHERE workspace_id=$1 AND status='sent' AND sent_at >= $2),
		COALESCE((SELECT id FROM cloud_campaigns WHERE workspace_id=$1 AND status='running' ORDER BY started_at LIMIT 1), 0)`,
		ws, day).Scan(&paused, &st.State, &st.Detail, &upd, &st.Pending, &single, &st.SentToday, &st.ActiveCampaign)
	if paused {
		st.State, st.Detail = "paused", "all campaigns paused"
	}
	switch {
	case st.State == "idle" && (st.ActiveCampaign > 0 || single):
		st.State = "processing"
	case st.State == "processing" && st.ActiveCampaign == 0 && !single: // everything just finished
		st.State = "idle"
	}
	if upd != nil {
		st.UpdatedAt = upd.UnixMilli()
	}
	return st, err
}

func (s *Store) SetPaused(ctx context.Context, ws string, paused bool) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO cloud_workspace_state(workspace_id,paused) VALUES($1,$2)
		ON CONFLICT (workspace_id) DO UPDATE SET paused=excluded.paused, updated_at=now()`, ws, paused)
	return err
}
