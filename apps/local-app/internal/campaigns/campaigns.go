// Package campaigns manages contacts, templates and campaigns in the local DB
// and turns a started campaign into queue rows.
package campaigns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/waha"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrInvalidState  = errors.New("campaign is not in a state that allows this action")
	ErrInvalidPhone  = errors.New("phone must be in E.164 format, e.g. +919876543210")
	ErrEmptyAudience = errors.New("campaign list has no contacts")
)

var e164 = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)

type Service struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Service) now() int64 {
	if s.Now != nil {
		return s.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

type Contact struct {
	ID         int64             `json:"id"`
	Phone      string            `json:"phone"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes"`
}

// UpsertContact creates or updates a contact by phone and adds it to a list.
func (s *Service) UpsertContact(ctx context.Context, listID int64, c Contact, consentSource string) (int64, error) {
	if !e164.MatchString(c.Phone) {
		return 0, ErrInvalidPhone
	}
	attrs, _ := json.Marshal(c.Attributes)
	if c.Attributes == nil {
		attrs = []byte("{}")
	}
	now := s.now()
	var id int64
	err := s.DB.QueryRowContext(ctx, `INSERT INTO contacts(phone_e164,name,attributes,created_at,updated_at)
		VALUES(?,?,?,?,?) ON CONFLICT(phone_e164) DO UPDATE SET name=excluded.name,
		attributes=excluded.attributes, updated_at=excluded.updated_at RETURNING id`,
		c.Phone, c.Name, string(attrs), now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	if listID > 0 {
		if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO contact_list_members(list_id,contact_id) VALUES(?,?)`, listID, id); err != nil {
			return 0, err
		}
	}
	if consentSource != "" {
		_, err = s.DB.ExecContext(ctx, `INSERT INTO consent_records(contact_id,granted,source,recorded_at) VALUES(?,1,?,?)`, id, consentSource, now)
	}
	return id, err
}

func (s *Service) CreateList(ctx context.Context, name string) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `INSERT INTO contact_lists(name,created_at) VALUES(?,?) RETURNING id`, name, s.now()).Scan(&id)
	return id, err
}

func (s *Service) CreateTemplate(ctx context.Context, name, body string) (int64, error) {
	var id int64
	now := s.now()
	err := s.DB.QueryRowContext(ctx, `INSERT INTO templates(name,body,created_at,updated_at) VALUES(?,?,?,?) RETURNING id`,
		name, body, now, now).Scan(&id)
	return id, err
}

func (s *Service) Suppress(ctx context.Context, phone, reason string) error {
	if !e164.MatchString(phone) {
		return ErrInvalidPhone
	}
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO suppressions(phone_e164,reason,created_at) VALUES(?,?,?)`, phone, reason, s.now())
	return err
}

type Campaign struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	TemplateID  int64  `json:"templateId"`
	ListID      int64  `json:"listId"`
	Status      string `json:"status"`
	Mode        string `json:"mode"`
	MinDelayMs  int64  `json:"minDelayMs"`
	MaxDelayMs  int64  `json:"maxDelayMs"`
	// Optional image sent with the message (the message becomes its caption).
	AttachmentID int64 `json:"attachmentId,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	StartedAt   *int64 `json:"startedAt,omitempty"`
	CompletedAt *int64 `json:"completedAt,omitempty"`
	Counts      Counts `json:"counts"`
}

type Counts struct {
	Pending   int `json:"pending"`
	Sent      int `json:"sent"`
	Failed    int `json:"failed"`
	Unknown   int `json:"unknown"`
	Skipped   int `json:"skipped"`
	Cancelled int `json:"cancelled"`
}

func (s *Service) Create(ctx context.Context, c Campaign) (int64, error) {
	if strings.TrimSpace(c.Name) == "" {
		return 0, errors.New("name is required")
	}
	if c.MinDelayMs < 0 || c.MaxDelayMs < c.MinDelayMs {
		return 0, errors.New("invalid delay range")
	}
	if c.Mode == "" {
		c.Mode = "local"
	}
	var att any
	if c.AttachmentID > 0 {
		if _, err := s.GetAttachment(ctx, c.AttachmentID); err != nil {
			return 0, errors.New("attachment not found")
		}
		att = c.AttachmentID
	}
	now := s.now()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO campaigns(name,template_id,list_id,mode,min_delay_ms,max_delay_ms,attachment_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, c.Name, c.TemplateID, c.ListID, c.Mode, c.MinDelayMs, c.MaxDelayMs, att, now, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	if att != nil { // keep the file for as long as the campaign exists
		if _, err := tx.ExecContext(ctx, `UPDATE attachments SET temporary=0, campaign_id=? WHERE id=?`, id, att); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func (s *Service) Get(ctx context.Context, id int64) (Campaign, error) {
	var c Campaign
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,COALESCE(template_id,0),COALESCE(list_id,0),status,mode,
		min_delay_ms,max_delay_ms,COALESCE(attachment_id,0),created_at,started_at,completed_at FROM campaigns WHERE id=?`, id).
		Scan(&c.ID, &c.Name, &c.TemplateID, &c.ListID, &c.Status, &c.Mode, &c.MinDelayMs, &c.MaxDelayMs, &c.AttachmentID, &c.CreatedAt, &c.StartedAt, &c.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	c.Counts, err = s.counts(ctx, id)
	return c, err
}

func (s *Service) List(ctx context.Context) ([]Campaign, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM campaigns ORDER BY id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := make([]Campaign, 0, len(ids))
	for _, id := range ids {
		c, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) counts(ctx context.Context, id int64) (Counts, error) {
	var c Counts
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM messages WHERE campaign_id=? GROUP BY status`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		rows.Scan(&st, &n)
		switch st {
		case "pending", "sending":
			c.Pending += n
		case "sent":
			c.Sent = n
		case "failed":
			c.Failed = n
		case "unknown":
			c.Unknown = n
		case "skipped":
			c.Skipped = n
		case "cancelled":
			c.Cancelled = n
		}
	}
	return c, rows.Err()
}

// Start materializes one queue row per list member and marks the campaign
// running, in a single transaction. Idempotency keys make a double start a
// no-op for rows that already exist.
func (s *Service) Start(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status, body string
	var listID int64
	err = tx.QueryRowContext(ctx, `SELECT c.status, COALESCE(t.body,''), COALESCE(c.list_id,0)
		FROM campaigns c LEFT JOIN templates t ON t.id=c.template_id WHERE c.id=?`, id).Scan(&status, &body, &listID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "draft" {
		return ErrInvalidState
	}
	rows, err := tx.QueryContext(ctx, `SELECT ct.id, ct.phone_e164, ct.name, ct.attributes,
		(SELECT granted FROM consent_records cr WHERE cr.contact_id=ct.id ORDER BY recorded_at DESC, id DESC LIMIT 1)
		FROM contacts ct JOIN contact_list_members m ON m.contact_id=ct.id WHERE m.list_id=?`, listID)
	if err != nil {
		return err
	}
	type rcpt struct {
		id          int64
		phone, name string
		attrs       map[string]string
		consent     sql.NullInt64
	}
	var list []rcpt
	for rows.Next() {
		var r rcpt
		var attrs string
		if err := rows.Scan(&r.id, &r.phone, &r.name, &attrs, &r.consent); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal([]byte(attrs), &r.attrs)
		list = append(list, r)
	}
	rows.Close()
	if len(list) == 0 {
		return ErrEmptyAudience
	}
	now := s.now()
	for _, r := range list {
		st := "pending"
		var lastErr any
		if r.consent.Valid && r.consent.Int64 == 0 {
			st, lastErr = "skipped", "contact opted out"
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO messages(campaign_id,contact_id,chat_id,body,status,
			idempotency_key,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			id, r.id, waha.ChatID(r.phone), Render(body, r.name, r.attrs), st,
			fmt.Sprintf("c%d-ct%d", id, r.id), lastErr, now, now); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET status='running', started_at=?, updated_at=? WHERE id=?`, now, now, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) transition(ctx context.Context, id int64, from []string, to string) error {
	q := `UPDATE campaigns SET status=?, updated_at=? WHERE id=? AND status IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(from)), ",") + `)`
	args := []any{to, s.now(), id}
	for _, f := range from {
		args = append(args, f)
	}
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Get(ctx, id); errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return ErrInvalidState
	}
	return nil
}

func (s *Service) Pause(ctx context.Context, id int64) error {
	return s.transition(ctx, id, []string{"running"}, "paused")
}

func (s *Service) Resume(ctx context.Context, id int64) error {
	return s.transition(ctx, id, []string{"paused"}, "running")
}

// Cancel stops a campaign; pending rows become 'cancelled'. A row currently
// in 'sending' finishes normally.
func (s *Service) Cancel(ctx context.Context, id int64) error {
	if err := s.transition(ctx, id, []string{"draft", "running", "paused"}, "cancelled"); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE messages SET status='cancelled', updated_at=? WHERE campaign_id=? AND status='pending'`, s.now(), id)
	return err
}

// ActiveCount is used by Exit confirmation.
func (s *Service) ActiveCount(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM campaigns WHERE status='running'`).Scan(&n)
	return n, err
}

var placeholder = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.]+)\s*\}\}`)

// Render substitutes {{name}} and {{attr.key}}. Unknown keys render empty.
func Render(body, name string, attrs map[string]string) string {
	return placeholder.ReplaceAllStringFunc(body, func(m string) string {
		key := placeholder.FindStringSubmatch(m)[1]
		if key == "name" {
			return name
		}
		if k, ok := strings.CutPrefix(key, "attr."); ok {
			return attrs[k]
		}
		return ""
	})
}
