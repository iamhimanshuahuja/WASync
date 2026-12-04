package campaigns

import (
	"context"
	"strings"
)

// Recipient is one row of a campaign's recipient list for the dashboard.
// Before the campaign starts (no messages yet) rows come from its contact list
// with status "draft".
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

// Recipients pages through a campaign's recipients, optionally filtered by
// status and a search on phone or name.
func (s *Service) Recipients(ctx context.Context, campaignID int64, status, search string, limit, offset int) (RecipientPage, error) {
	c, err := s.Get(ctx, campaignID)
	if err != nil {
		return RecipientPage{}, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	like := "%" + strings.TrimSpace(search) + "%"
	page := RecipientPage{Items: []Recipient{}}

	var hasMessages bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE campaign_id=?)`, campaignID).Scan(&hasMessages); err != nil {
		return page, err
	}
	if !hasMessages {
		if status != "" && status != "draft" {
			return page, nil
		}
		where := `FROM contact_list_members m JOIN contacts ct ON ct.id=m.contact_id WHERE m.list_id=? AND (ct.phone_e164 LIKE ? OR ct.name LIKE ?)`
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) `+where, c.ListID, like, like).Scan(&page.Total); err != nil {
			return page, err
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT ct.phone_e164, ct.name, ct.updated_at `+where+` ORDER BY ct.name, ct.phone_e164 LIMIT ? OFFSET ?`,
			c.ListID, like, like, limit, offset)
		if err != nil {
			return page, err
		}
		defer rows.Close()
		for rows.Next() {
			r := Recipient{Status: "draft"}
			if err := rows.Scan(&r.Phone, &r.Name, &r.UpdatedAt); err != nil {
				return page, err
			}
			page.Items = append(page.Items, r)
		}
		return page, rows.Err()
	}

	args := []any{campaignID, like, like}
	where := `FROM messages m LEFT JOIN contacts ct ON ct.id=m.contact_id
		WHERE m.campaign_id=? AND (COALESCE(ct.phone_e164, m.chat_id) LIKE ? OR COALESCE(ct.name,'') LIKE ?)`
	if recipientStatuses[status] {
		where += ` AND m.status=?`
		args = append(args, status)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) `+where, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT COALESCE(ct.phone_e164, '+'||replace(m.chat_id,'@c.us','')), COALESCE(ct.name,''), m.status,
		COALESCE(m.last_error,''), m.sent_at, m.updated_at `+where+` ORDER BY m.updated_at DESC, m.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Recipient
		if err := rows.Scan(&r.Phone, &r.Name, &r.Status, &r.Error, &r.SentAt, &r.UpdatedAt); err != nil {
			return page, err
		}
		page.Items = append(page.Items, r)
	}
	return page, rows.Err()
}
