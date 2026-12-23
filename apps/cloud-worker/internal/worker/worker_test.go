package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/testdb"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeSender records sends; outcome decides each send's result by chat id.
type fakeSender struct {
	mu       sync.Mutex
	sent     map[string]int
	images   int
	inFlight atomic.Int32
	maxConc  atomic.Int32
	outcome  func(chatID string) error
	delay    time.Duration
	pingErr  error
}

func (f *fakeSender) send(chatID string) (string, error) {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxConc.Load()
		if n <= m || f.maxConc.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(f.delay)
	if f.outcome != nil {
		if err := f.outcome(chatID); err != nil {
			return "", err
		}
	}
	f.mu.Lock()
	f.sent[chatID]++
	f.mu.Unlock()
	return "msg-" + chatID, nil
}
func (f *fakeSender) SendText(_ context.Context, chatID, _, _ string) (string, error) {
	return f.send(chatID)
}
func (f *fakeSender) SendImage(_ context.Context, chatID, _ string, _ waha.Media, _ string) (string, error) {
	f.mu.Lock()
	f.images++
	f.mu.Unlock()
	return f.send(chatID)
}
func (f *fakeSender) Ping(context.Context) error { return f.pingErr }

func setup(t *testing.T, quota int, phones ...string) (*pgxpool.Pool, *store.Store, string, int64) {
	pool := testdb.New(t)
	uid, ws := testdb.Seed(t, pool, quota)
	st := &store.Store{DB: pool}
	ctx := context.Background()
	list, err := st.CreateList(ctx, ws, "L")
	if err != nil {
		t.Fatal(err)
	}
	var in []store.ImportContact
	for _, p := range phones {
		in = append(in, store.ImportContact{Phone: p, Name: "N" + p[len(p)-2:]})
	}
	if res, err := st.ImportContacts(ctx, ws, list, "test", "91", in); err != nil || res.Imported != len(phones) {
		t.Fatalf("import %+v %v", res, err)
	}
	tpl, _ := st.CreateTemplate(ctx, ws, "T", "Hi {{name}}")
	id, err := st.CreateCampaign(ctx, ws, uid, store.Campaign{Name: "C", TemplateID: tpl, ListID: list})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(ctx, ws, id, 0); err != nil {
		t.Fatal(err)
	}
	return pool, st, ws, id
}

func newWorker(pool *pgxpool.Pool, st *store.Store, id string, f *fakeSender) *Worker {
	return &Worker{DB: pool, Store: st, ID: id, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sender: func(context.Context, string) (waha.Sender, error) { return f, nil }}
}

