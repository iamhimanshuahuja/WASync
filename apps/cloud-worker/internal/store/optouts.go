package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// StopReason marks numbers that opted out by replying. Only the person can
// undo that, by replying START.
const StopReason = "replied STOP"

type OptOut struct {
	Phone     string `json:"phone"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"createdAt"`
	Removable bool   `json:"removable"`
}

type OptOutPage struct {
	Total int64    `json:"total"`
	Items []OptOut `json:"items"`
}

// OptOuts returns the latest numbers that must not be messaged.
func (s *Store) OptOuts(ctx context.Context, ws string, limit int) (OptOutPage, error) {
	page := OptOutPage{Items: []OptOut{}}
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM cloud_suppressions WHERE workspace_id=$1`, ws).Scan(&page.Total); err != nil {
		return page, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.Query(ctx, `SELECT phone_e164, reason, created_at FROM cloud_suppressions WHERE workspace_id=$1
		ORDER BY created_at DESC, phone_e164 LIMIT $2`, ws, limit)
	if err != nil {
		return page, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OptOut, error) {
		var o OptOut
		var at time.Time
		err := r.Scan(&o.Phone, &o.Reason, &at)
		o.CreatedAt, o.Removable = ms(at), o.Reason != StopReason
		return o, err
	})
	if items != nil {
		page.Items = items
	}
	return page, err
}

// RemoveOptOut allows messages to a number again, unless the person replied STOP.
func (s *Store) RemoveOptOut(ctx context.Context, ws, phone string) error {
	tag, err := s.DB.Exec(ctx, `DELETE FROM cloud_suppressions WHERE workspace_id=$1 AND phone_e164=$2 AND reason<>$3`, ws, phone, StopReason)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ReplyStop opts a number out, if this workspace has messaged it: a "stop" in
// a private conversation is not an opt-out.
func (s *Store) ReplyStop(ctx context.Context, ws, phone string) (bool, error) {
	tag, err := s.DB.Exec(ctx, `INSERT INTO cloud_suppressions(workspace_id,phone_e164,reason)
		SELECT $1,$2,$3 WHERE EXISTS (SELECT 1 FROM cloud_messages WHERE workspace_id=$1 AND phone_e164=$2 AND status IN ('sending','sent','unknown'))
		ON CONFLICT (workspace_id,phone_e164) DO UPDATE SET reason=excluded.reason, created_at=now()
		WHERE cloud_suppressions.reason <> excluded.reason`, ws, phone, StopReason)
	return tag.RowsAffected() > 0, err
}

// ReplyStart undoes ReplyStop. Numbers the workspace blocked itself stay blocked.
func (s *Store) ReplyStart(ctx context.Context, ws, phone string) (bool, error) {
	tag, err := s.DB.Exec(ctx, `DELETE FROM cloud_suppressions WHERE workspace_id=$1 AND phone_e164=$2 AND reason=$3`, ws, phone, StopReason)
	return tag.RowsAffected() > 0, err
}

var ErrSending = errors.New("a message is being sent right now; try again in a minute")

// WhileNotSending runs f while no worker sends for the workspace, and keeps
// sending paused for a few seconds afterwards.
func (s *Store) WhileNotSending(ctx context.Context, ws string, f func() error) error {
	const owner = "settings"
	if _, err := s.DB.Exec(ctx, `INSERT INTO cloud_workspace_state(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, ws); err != nil {
		return err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE cloud_workspace_state SET lease_owner=$2, lease_until=now()+interval '90 seconds'
		WHERE workspace_id=$1 AND (lease_until IS NULL OR lease_until < now())`, ws, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrSending
	}
	ferr := f()
	_, err = s.DB.Exec(context.WithoutCancel(ctx), `UPDATE cloud_workspace_state SET lease_owner=NULL, lease_until=NULL,
		next_send_at=GREATEST(next_send_at, now()+interval '20 seconds') WHERE workspace_id=$1 AND lease_owner=$2`, ws, owner)
	return errors.Join(ferr, err)
}
