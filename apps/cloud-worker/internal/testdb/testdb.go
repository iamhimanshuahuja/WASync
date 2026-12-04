// Package testdb gives tests a fresh Postgres database with the Supabase
// migrations applied. Set WASYNC_TEST_DATABASE_URL to a server where the user
// may create databases, e.g. postgres://postgres:pw@127.0.0.1:55439/postgres.
// Without it, database tests are skipped.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := os.Getenv("WASYNC_TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("set WASYNC_TEST_DATABASE_URL to run Postgres tests")
	}
	ctx := context.Background()
	rnd := make([]byte, 4)
	_, _ = rand.Read(rnd)
	name := "wasync_cloud_test_" + hex.EncodeToString(rnd)
	ac, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ac.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	ac.Close(ctx)
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		if ac, err := pgx.Connect(context.Background(), admin); err == nil {
			_, _ = ac.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
			ac.Close(context.Background())
		}
	})

	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "supabase")
	files := []string{filepath.Join(root, "tests", "stub_auth.sql")}
	migs, _ := filepath.Glob(filepath.Join(root, "migrations", "*.sql"))
	sort.Strings(migs)
	for _, f := range append(files, migs...) {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", filepath.Base(f), err)
		}
	}
	return pool
}

// Seed creates a user, a workspace they own with an active license of the
// given quota, and returns (userID, workspaceID).
func Seed(t *testing.T, pool *pgxpool.Pool, quota int) (string, string) {
	t.Helper()
	ctx := context.Background()
	var uid, ws string
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO auth.users VALUES (gen_random_uuid()) RETURNING id::text`).Scan(&uid))
	plan := fmt.Sprintf("p%d", quota)
	_, err := pool.Exec(ctx, `INSERT INTO plans VALUES ($1,'Plan',$2,1,'{"web_app": true}') ON CONFLICT DO NOTHING`, plan, quota)
	must(err)
	must(pool.QueryRow(ctx, `INSERT INTO workspaces(name,owner_id) VALUES ('Acme',$1) RETURNING id::text`, uid).Scan(&ws))
	_, err = pool.Exec(ctx, `INSERT INTO workspace_members VALUES ($1,$2,'owner')`, ws, uid)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO licenses(workspace_id,plan_id,period_start,period_end,expires_at)
		VALUES ($1,$2, now()-interval '1 day', now()+interval '29 days', now()+interval '29 days')`, ws, plan)
	must(err)
	return uid, ws
}
