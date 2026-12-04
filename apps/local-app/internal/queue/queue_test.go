package queue_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/campaigns"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/database"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/license"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/queue"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/waha"
)

type fakeSender struct {
	mu      sync.Mutex
	sent    []string
	fail    map[string]waha.Outcome // chatID -> outcome
	pingErr error
}

func (f *fakeSender) SendText(_ context.Context, chatID, text, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.fail[chatID]; ok {
		return "", &waha.SendError{Outcome: o, Err: errors.New("boom")}
	}
	f.sent = append(f.sent, chatID+"|"+text)
	return "id-" + chatID, nil
}
func (f *fakeSender) SendImage(ctx context.Context, chatID, caption string, img waha.Media, key string) (string, error) {
	return f.SendText(ctx, chatID, "[img:"+img.FileName+"]"+caption, key)
}
func (f *fakeSender) Ping(context.Context) error { return f.pingErr }

type fakeAuth struct {
	err      error
	reserved int
	settled  map[license.Settlement]int
}

func (a *fakeAuth) Reserve(context.Context, string) (string, error) {
	if a.err != nil {
		return "", a.err
	}
	a.reserved++
	return "r", nil
}
func (a *fakeAuth) Settle(_ context.Context, _ string, s license.Settlement) error {
	if a.settled == nil {
		a.settled = map[license.Settlement]int{}
	}
	a.settled[s]++
	return nil
}
func (a *fakeAuth) Edition() string { return "test" }

type env struct {
	db     *sql.DB
	svc    *campaigns.Service
	sender *fakeSender
	auth   *fakeAuth
	w      *queue.Worker
	dir    string
}

func setup(t *testing.T, dir string) *env {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	db, err := database.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &env{db: db, dir: dir, svc: &campaigns.Service{DB: db}, sender: &fakeSender{fail: map[string]waha.Outcome{}}, auth: &fakeAuth{}}
	e.w = queue.New(queue.Options{DB: db,
		Sender:     func() waha.Sender { return e.sender },
		Authorizer: func() license.Authorizer { return e.auth },
		Sleep:      func(context.Context, time.Duration) bool { return true },
	})
	return e
}