func drain(t *testing.T, w *Worker, pool *pgxpool.Pool, ws string) {
	t.Helper()
	for range 200 {
		// skip pacing so the test runs fast
		pool.Exec(context.Background(), `UPDATE cloud_workspace_state SET next_send_at=now() WHERE workspace_id=$1`, ws)
		pool.Exec(context.Background(), `UPDATE cloud_messages SET next_attempt_at=now() WHERE workspace_id=$1 AND status='pending'`, ws)
		if _, err := w.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		var running bool
		pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM cloud_campaigns WHERE workspace_id=$1 AND status='running')`, ws).Scan(&running)
		if !running {
			return
		}
	}
	t.Fatal("campaign did not finish")
}

func TestSendsCampaignAndCountsQuota(t *testing.T) {
	pool, st, ws, id := setup(t, 10, "+919413232225", "9876543210", "09876543211")
	f := &fakeSender{sent: map[string]int{}}
	w := newWorker(pool, st, "w1", f)
	drain(t, w, pool, ws)
	c, _ := st.Campaign(context.Background(), ws, id)
	if c.Status != "completed" || c.Counts.Sent != 3 || c.CompletedAt == nil {
		t.Fatalf("campaign %+v", c)
	}
	if f.sent["919413232225@c.us"] != 1 || f.sent["919876543211@c.us"] != 1 {
		t.Fatalf("sends %v", f.sent)
	}
	var consumed, usage int
	pool.QueryRow(context.Background(), `SELECT count(*) FROM quota_reservations WHERE workspace_id=$1 AND status='consumed' AND source='cloud'`, ws).Scan(&consumed)
	pool.QueryRow(context.Background(), `SELECT sent FROM usage_daily WHERE workspace_id=$1`, ws).Scan(&usage)
	if consumed != 3 || usage != 3 {
		t.Fatalf("consumed %d usage %d", consumed, usage)
	}
	stt, _ := st.Status(context.Background(), ws, time.UTC)
	if stt.SentToday != 3 || stt.Pending != 0 {
		t.Fatalf("status %+v", stt)
	}
}

func TestOutcomesFollowStatusContract(t *testing.T) {
	pool, st, ws, id := setup(t, 10, "+911111111111", "+912222222222", "+913333333333")
	notSentOnce := true
	f := &fakeSender{sent: map[string]int{}, outcome: func(chat string) error {
		switch chat {
		case "911111111111@c.us": // provable non-delivery once, then OK
			if notSentOnce {
				notSentOnce = false
				return &waha.SendError{Outcome: waha.NotSent, Err: errors.New("dial tcp: refused")}
			}
		case "912222222222@c.us":
			return &waha.SendError{Outcome: waha.Unknown, Err: errors.New("timeout")}
		case "913333333333@c.us":
			return &waha.SendError{Outcome: waha.Permanent, Err: errors.New("400 bad chat")}
		}
		return nil
	}}
	w := newWorker(pool, st, "w1", f)
	drain(t, w, pool, ws)
	page, _ := st.Recipients(context.Background(), ws, id, "", "", 10, 0)
	got := map[string]string{}
	for _, r := range page.Items {
		got[r.Phone] = r.Status
	}
	want := map[string]string{"+911111111111": "sent", "+912222222222": "unknown", "+913333333333": "failed"}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: got %s want %s (%v)", k, got[k], v, got)
		}
	}
	var unknownSends int
	pool.QueryRow(context.Background(), `SELECT attempts FROM cloud_messages WHERE phone_e164='+912222222222'`).Scan(&unknownSends)
	if unknownSends != 1 {
		t.Fatalf("unknown message attempted %d times, must be 1", unknownSends)
	}
	// unknown counts against quota, permanent and not-sent attempts do not
	var consumed, released int
	pool.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE status='consumed'), count(*) FILTER (WHERE status='released') FROM quota_reservations WHERE workspace_id=$1`, ws).Scan(&consumed, &released)
	if consumed != 2 {
		t.Fatalf("consumed %d released %d", consumed, released)
	}
}

func TestRecoverMarksInterruptedSendUnknown(t *testing.T) {
	pool, st, ws, id := setup(t, 10, "+914444444444")
	ctx := context.Background()
	// A worker crashed after writing 'sending': lease expired, outcome unknown.
	var res string
	pool.QueryRow(ctx, `SELECT reservation_id::text FROM reserve_quota_ws($1,'k')`, ws).Scan(&res)
	pool.Exec(ctx, `UPDATE cloud_messages SET status='sending', quota_reservation=$2::uuid WHERE campaign_id=$1`, id, res)
	pool.Exec(ctx, `UPDATE cloud_workspace_state SET lease_owner='dead', lease_until=now()-interval '1 second' WHERE workspace_id=$1`, ws)
	w := newWorker(pool, st, "w1", &fakeSender{sent: map[string]int{}})
	if n, err := w.Recover(ctx); err != nil || n != 1 {
		t.Fatalf("recover %d %v", n, err)
	}
	c, _ := st.Campaign(ctx, ws, id)
	if c.Counts.Unknown != 1 {
		t.Fatalf("%+v", c.Counts)
	}
	var status string
	pool.QueryRow(ctx, `SELECT status FROM quota_reservations WHERE id=$1::uuid`, res).Scan(&status)
	if status != "consumed" {
		t.Fatalf("reservation %s", status)
	}
	// A live lease is left alone.
	pool.Exec(ctx, `UPDATE cloud_messages SET status='sending' WHERE campaign_id=$1`, id)
	pool.Exec(ctx, `UPDATE cloud_workspace_state SET lease_owner='alive', lease_until=now()+interval '1 minute' WHERE workspace_id=$1`, ws)
	if n, _ := w.Recover(ctx); n != 0 {
		t.Fatalf("recovered a live send")
	}
}

