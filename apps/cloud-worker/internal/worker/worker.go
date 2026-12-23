// Package worker sends cloud campaigns from Postgres. Several workers (in one
// process or many) can run at once: a worker leases one workspace at a time
// (cloud_workspace_state.lease_owner/lease_until), so a workspace's WhatsApp
// number sends one message at a time and paced by its campaign's delay.
//
// Same status contract as the desktop queue
// (packages/api-contracts/schemas/message-status.md):
//
//	pending --(reserve quota)--> sending --(WAHA)--> sent | failed | unknown
//
// 'sending' is written before the WAHA call. A message found in 'sending'
// after its lease expired (worker crashed mid-send) becomes 'unknown' and is
// never resent automatically. Only provable non-delivery goes back to pending.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	MaxAttempts = 5
	// A lease must outlive one send (45 s timeout) plus its DB writes.
	leaseFor    = 90 * time.Second
	sendTimeout = 45 * time.Second
	idlePoll    = time.Second
	blockedWait = time.Minute
	// Pause after a single message sent through the API (campaigns set their own).
	singleMinDelay = 3000
	singleMaxDelay = 8000
)

type Worker struct {
	DB    *pgxpool.Pool
	Store *store.Store
	ID    string
	// Sender returns the WhatsApp client for a workspace (tests replace it).
	Sender func(ctx context.Context, ws string) (waha.Sender, error)
	Log    *slog.Logger

	linked sync.Map // workspace -> time WAHA last said its number is linked
}