func (e *env) campaign(t *testing.T, phones ...string) int64 {
	t.Helper()
	ctx := context.Background()
	list, _ := e.svc.CreateList(ctx, "l")
	tpl, _ := e.svc.CreateTemplate(ctx, "t", "Hi {{name}}")
	for i, p := range phones {
		if _, err := e.svc.UpsertContact(ctx, list, campaigns.Contact{Phone: p, Name: string(rune('A' + i))}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	id, err := e.svc.Create(ctx, campaigns.Campaign{Name: "c", TemplateID: tpl, ListID: list})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func drain(t *testing.T, w *queue.Worker) {
	t.Helper()
	for i := 0; i < 100; i++ {
		worked, err := w.Step(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			return
		}
	}
	t.Fatal("queue did not drain")
}

func TestSendsAllAndCompletes(t *testing.T) {
	e := setup(t, "")
	id := e.campaign(t, "+911111111111", "+922222222222")
	drain(t, e.w)
	e.w.Step(context.Background()) // completion sweep
	c, _ := e.svc.Get(context.Background(), id)
	if c.Counts.Sent != 2 || c.Status != "completed" {
		t.Fatalf("counts=%+v status=%s", c.Counts, c.Status)
	}
	if e.sender.sent[0] != "911111111111@c.us|Hi A" {
		t.Fatalf("rendered: %v", e.sender.sent)
	}
	if e.auth.settled[license.Consumed] != 2 {
		t.Fatalf("settlements: %v", e.auth.settled)
	}
}

func TestCrashRecoveryDoesNotResendUnknown(t *testing.T) {
	dir := t.TempDir()
	e := setup(t, dir)
	id := e.campaign(t, "+911111111111", "+922222222222")
	// Simulate a crash mid-send: one row stuck in 'sending'.
	e.db.Exec(`UPDATE messages SET status='sending' WHERE chat_id='911111111111@c.us'`)
	e.db.Close()

	e2 := setup(t, dir) // "restart"
	n, err := e2.w.Recover(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("recovered=%d err=%v", n, err)
	}
	drain(t, e2.w)
	if len(e2.sender.sent) != 1 || e2.sender.sent[0] != "922222222222@c.us|Hi B" {
		t.Fatalf("only the never-attempted row should be sent, got %v", e2.sender.sent)
	}
	c, _ := e2.svc.Get(context.Background(), id)
	if c.Counts.Unknown != 1 || c.Counts.Sent != 1 {
		t.Fatalf("counts=%+v", c.Counts)
	}
}

func TestLicenseExpiredPausesWithoutTouchingQueue(t *testing.T) {
	e := setup(t, "")
	id := e.campaign(t, "+911111111111")
	e.auth.err = license.ErrExpired
	worked, _ := e.w.Step(context.Background())
	if worked || e.w.Status().State != queue.StateLicenseExp || len(e.sender.sent) != 0 {
		t.Fatalf("worked=%v state=%s sent=%v", worked, e.w.Status().State, e.sender.sent)
	}
	c, _ := e.svc.Get(context.Background(), id)
	if c.Counts.Pending != 1 {
		t.Fatalf("message should stay pending: %+v", c.Counts)
	}
	e.auth.err = nil
	drain(t, e.w)
	if len(e.sender.sent) != 1 {
		t.Fatal("should send after license renewed")
	}
}

func TestQuotaExhausted(t *testing.T) {
	e := setup(t, "")
	e.campaign(t, "+911111111111")
	e.auth.err = license.ErrQuota
	e.w.Step(context.Background())
	if e.w.Status().State != queue.StateQuota {
		t.Fatalf("state=%s", e.w.Status().State)
	}
}

func TestOutcomes(t *testing.T) {
	e := setup(t, "")
	id := e.campaign(t, "+911111111111", "+922222222222", "+933333333333")
	e.sender.fail["911111111111@c.us"] = waha.Permanent
	e.sender.fail["922222222222@c.us"] = waha.Unknown
	drain(t, e.w)
	c, _ := e.svc.Get(context.Background(), id)
	if c.Counts.Failed != 1 || c.Counts.Unknown != 1 || c.Counts.Sent != 1 {
		t.Fatalf("counts=%+v", c.Counts)
	}
	// unknown is consumed (conservative), permanent is released
	if e.auth.settled[license.Released] != 1 || e.auth.settled[license.Consumed] != 2 {
		t.Fatalf("settled=%v", e.auth.settled)
	}
}

func TestNotSentIsRetriedLaterAndPausesQueue(t *testing.T) {
	e := setup(t, "")
	id := e.campaign(t, "+911111111111")
	e.sender.fail["911111111111@c.us"] = waha.NotSent
	e.sender.pingErr = errors.New("down")
	worked, _ := e.w.Step(context.Background())
	if worked {
		t.Fatal("should back off")
	}
	c, _ := e.svc.Get(context.Background(), id)
	if c.Counts.Pending != 1 {
		t.Fatalf("should stay pending for retry: %+v", c.Counts)
	}
	st := e.w.Status().State
	if st != queue.StateWAHADown && st != queue.StateOffline {
		t.Fatalf("state=%s", st)
	}
}

func TestPauseAllAndCampaignPause(t *testing.T) {
	e := setup(t, "")
	ctx := context.Background()
	id := e.campaign(t, "+911111111111")
	e.w.SetPaused(ctx, true)
	drain(t, e.w)
	if len(e.sender.sent) != 0 || e.w.Status().State != queue.StatePaused {
		t.Fatal("paused queue must not send")
	}
	e.w.SetPaused(ctx, false)
	e.svc.Pause(ctx, id)
	drain(t, e.w)
	if len(e.sender.sent) != 0 {
		t.Fatal("paused campaign must not send")
	}
	e.svc.Resume(ctx, id)
	drain(t, e.w)
	if len(e.sender.sent) != 1 {
		t.Fatal("resumed campaign should send")
	}
}

func TestSuppressionAndOptOut(t *testing.T) {
	e := setup(t, "")
	ctx := context.Background()
	e.svc.Suppress(ctx, "+911111111111", "STOP")
	id := e.campaign(t, "+911111111111", "+922222222222")
	// opt-out recorded after start for the second contact is not retroactive;
	// suppression is checked at send time.
	drain(t, e.w)
	c, _ := e.svc.Get(ctx, id)
	if c.Counts.Skipped != 1 || c.Counts.Sent != 1 {
		t.Fatalf("counts=%+v", c.Counts)
	}
}

func TestWorkerRunsWithoutAnyClient(t *testing.T) {
	// The worker is driven only by the DB; there is no frontend in this test.
	e := setup(t, "")
	e.campaign(t, "+911111111111")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.w.Run(ctx); close(done) }()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.sender.mu.Lock()
		n := len(e.sender.sent)
		e.sender.mu.Unlock()
		if n == 1 {
			cancel()
			<-done
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	t.Fatal("background worker did not send")
}