func TestLeasesPreventDoubleSendsAcrossWorkers(t *testing.T) {
	phones := []string{}
	for i := range 12 {
		phones = append(phones, "+9190000000"+string(rune('1'+i/10))+string(rune('0'+i%10)))
	}
	pool, st, ws, id := setup(t, 100, phones...)
	f := &fakeSender{sent: map[string]int{}, delay: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	for i := range 4 {
		w := newWorker(pool, st, "w"+string(rune('a'+i)), f)
		wg.Go(func() { w.Run(ctx, 3) })
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		c, _ := st.Campaign(context.Background(), ws, id)
		if c.Status == "completed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	c, _ := st.Campaign(context.Background(), ws, id)
	if c.Status != "completed" || c.Counts.Sent != 12 {
		t.Fatalf("%+v", c)
	}
	for chat, n := range f.sent {
		if n != 1 {
			t.Fatalf("%s sent %d times", chat, n)
		}
	}
	if f.maxConc.Load() != 1 {
		t.Fatalf("one workspace sent %d messages at once", f.maxConc.Load())
	}
}

func TestQuotaExhaustedBlocksWorkspace(t *testing.T) {
	pool, st, ws, _ := setup(t, 1, "+915555555551", "+915555555552")
	f := &fakeSender{sent: map[string]int{}}
	w := newWorker(pool, st, "w1", f)
	for range 3 {
		pool.Exec(context.Background(), `UPDATE cloud_workspace_state SET next_send_at=now()`)
		w.Step(context.Background())
	}
	stt, _ := st.Status(context.Background(), ws, time.UTC)
	if len(f.sent) != 1 || stt.State != "quota_exhausted" || stt.Pending != 1 {
		t.Fatalf("sent %v status %+v", f.sent, stt)
	}
}

func TestPausedWorkspaceDoesNotSend(t *testing.T) {
	pool, st, ws, _ := setup(t, 10, "+916666666661")
	st.SetPaused(context.Background(), ws, true)
	f := &fakeSender{sent: map[string]int{}}
	if worked, _ := newWorker(pool, st, "w1", f).Step(context.Background()); worked || len(f.sent) != 0 {
		t.Fatal("sent while paused")
	}
	stt, _ := st.Status(context.Background(), ws, time.UTC)
	if stt.State != "paused" {
		t.Fatal(stt.State)
	}
}

func TestUnlinkedNumberWaitsInsteadOfFailing(t *testing.T) {
	pool, st, ws, id := setup(t, 10, "+917777777771")
	f := &fakeSender{sent: map[string]int{}, pingErr: errors.New(`waha session "x" is SCAN_QR_CODE`)}
	w := newWorker(pool, st, "w1", f)
	w.Step(context.Background())
	c, _ := st.Campaign(context.Background(), ws, id)
	stt, _ := st.Status(context.Background(), ws, time.UTC)
	if len(f.sent) != 0 || c.Counts.Pending != 1 || stt.State != "waha_disconnected" {
		t.Fatalf("sent %v counts %+v state %+v", f.sent, c.Counts, stt)
	}
	// after scanning, it sends
	f.pingErr = nil
	drain(t, w, pool, ws)
	if f.sent["917777777771@c.us"] != 1 {
		t.Fatalf("%v", f.sent)
	}
}
