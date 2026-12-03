package retention

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/database"
)

func TestRetention(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour).UnixMilli()
	recent := now.Add(-29 * 24 * time.Hour).UnixMilli()

	db.Exec(`INSERT INTO campaigns(id,name,status,created_at,updated_at) VALUES(1,'c','completed',?,?)`, old, old)
	db.Exec(`INSERT INTO messages(id,campaign_id,chat_id,body,status,idempotency_key,created_at,updated_at) VALUES
		(1,1,'a@c.us','old','sent','k1',?,?),(2,1,'b@c.us','new','sent','k2',?,?),(3,1,'c@c.us','queued','pending','k3',?,?)`,
		old, old, recent, recent, old, old)
	db.Exec(`INSERT INTO delivery_events(message_id,event,created_at) VALUES(1,'sent',?),(2,'sent',?)`, old, recent)
	f := filepath.Join(dir, "tmp.bin")
	os.WriteFile(f, []byte("x"), 0o600)
	db.Exec(`INSERT INTO attachments(file_name,mime_type,local_path,temporary,created_at) VALUES('t','x',?,1,?)`, f, old)

	r, err := Run(context.Background(), db, 30, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.BodiesPurged != 1 || r.EventsDeleted != 1 || r.FilesDeleted != 1 {
		t.Fatalf("result %+v", r)
	}
	var body *string
	db.QueryRow(`SELECT body FROM messages WHERE id=3`).Scan(&body)
	if body == nil {
		t.Fatal("pending message body must never be purged")
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("temporary attachment file should be deleted")
	}
}
