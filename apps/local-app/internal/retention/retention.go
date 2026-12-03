// Package retention enforces the local data-retention window (default 30
// days): message bodies are purged, delivery events, logs and temporary
// attachments are deleted. Aggregate counts (status per row) are kept so
// campaign reports stay accurate.
package retention

import (
	"context"
	"database/sql"
	"os"
	"time"
)

type Result struct {
	BodiesPurged  int64 `json:"bodiesPurged"`
	EventsDeleted int64 `json:"eventsDeleted"`
	LogsDeleted   int64 `json:"logsDeleted"`
	FilesDeleted  int64 `json:"filesDeleted"`
}

func Run(ctx context.Context, db *sql.DB, days int, now time.Time) (Result, error) {
	var r Result
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	nowMs := now.UnixMilli()

	res, err := db.ExecContext(ctx, `UPDATE messages SET body=NULL, body_purged_at=?
		WHERE body IS NOT NULL AND created_at < ? AND status NOT IN ('pending','sending')`, nowMs, cutoff)
	if err != nil {
		return r, err
	}
	r.BodiesPurged, _ = res.RowsAffected()

	if res, err = db.ExecContext(ctx, `DELETE FROM delivery_events WHERE created_at < ?`, cutoff); err != nil {
		return r, err
	}
	r.EventsDeleted, _ = res.RowsAffected()

	if res, err = db.ExecContext(ctx, `DELETE FROM app_logs WHERE created_at < ?`, cutoff); err != nil {
		return r, err
	}
	r.LogsDeleted, _ = res.RowsAffected()

	rows, err := db.QueryContext(ctx, `SELECT id, local_path FROM attachments WHERE temporary=1 AND created_at < ?`, cutoff)
	if err != nil {
		return r, err
	}
	type att struct {
		id   int64
		path string
	}
	var list []att
	for rows.Next() {
		var a att
		rows.Scan(&a.id, &a.path)
		list = append(list, a)
	}
	rows.Close()
	for _, a := range list {
		if err := os.Remove(a.path); err != nil && !os.IsNotExist(err) {
			continue
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM attachments WHERE id=?`, a.id); err == nil {
			r.FilesDeleted++
		}
	}
	return r, nil
}

// Loop runs cleanup at start-up and then every 6 hours.
func Loop(ctx context.Context, db *sql.DB, days func() int) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		_, _ = Run(ctx, db, days(), time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
