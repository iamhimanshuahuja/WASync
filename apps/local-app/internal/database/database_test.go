package database

import (
	"context"
	"io/fs"
	"testing"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/migrations"
)

func TestOpenMigratesIdempotently(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode=%q err=%v", mode, err)
	}
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	db.Close()

	// Reopen = simulated app upgrade: data dir and DB must be preserved.
	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n)
	files, _ := fs.Glob(migrations.FS, "*.sql")
	if n != len(files) || n < 3 {
		t.Fatalf("expected %d applied migrations, got %d", len(files), n)
	}
}
