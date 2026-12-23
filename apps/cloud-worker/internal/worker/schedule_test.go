package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/testdb"
)

func TestScheduledCampaignStartsOnceWhenDue(t *testing.T) {
	pool := testdb.New(t)
	uid, ws := testdb.Seed(t, pool, 10)
	st := &store.Store{DB: pool}
	ctx := context.Background()
	list, _ := st.CreateList(ctx, ws, "L")
	empty, _ := st.CreateList(ctx, ws, "empty")
	if _, err := st.ImportContacts(ctx, ws, list, "test", "91", []store.ImportContact{
		{Phone: "9413232225", Name: "Asha", Attributes: map[string]string{"city": "Jaipur"}},
	}); err != nil {
		t.Fatal(err)
	}
	tpl, _ := st.CreateTemplate(ctx, ws, "T", "Hi {{name}} from {{City}}")

	past := time.Now().Add(-time.Minute).UnixMilli()
	if _, err := st.CreateCampaign(ctx, ws, uid, store.Campaign{Name: "late", TemplateID: tpl, ListID: list, ScheduledAt: &past}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("past schedule: %v", err)
	}
	at := time.Now().Add(time.Hour).UnixMilli()
	id, err := st.CreateCampaign(ctx, ws, uid, store.Campaign{Name: "later", TemplateID: tpl, ListID: list, ScheduledAt: &at})
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := st.CreateCampaign(ctx, ws, uid, store.Campaign{Name: "nobody", TemplateID: tpl, ListID: empty, ScheduledAt: &at})
	if n, _ := st.StartDue(ctx); n != 0 {
		t.Fatal("started early")
	}
	c, _ := st.Campaign(ctx, ws, id)
	if c.Status != "draft" || c.ScheduledAt == nil || *c.ScheduledAt != at {
		t.Fatalf("scheduled: %+v", c)
	}

	// Time passes; several workers race to start it.
	pool.Exec(ctx, `UPDATE cloud_campaigns SET scheduled_at=now() - interval '1 second' WHERE workspace_id=$1`, ws)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 4 {
		wg.Go(func() {
			n, err := st.StartDue(ctx)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		})
	}
	wg.Wait()
	if total != 1 {
		t.Fatalf("started %d times", total)
	}
	c, _ = st.Campaign(ctx, ws, id)
	if c.Status != "running" || c.ScheduledAt != nil || c.Counts.Pending != 1 {
		t.Fatalf("started: %+v", c)
	}
	var body string
	pool.QueryRow(ctx, `SELECT body FROM cloud_messages WHERE campaign_id=$1`, id).Scan(&body)
	if body != "Hi Asha from Jaipur" {
		t.Fatalf("body %q", body)
	}
	b, _ := st.Campaign(ctx, ws, bad)
	if b.Status != "draft" || b.ScheduledAt != nil || b.ScheduleError == "" {
		t.Fatalf("empty list: %+v", b)
	}
	later := time.Now().Add(time.Hour).UnixMilli()
	if err := st.Schedule(ctx, ws, id, &later, 0); !errors.Is(err, store.ErrInvalidState) {
		t.Fatalf("reschedule running: %v", err)
	}
	if err := st.Schedule(ctx, ws, bad, &later, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.Schedule(ctx, "00000000-0000-0000-0000-000000000000", bad, nil, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace: %v", err)
	}
}