func (w *Worker) sender(ctx context.Context, ws string) (waha.Sender, error) {
	if w.Sender != nil {
		return w.Sender(ctx, ws)
	}
	c, err := w.Store.WAHA(ctx, ws)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Run starts n sending loops and a recovery loop until ctx is cancelled.
func (w *Worker) Run(ctx context.Context, n int) {
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			if _, err := w.Recover(ctx); err != nil && ctx.Err() == nil {
				w.Log.Error("recover", "err", err)
			}
			if n, err := w.Store.StartDue(ctx); err != nil && ctx.Err() == nil {
				w.Log.Error("starting scheduled campaigns", "err", err)
			} else if n > 0 {
				w.Log.Info("started scheduled campaigns", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
	for range max(n, 1) {
		wg.Go(func() {
			for ctx.Err() == nil {
				worked, err := w.Step(ctx)
				if err != nil && ctx.Err() == nil {
					w.Log.Error("step", "err", err)
				}
				if !worked {
					select {
					case <-ctx.Done():
					case <-time.After(idlePoll + time.Duration(rand.IntN(300))*time.Millisecond):
					}
				}
			}
		})
	}
	wg.Wait()
}

// Recover marks messages left in 'sending' by a worker whose lease expired as
// 'unknown'. Their quota stays consumed: they may have been delivered.
func (w *Worker) Recover(ctx context.Context) (int64, error) {
	var n int64
	err := w.DB.QueryRow(ctx, `WITH r AS (
		UPDATE cloud_messages m SET status='unknown', updated_at=now(),
		  last_error='interrupted while sending; delivery outcome unknown, not resent automatically'
		FROM cloud_workspace_state s
		WHERE s.workspace_id=m.workspace_id AND m.status='sending' AND (s.lease_until IS NULL OR s.lease_until < now())
		RETURNING m.workspace_id, m.quota_reservation)
		SELECT count(*), count(settle_quota_ws(workspace_id, quota_reservation, 'consumed')) FROM r`).Scan(&n, new(int64))
	if n > 0 {
		w.Log.Warn("messages with unknown outcome after an interrupted send", "count", n)
	}
	return n, err
}

type job struct {
	id                 int64
	chatID, body, key  string
	attempts           int
	minDelay, maxDelay int64
	attachmentID       int64
}

// outcome of one step, written when the lease is released.
type release struct {
	next   time.Duration // until the workspace may send again
	state  string
	detail string
}

// Step leases one workspace that is due, sends at most one of its messages
// and releases the lease. It returns true if it found a workspace to work on.
func (w *Worker) Step(ctx context.Context) (bool, error) {
	var ws string
	err := w.DB.QueryRow(ctx, `UPDATE cloud_workspace_state s SET lease_owner=$1, lease_until=now()+$2::interval
		WHERE s.workspace_id = (
		  SELECT s2.workspace_id FROM cloud_workspace_state s2
		  WHERE NOT s2.paused AND s2.next_send_at <= now() AND (s2.lease_until IS NULL OR s2.lease_until < now())
		    AND (EXISTS (SELECT 1 FROM cloud_campaigns c WHERE c.workspace_id=s2.workspace_id AND c.status='running')
		      OR EXISTS (SELECT 1 FROM cloud_messages m WHERE m.workspace_id=s2.workspace_id AND m.campaign_id IS NULL
		        AND m.status='pending' AND m.next_attempt_at <= now()))
		  ORDER BY s2.next_send_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING s.workspace_id::text`, w.ID, fmt.Sprintf("%d seconds", int(leaseFor.Seconds()))).Scan(&ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rel, err := w.sendOne(ctx, ws)
	if err == nil {
		err = w.complete(context.Background(), ws) // mark finished campaigns without waiting for the next turn
	}
	if err != nil {
		rel = release{next: 30 * time.Second, state: "error", detail: err.Error()}
	}
	// Release even if ctx was cancelled, so another worker can continue.
	_, rerr := w.DB.Exec(context.Background(), `UPDATE cloud_workspace_state SET lease_owner=NULL, lease_until=NULL,
		next_send_at=now()+$2::interval, state=$3, detail=$4, updated_at=now() WHERE workspace_id=$1 AND lease_owner=$5`,
		ws, fmt.Sprintf("%d milliseconds", rel.next.Milliseconds()), rel.state, rel.detail, w.ID)
	return true, errors.Join(err, rerr)
}

func (w *Worker) sendOne(ctx context.Context, ws string) (release, error) {
	bg := context.Background() // outcome writes must not be lost to a shutdown
	if err := w.complete(ctx, ws); err != nil {
		return release{}, err
	}
	var j job
	// Single messages (API, no campaign) go first: they are usually about
	// something that just happened and shouldn't wait behind a long campaign.
	err := w.DB.QueryRow(ctx, `SELECT m.id, m.chat_id, COALESCE(m.body,''), m.idempotency_key, m.attempts,
		COALESCE(c.min_delay_ms,$2), COALESCE(c.max_delay_ms,$3), COALESCE(c.attachment_id,m.attachment_id,0)
		FROM cloud_messages m LEFT JOIN cloud_campaigns c ON c.id=m.campaign_id
		WHERE m.workspace_id=$1 AND (m.campaign_id IS NULL OR c.status='running') AND m.status='pending' AND m.next_attempt_at <= now()
		ORDER BY m.campaign_id IS NOT NULL, c.started_at, m.id LIMIT 1`, ws, singleMinDelay, singleMaxDelay).
		Scan(&j.id, &j.chatID, &j.body, &j.key, &j.attempts, &j.minDelay, &j.maxDelay, &j.attachmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return release{next: 2 * time.Second, state: "idle"}, nil
	}
	if err != nil {
		return release{}, err
	}

	var suppressed bool
	if err := w.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_suppressions WHERE workspace_id=$1
		AND replace(phone_e164,'+','') || '@c.us' = $2)`, ws, j.chatID).Scan(&suppressed); err != nil {
		return release{}, err
	}
	if suppressed {
		return release{state: "processing"}, w.finish(bg, j.id, "skipped", "suppressed or opted out")
	}

	var img *waha.Media
	if j.attachmentID > 0 {
		a, err := w.Store.Attachment(ctx, ws, j.attachmentID)
		if err != nil {
			return release{state: "processing"}, w.finish(bg, j.id, "failed", "attachment missing: "+err.Error())
		}
		img = &waha.Media{FileName: a.FileName, MimeType: a.MimeType, Data: a.Data}
	}

	sender, err := w.sender(ctx, ws)
	if err != nil {
		return release{next: blockedWait, state: "waha_disconnected", detail: err.Error()}, nil
	}
	// At least every minute, check the number is linked (QR scanned) so an
	// unlinked or logged-out session pauses sending instead of failing messages.
	if t, ok := w.linked.Load(ws); !ok || time.Since(t.(time.Time)) > time.Minute {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		perr := sender.Ping(pctx)
		cancel()
		if perr != nil {
			w.linked.Delete(ws)
			return release{next: 30 * time.Second, state: "waha_disconnected",
				detail: "WhatsApp is not connected (" + perr.Error() + "). Open the WhatsApp page to connect."}, nil
		}
		w.linked.Store(ws, time.Now())
	}

	var resID *string
	var qerr *string
	if err := w.DB.QueryRow(ctx, `SELECT reservation_id::text, error FROM reserve_quota_ws($1, $2)`, ws, j.key).Scan(&resID, &qerr); err != nil {
		return release{}, err
	}
	if qerr != nil {
		switch *qerr {
		case "license_expired":
			return release{next: blockedWait, state: "license_expired", detail: "renew your license to continue sending"}, nil
		case "quota_exhausted":
			return release{next: blockedWait, state: "quota_exhausted", detail: "message quota exhausted for this billing period"}, nil
		case "web_app_not_included":
			return release{next: blockedWait, state: "license_expired", detail: "the plan no longer includes the web app; campaigns wait until it does"}, nil
		}
		return release{next: blockedWait, state: "error", detail: *qerr}, nil
	}
	settle := func(result string) {
		if _, err := w.DB.Exec(bg, `SELECT settle_quota_ws($1, $2::uuid, $3)`, ws, *resID, result); err != nil {
			w.Log.Error("settle quota", "err", err, "message", j.id)
		}
	}

	// Persist 'sending' BEFORE the network call.
	tag, err := w.DB.Exec(ctx, `UPDATE cloud_messages SET status='sending', attempts=attempts+1, quota_reservation=$2::uuid,
		updated_at=now() WHERE id=$1 AND status='pending'`, j.id, *resID)
	if err != nil || tag.RowsAffected() == 0 { // cancelled meanwhile
		settle("released")
		return release{state: "processing"}, err
	}

	sendCtx, cancel := context.WithTimeout(bg, sendTimeout)
	var msgID string
	var sendErr error
	if img != nil {
		msgID, sendErr = sender.SendImage(sendCtx, j.chatID, j.body, *img, j.key)
	} else {
		msgID, sendErr = sender.SendText(sendCtx, j.chatID, j.body, j.key)
	}
	cancel()

	if sendErr == nil {
		settle("consumed")
		_, err := w.DB.Exec(bg, `UPDATE cloud_messages SET status='sent', waha_message_id=$2, sent_at=now(), last_error=NULL,
			updated_at=now() WHERE id=$1`, j.id, msgID)
		return release{next: pace(j), state: "processing"}, err
	}

	outcome := waha.Unknown
	var se *waha.SendError
	if errors.As(sendErr, &se) {
		outcome = se.Outcome
	}
	switch outcome {
	case waha.NotSent: // provably not delivered: retry later
		settle("released")
		back := backoff(j.attempts + 1)
		if j.attempts+1 >= MaxAttempts {
			return release{next: back, state: "waha_disconnected", detail: sendErr.Error()}, w.finish(bg, j.id, "failed", sendErr.Error())
		}
		_, err := w.DB.Exec(bg, `UPDATE cloud_messages SET status='pending', next_attempt_at=now()+$2::interval, last_error=$3,
			updated_at=now() WHERE id=$1`, j.id, fmt.Sprintf("%d milliseconds", back.Milliseconds()), sendErr.Error())
		return release{next: back, state: "waha_disconnected", detail: sendErr.Error()}, err
	case waha.Permanent:
		settle("released")
		return release{next: pace(j), state: "processing"}, w.finish(bg, j.id, "failed", sendErr.Error())
	default: // may have been delivered: count it, never resend automatically
		settle("consumed")
		return release{next: pace(j), state: "processing"}, w.finish(bg, j.id, "unknown", sendErr.Error())
	}
}

// complete marks running campaigns with nothing left to send as completed.
func (w *Worker) complete(ctx context.Context, ws string) error {
	_, err := w.DB.Exec(ctx, `UPDATE cloud_campaigns c SET status='completed', completed_at=now(), updated_at=now()
		WHERE c.workspace_id=$1 AND c.status='running' AND NOT EXISTS (
		  SELECT 1 FROM cloud_messages m WHERE m.campaign_id=c.id AND m.status IN ('pending','sending'))`, ws)
	return err
}

func (w *Worker) finish(ctx context.Context, id int64, status, errMsg string) error {
	_, err := w.DB.Exec(ctx, `UPDATE cloud_messages SET status=$2, last_error=NULLIF($3,''), updated_at=now() WHERE id=$1`, id, status, errMsg)
	return err
}

func pace(j job) time.Duration {
	d := j.minDelay
	if j.maxDelay > j.minDelay {
		d += rand.Int64N(j.maxDelay - j.minDelay)
	}
	return time.Duration(d) * time.Millisecond
}

func backoff(attempt int) time.Duration {
	d := 5 * time.Second << (attempt - 1)
	return min(d, 5*time.Minute)
}

// SendTest sends one message right away outside any campaign, through the
// same quota reservation as campaign messages.
func (w *Worker) SendTest(ctx context.Context, ws, chatID, text string, img *waha.Media, key string) (string, error) {
	var resID *string
	var qerr *string
	if err := w.DB.QueryRow(ctx, `SELECT reservation_id::text, error FROM reserve_quota_ws($1, $2)`, ws, key).Scan(&resID, &qerr); err != nil {
		return "", err
	}
	if qerr != nil {
		return "", QuotaError(*qerr)
	}
	sender, err := w.sender(ctx, ws)
	if err != nil {
		_, _ = w.DB.Exec(context.Background(), `SELECT settle_quota_ws($1, $2::uuid, 'released')`, ws, *resID)
		return "", err
	}
	sendCtx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	var id string
	if img != nil {
		id, err = sender.SendImage(sendCtx, chatID, text, *img, key)
	} else {
		id, err = sender.SendText(sendCtx, chatID, text, key)
	}
	result := "consumed"
	var se *waha.SendError
	if err != nil && errors.As(err, &se) && se.Outcome != waha.Unknown {
		result = "released"
	}
	_, _ = w.DB.Exec(context.Background(), `SELECT settle_quota_ws($1, $2::uuid, $3)`, ws, *resID, result)
	return id, err
}

// QuotaError is a license problem (license_expired, quota_exhausted).
type QuotaError string

func (e QuotaError) Error() string {
	switch e {
	case "license_expired":
		return "the workspace license has expired"
	case "quota_exhausted":
		return "message quota exhausted for this billing period"
	case "web_app_not_included":
		return "this workspace's plan includes the desktop app only"
	}
	return string(e)
}
