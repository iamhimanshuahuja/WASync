package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/message"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
	"github.com/jackc/pgx/v5"
)

// ErrKeyReused: the idempotency key belongs to a different message.
var ErrKeyReused = errors.New("this Idempotency-Key was already used for a different message")

// Single messages are cloud_messages rows without a campaign, submitted
// through the public API and sent by the worker like any other.

type NewMessage struct {
	Phone              string            `json:"phone"`
	DefaultCountryCode string            `json:"defaultCountryCode"`
	Name               string            `json:"name"`
	Attributes         map[string]string `json:"attributes"`
	Body               string            `json:"body"`
	TemplateID         int64             `json:"templateId"`
	AttachmentID       int64             `json:"attachmentId"`
}

type Message struct {
	ID           int64  `json:"id"`
	Phone        string `json:"phone"`
	Name         string `json:"name"`
	Body         string `json:"body"`
	AttachmentID int64  `json:"attachmentId,omitempty"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	CreatedAt    int64  `json:"createdAt"`
	SentAt       *int64 `json:"sentAt,omitempty"`
}

type MessagePage struct {
	Total int64     `json:"total"`
	Items []Message `json:"items"`
}

const messageCols = `id, phone_e164, name, COALESCE(body,''), COALESCE(attachment_id,0), status, COALESCE(last_error,''), created_at, sent_at`

func scanMessage(r pgx.Row) (Message, error) {
	var m Message
	var created time.Time
	var sent *time.Time
	err := r.Scan(&m.ID, &m.Phone, &m.Name, &m.Body, &m.AttachmentID, &m.Status, &m.Error, &created, &sent)
	m.CreatedAt, m.SentAt = ms(created), msp(sent)
	return m, err
}

// QueueMessage queues one message and reports whether it is new. With an
// idempotency key, repeating the same request returns the first message
// instead of queueing another.
func (s *Store) QueueMessage(ctx context.Context, ws string, tokenID int64, idemKey string, in NewMessage) (Message, bool, error) {
	fail := func(err error) (Message, bool, error) { return Message{}, false, err }
	phone, err := message.NormalizePhone(in.Phone, in.DefaultCountryCode)
	if err != nil {
		return fail(err)
	}
	if len(idemKey) > 200 {
		return fail(fmt.Errorf("%w: Idempotency-Key is longer than 200 characters", ErrInvalid))
	}
	if in.TemplateID > 0 {
		if in.Body != "" {
			return fail(fmt.Errorf("%w: send either body or templateId, not both", ErrInvalid))
		}
		err := s.DB.QueryRow(ctx, `SELECT body FROM cloud_templates WHERE id=$1 AND workspace_id=$2`, in.TemplateID, ws).Scan(&in.Body)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(fmt.Errorf("%w: template not found", ErrInvalid))
		}
		if err != nil {
			return fail(err)
		}
	}
	text := message.Render(in.Body, in.Name, in.Attributes)
	if strings.TrimSpace(text) == "" && in.AttachmentID <= 0 {
		return fail(fmt.Errorf("%w: the message is empty", ErrInvalid))
	}
	if idemKey == "" {
		rnd := make([]byte, 16)
		if _, err := rand.Read(rnd); err != nil {
			return fail(err)
		}
		idemKey = "auto-" + hex.EncodeToString(rnd)
	} else {
		idemKey = "key-" + idemKey
	}
	key := "api-" + ws + "-" + idemKey

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback(ctx)
	var att any
	if in.AttachmentID > 0 {
		tag, err := tx.Exec(ctx, `UPDATE cloud_attachments SET temporary=false WHERE id=$1 AND workspace_id=$2`, in.AttachmentID, ws)
		if err != nil {
			return fail(err)
		}
		if tag.RowsAffected() == 0 {
			return fail(fmt.Errorf("%w: attachment not found", ErrInvalid))
		}
		att = in.AttachmentID
	}
	m, err := scanMessage(tx.QueryRow(ctx, `INSERT INTO cloud_messages(workspace_id,contact_id,phone_e164,name,chat_id,body,attachment_id,
		  api_token_id,idempotency_key,status,last_error)
		SELECT $1, c.id, $2, $3, $4, $5, $6, $7, $8,
		  CASE WHEN c.opted_out THEN 'skipped' ELSE 'pending' END, CASE WHEN c.opted_out THEN 'contact opted out' END
		FROM (SELECT 1) one LEFT JOIN cloud_contacts c ON c.workspace_id=$1 AND c.phone_e164=$2
		ON CONFLICT (idempotency_key) DO NOTHING RETURNING `+messageCols,
		ws, phone, in.Name, waha.ChatID(phone), text, att, tokenID, key))
	if errors.Is(err, pgx.ErrNoRows) { // the key was used before
		m, err = scanMessage(tx.QueryRow(ctx, `SELECT `+messageCols+` FROM cloud_messages WHERE idempotency_key=$1`, key))
		if err != nil {
			return fail(err)
		}
		if m.Phone != phone || m.Body != text || m.AttachmentID != max(in.AttachmentID, 0) {
			return fail(ErrKeyReused)
		}
		return m, false, nil
	}
	if err != nil {
		return fail(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cloud_workspace_state(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, ws); err != nil {
		return fail(err)
	}
	return m, true, tx.Commit(ctx)
}

func (s *Store) Message(ctx context.Context, ws string, id int64) (Message, error) {
	m, err := scanMessage(s.DB.QueryRow(ctx, `SELECT `+messageCols+` FROM cloud_messages
		WHERE workspace_id=$1 AND id=$2 AND campaign_id IS NULL`, ws, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) Messages(ctx context.Context, ws, status string, limit, offset int) (MessagePage, error) {
	page := MessagePage{Items: []Message{}}
	if status != "" && !recipientStatuses[status] {
		return page, fmt.Errorf("%w: unknown status", ErrInvalid)
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	const where = ` FROM cloud_messages WHERE workspace_id=$1 AND campaign_id IS NULL AND ($2='' OR status=$2)`
	if err := s.DB.QueryRow(ctx, `SELECT count(*)`+where, ws, status).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := s.DB.Query(ctx, `SELECT `+messageCols+where+` ORDER BY id DESC LIMIT $3 OFFSET $4`, ws, status, limit, max(offset, 0))
	if err != nil {
		return page, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) { return scanMessage(r) })
	if items != nil {
		page.Items = items
	}
	return page, err
}

// CancelMessage cancels a message that is still waiting.
func (s *Store) CancelMessage(ctx context.Context, ws string, id int64) (Message, error) {
	tag, err := s.DB.Exec(ctx, `UPDATE cloud_messages SET status='cancelled', updated_at=now()
		WHERE workspace_id=$1 AND id=$2 AND campaign_id IS NULL AND status='pending'`, ws, id)
	if err != nil {
		return Message{}, err
	}
	m, err := s.Message(ctx, ws, id)
	if err == nil && tag.RowsAffected() == 0 {
		return m, ErrMessageNotPending
	}
	return m, err
}

// ErrMessageNotPending: only a waiting message can be cancelled.
var ErrMessageNotPending = errors.New("only a pending message can be cancelled")
