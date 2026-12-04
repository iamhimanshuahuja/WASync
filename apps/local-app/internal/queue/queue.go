// Package queue is the browser-independent campaign processor.
//
// SQLite is the only source of truth. The worker runs as long as the process
// runs, whether or not a dashboard is open. Every state transition is written
// before the next side effect, so a crash at any point is recoverable:
//
//	pending --(reserve quota)--> sending --(WAHA)--> sent | failed | unknown
//
// On startup, rows left in 'sending' are moved to 'unknown' and are NOT
// resent: we cannot know whether WAHA delivered them.
package queue

import (
	"context"
	crand "crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/license"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

// State is the worker's high-level status, shown in the tray and dashboard.
type State string

const (
	StateIdle         State = "idle"
	StateProcessing   State = "processing"
	StatePaused       State = "paused"
	StateWAHADown     State = "waha_disconnected"
	StateOffline      State = "internet_disconnected"
	StateLicenseExp   State = "license_expired"
	StateQuota        State = "quota_exhausted"
	StateNotActivated State = "not_activated"
	StateError        State = "error"
	StateStopped      State = "stopped"
)

type Status struct {
	State          State  `json:"state"`
	Detail         string `json:"detail,omitempty"`
	ActiveCampaign int64  `json:"activeCampaignId,omitempty"`
	Pending        int    `json:"pending"`
	SentToday      int    `json:"sentToday"`
	UpdatedAt      int64  `json:"updatedAt"`
}

const (
	MaxAttempts  = 5
	pausedKey    = "queue.paused"
	pollInterval = 2 * time.Second
)

type Worker struct {
	db     *sql.DB
	sender func() waha.Sender
	auth   func() license.Authorizer
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration) bool

	mu      sync.Mutex
	status  Status
	subs    map[chan Status]struct{}
	wake    chan struct{}
	backoff time.Duration
	// lastLinked is when WAHA last said the WhatsApp session is linked
	// (WORKING). Checked before sending so an unlinked number pauses the queue
	// instead of failing every message.
	lastLinked time.Time
}

type Options struct {
	DB *sql.DB
	// Sender/Authorizer are looked up per message so settings changes
	// (new WAHA URL, activation) take effect without restarting the worker.
	Sender     func() waha.Sender
	Authorizer func() license.Authorizer
	Now        func() time.Time
	Sleep      func(ctx context.Context, d time.Duration) bool
}

func New(o Options) *Worker {
	w := &Worker{db: o.DB, sender: o.Sender, auth: o.Authorizer, now: o.Now, sleep: o.Sleep,
		subs: map[chan Status]struct{}{}, wake: make(chan struct{}, 1)}
	if w.now == nil {
		w.now = time.Now
	}
	if w.sleep == nil {
		w.sleep = w.interruptibleSleep
	}
	w.status = Status{State: StateIdle}
	return w
}

func (w *Worker) interruptibleSleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-w.wake:
		return true
	case <-t.C:
		return true
	}
}

