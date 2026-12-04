package campaigns_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/campaigns"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/database"
)

func TestScheduledCampaignStartsWhenDue(t *testing.T) {
	db, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.UnixMilli(1_800_000_000_000)
	svc := &campaigns.Service{DB: db, Now: func() time.Time { return now }}
	ctx := context.Background()

	list, _ := svc.CreateList(ctx, "l")
	empty, _ := svc.CreateList(ctx, "empty")
	tpl, _ := svc.CreateTemplate(ctx, "t", "Hi {{name}}, {{city}}")
	if _, err := svc.UpsertContact(ctx, list, campaigns.Contact{Phone: "+919413232225", Name: "Asha", Attributes: map[string]string{"city": "Jaipur"}}, "test"); err != nil {
		t.Fatal(err)
	}

	past := now.Add(-time.Minute).UnixMilli()
	if _, err := svc.Create(ctx, campaigns.Campaign{Name: "late", TemplateID: tpl, ListID: list, ScheduledAt: &past}); !errors.Is(err, campaigns.ErrPastSchedule) {
		t.Fatalf("past schedule: %v", err)
	}
	at := now.Add(time.Hour).UnixMilli()
	id, err := svc.Create(ctx, campaigns.Campaign{Name: "later", TemplateID: tpl, ListID: list, ScheduledAt: &at})
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := svc.Create(ctx, campaigns.Campaign{Name: "no one", TemplateID: tpl, ListID: empty, ScheduledAt: &at})

	if n, err := svc.StartDue(ctx); n != 0 || err != nil {
		t.Fatalf("before due: %d %v", n, err)
	}
	c, _ := svc.Get(ctx, id)
	if c.Status != "draft" || c.ScheduledAt == nil || *c.ScheduledAt != at {
		t.Fatalf("scheduled draft: %+v", c)
	}

	now = now.Add(time.Hour)
	if n, err := svc.StartDue(ctx); n != 1 || err != nil {
		t.Fatalf("due: %d %v", n, err)
	}
	c, _ = svc.Get(ctx, id)
	if c.Status != "running" || c.ScheduledAt != nil || c.Counts.Pending != 1 {
		t.Fatalf("started: %+v", c)
	}
	var body string
	db.QueryRow(`SELECT body FROM messages WHERE campaign_id=?`, id).Scan(&body)
	if body != "Hi Asha, Jaipur" {
		t.Fatalf("body %q", body)
	}
	b, _ := svc.Get(ctx, bad)
	if b.Status != "draft" || b.ScheduledAt != nil || b.ScheduleError == "" {
		t.Fatalf("empty list campaign: %+v", b)
	}
	if n, _ := svc.StartDue(ctx); n != 0 {
		t.Fatal("started twice")
	}

	// Reschedule / unschedule only drafts.
	later := now.Add(time.Hour).UnixMilli()
	if err := svc.Schedule(ctx, bad, &later); err != nil {
		t.Fatal(err)
	}
	if err := svc.Schedule(ctx, bad, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.Schedule(ctx, id, &later); !errors.Is(err, campaigns.ErrInvalidState) {
		t.Fatalf("running campaign: %v", err)
	}
	// A cancelled scheduled campaign never starts.
	c2, _ := svc.Create(ctx, campaigns.Campaign{Name: "x", TemplateID: tpl, ListID: list, ScheduledAt: &later})
	if err := svc.Cancel(ctx, c2); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if n, _ := svc.StartDue(ctx); n != 0 {
		t.Fatal("cancelled campaign started")
	}
}