// Nudge wakes the worker early (campaign started, resumed, ...).
func (w *Worker) Nudge() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Recover reconciles rows interrupted by a crash or power loss.
func (w *Worker) Recover(ctx context.Context) (int64, error) {
	res, err := w.db.ExecContext(ctx, `UPDATE messages SET status='unknown',
		last_error='interrupted while sending; delivery outcome unknown, not resent automatically',
		updated_at=? WHERE status='sending'`, w.now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Run processes until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	defer w.setState(StateStopped, "")
	for ctx.Err() == nil {
		worked, err := w.Step(ctx)
		if err != nil && ctx.Err() == nil {
			w.setState(StateError, err.Error())
		}
		if worked {
			continue
		}
		d := pollInterval
		if w.backoff > 0 {
			d = w.backoff
		}
		if !w.sleep(ctx, d) {
			return
		}
	}
}

type job struct {
	id, campaignID int64
	chatID, body   string
	key            string
	// Optional image (campaign attachment).
	attPath, attName, attMime string
	attempts                  int
	minDelay                  int64
	maxDelay                  int64
}

// Step processes at most one message. It returns true if it did work and the
// caller should continue immediately.
func (w *Worker) Step(ctx context.Context) (bool, error) {
	if paused, err := w.Paused(ctx); err != nil {
		return false, err
	} else if paused {
		w.setState(StatePaused, "all campaigns paused")
		return false, nil
	}
	if err := w.completeFinished(ctx); err != nil {
		return false, err
	}
	j, err := w.next(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		w.backoff = 0
		w.setState(StateIdle, "")
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if suppressed, err := w.isSuppressed(ctx, j.chatID); err != nil {
		return false, err
	} else if suppressed {
		return true, w.finish(ctx, j.id, "skipped", "", "suppressed or opted out")
	}

	// After a failure, and at least every minute, confirm WAHA is reachable
	// and the WhatsApp number is linked before touching the message, so an
	// outage or an unscanned QR code pauses the queue instead of burning retries.
	if w.backoff > 0 || w.now().Sub(w.lastLinked) > time.Minute {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		perr := w.sender().Ping(pctx)
		cancel()
		if perr != nil {
			w.setState(w.classifyDown(ctx), "WhatsApp is not connected: "+perr.Error()+". Open the WhatsApp page to connect.")
			w.backoff = nextBackoff(w.backoff)
			return false, nil
		}
		w.lastLinked = w.now()
	}

	// Load the image before reserving quota: a missing file is a permanent
	// failure of this message, not something to retry.
	var img *waha.Media
	if j.attPath != "" {
		data, err := os.ReadFile(j.attPath)
		if err != nil {
			return true, w.finish(ctx, j.id, "failed", "", "attachment missing: "+err.Error())
		}
		img = &waha.Media{FileName: j.attName, MimeType: j.attMime, Data: data}
	}

	auth := w.auth()
	resID, err := auth.Reserve(ctx, j.key)
	if err != nil {
		w.applyAuthError(err)
		return false, nil
	}

	// Persist 'sending' + reservation BEFORE the network call.
	now := w.now().UnixMilli()
	if _, err := w.db.ExecContext(ctx, `UPDATE messages SET status='sending', attempts=attempts+1,
		quota_reservation=?, updated_at=? WHERE id=? AND status='pending'`, nullable(resID), now, j.id); err != nil {
		_ = auth.Settle(context.Background(), resID, license.Released)
		return false, err
	}
	w.setStateCampaign(StateProcessing, "", j.campaignID)

	// The send itself is not tied to ctx: if the app is quitting mid-request
	// we still want to record the outcome rather than abandon it.
	sendCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	msgID, sendErr := send(sendCtx, w.sender(), j.chatID, j.body, img, j.key)
	cancel()

	if sendErr == nil {
		w.backoff = 0
		_ = auth.Settle(context.Background(), resID, license.Consumed)
		if _, err := w.db.ExecContext(context.Background(), `UPDATE messages SET status='sent', waha_message_id=?,
			sent_at=?, last_error=NULL, updated_at=? WHERE id=?`, msgID, w.now().UnixMilli(), w.now().UnixMilli(), j.id); err != nil {
			return false, err
		}
		w.event(j.id, "sent")
		w.pace(ctx, j)
		return true, nil
	}

	var se *waha.SendError
	outcome := waha.Unknown
	if errors.As(sendErr, &se) {
		outcome = se.Outcome
	}
	switch outcome {
	case waha.NotSent:
		_ = auth.Settle(context.Background(), resID, license.Released)
		w.backoff = nextBackoff(w.backoff)
		w.setState(w.classifyDown(ctx), sendErr.Error())
		if j.attempts+1 >= MaxAttempts {
			return false, w.finish(context.Background(), j.id, "failed", "", sendErr.Error())
		}
		_, err := w.db.ExecContext(context.Background(), `UPDATE messages SET status='pending', next_attempt_at=?,
			last_error=?, updated_at=? WHERE id=?`, w.now().Add(w.backoff).UnixMilli(), sendErr.Error(), w.now().UnixMilli(), j.id)
		return false, err
	case waha.Permanent:
		_ = auth.Settle(context.Background(), resID, license.Released)
		return true, w.finish(context.Background(), j.id, "failed", "", sendErr.Error())
	default:
		// Might have been delivered: count it and never resend automatically.
		_ = auth.Settle(context.Background(), resID, license.Consumed)
		return true, w.finish(context.Background(), j.id, "unknown", "", sendErr.Error())
	}
}

func send(ctx context.Context, s waha.Sender, chatID, text string, img *waha.Media, key string) (string, error) {
	if img != nil {
		return s.SendImage(ctx, chatID, text, *img, key)
	}
	return s.SendText(ctx, chatID, text, key)
}

// SendTest sends one message right away, outside any campaign, so the user
// can check text, variables and image on their own phone. It goes through the
// same quota reservation as campaign messages.
func (w *Worker) SendTest(ctx context.Context, chatID, text string, img *waha.Media) (string, error) {
	rnd := make([]byte, 8)
	_, _ = crand.Read(rnd)
	key := "test-" + hex.EncodeToString(rnd)
	auth := w.auth()
	resID, err := auth.Reserve(ctx, key)
	if err != nil {
		return "", err
	}
	sendCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	id, err := send(sendCtx, w.sender(), chatID, text, img, key)
	var se *waha.SendError
	if err != nil && errors.As(err, &se) && se.Outcome != waha.Unknown {
		_ = auth.Settle(context.Background(), resID, license.Released)
	} else {
		_ = auth.Settle(context.Background(), resID, license.Consumed)
	}
	return id, err
}

func (w *Worker) next(ctx context.Context) (job, error) {
	var j job
	err := w.db.QueryRowContext(ctx, `SELECT m.id, m.campaign_id, m.chat_id, COALESCE(m.body,''), m.idempotency_key,
		m.attempts, c.min_delay_ms, c.max_delay_ms,
		COALESCE(a.local_path,''), COALESCE(a.file_name,''), COALESCE(a.mime_type,'')
		FROM messages m JOIN campaigns c ON c.id = m.campaign_id
		LEFT JOIN attachments a ON a.id = c.attachment_id
		WHERE c.status='running' AND c.mode='local' AND m.status='pending' AND m.next_attempt_at <= ?
		ORDER BY c.started_at, m.id LIMIT 1`, w.now().UnixMilli()).
		Scan(&j.id, &j.campaignID, &j.chatID, &j.body, &j.key, &j.attempts, &j.minDelay, &j.maxDelay,
			&j.attPath, &j.attName, &j.attMime)
	return j, err
}

func (w *Worker) isSuppressed(ctx context.Context, chatID string) (bool, error) {
	var n int
	err := w.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suppressions
		WHERE REPLACE(phone_e164,'+','') || '@c.us' = ?`, chatID).Scan(&n)
	return n > 0, err
}

func (w *Worker) finish(ctx context.Context, id int64, status, wahaID, errMsg string) error {
	_, err := w.db.ExecContext(ctx, `UPDATE messages SET status=?, last_error=?, updated_at=? WHERE id=?`,
		status, nullable(errMsg), w.now().UnixMilli(), id)
	if err == nil {
		w.event(id, status)
	}
	return err
}

func (w *Worker) event(msgID int64, ev string) {
	_, _ = w.db.Exec(`INSERT INTO delivery_events(message_id, event, created_at) VALUES(?,?,?)`, msgID, ev, w.now().UnixMilli())
	w.publish()
}

func (w *Worker) completeFinished(ctx context.Context) error {
	_, err := w.db.ExecContext(ctx, `UPDATE campaigns SET status='completed', completed_at=?, updated_at=?
		WHERE status='running' AND NOT EXISTS (
		  SELECT 1 FROM messages m WHERE m.campaign_id=campaigns.id AND m.status IN ('pending','sending'))`,
		w.now().UnixMilli(), w.now().UnixMilli())
	return err
}

// pace waits a random delay between sends of the same campaign. Pausing or
// quitting interrupts the wait; nothing is lost because state is already saved.
func (w *Worker) pace(ctx context.Context, j job) {
	if j.maxDelay <= 0 {
		return
	}
	d := j.minDelay
	if j.maxDelay > j.minDelay {
		d += rand.Int64N(j.maxDelay - j.minDelay)
	}
	w.sleep(ctx, time.Duration(d)*time.Millisecond)
}

func (w *Worker) classifyDown(ctx context.Context) State {
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := w.sender().Ping(pctx); err == nil {
		return StateIdle
	}
	if !internetUp(pctx) {
		return StateOffline
	}
	return StateWAHADown
}

func (w *Worker) applyAuthError(err error) {
	switch {
	case errors.Is(err, license.ErrExpired):
		w.setState(StateLicenseExp, "renew your license to continue sending")
	case errors.Is(err, license.ErrQuota):
		w.setState(StateQuota, "message quota exhausted for this billing period")
	case errors.Is(err, license.ErrNotActive):
		w.setState(StateNotActivated, "activate this device to send")
	default:
		w.setState(StateOffline, "cannot reach license server; sending paused, queue preserved")
	}
	w.backoff = nextBackoff(w.backoff)
}

func nextBackoff(cur time.Duration) time.Duration {
	if cur == 0 {
		return 5 * time.Second
	}
	if cur*2 > 5*time.Minute {
		return 5 * time.Minute
	}
	return cur * 2
}

// ---- pause / resume ----

func (w *Worker) Paused(ctx context.Context) (bool, error) {
	var v string
	err := w.db.QueryRowContext(ctx, `SELECT value FROM sync_state WHERE key=?`, pausedKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "1", err
}

func (w *Worker) SetPaused(ctx context.Context, paused bool) error {
	v := "0"
	if paused {
		v = "1"
	}
	_, err := w.db.ExecContext(ctx, `INSERT INTO sync_state(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, pausedKey, v, w.now().UnixMilli())
	if err == nil {
		w.Nudge()
		if paused {
			w.setState(StatePaused, "all campaigns paused")
		}
	}
	return err
}

// ---- status pub/sub (SSE, tray) ----

func (w *Worker) setState(s State, detail string) { w.setStateCampaign(s, detail, 0) }

func (w *Worker) setStateCampaign(s State, detail string, campaign int64) {
	w.mu.Lock()
	changed := w.status.State != s || w.status.Detail != detail || w.status.ActiveCampaign != campaign
	w.status.State, w.status.Detail, w.status.ActiveCampaign = s, detail, campaign
	w.mu.Unlock()
	if changed {
		w.publish()
	}
}

func (w *Worker) Status() Status {
	w.mu.Lock()
	st := w.status
	w.mu.Unlock()
	start := time.Date(w.now().Year(), w.now().Month(), w.now().Day(), 0, 0, 0, 0, w.now().Location()).UnixMilli()
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM messages m JOIN campaigns c ON c.id=m.campaign_id
		WHERE m.status='pending' AND c.status IN ('running','paused')`).Scan(&st.Pending)
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE status='sent' AND sent_at >= ?`, start).Scan(&st.SentToday)
	st.UpdatedAt = w.now().UnixMilli()
	return st
}

func (w *Worker) Subscribe() (<-chan Status, func()) {
	ch := make(chan Status, 4)
	w.mu.Lock()
	w.subs[ch] = struct{}{}
	w.mu.Unlock()
	return ch, func() {
		w.mu.Lock()
		delete(w.subs, ch)
		w.mu.Unlock()
	}
}

func (w *Worker) publish() {
	st := w.Status()
	w.mu.Lock()
	defer w.mu.Unlock()
	for ch := range w.subs {
		select {
		case ch <- st:
		default: // slow subscriber; it will get the next update
		}
	}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
