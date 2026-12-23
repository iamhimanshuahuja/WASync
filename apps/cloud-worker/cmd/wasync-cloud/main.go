// wasync-cloud serves the WASync web app API and sends cloud campaigns.
//
// Configuration (environment):
//
//	DATABASE_URL            Postgres of the Supabase project (direct or pooler, session mode)
//	SUPABASE_URL            https://<project>.supabase.co, used to check sign-in tokens
//	SUPABASE_ANON_KEY       the project's anon (publishable) key
//	WASYNC_MEDIA_SECRET     32+ random bytes (hex); signs image links. Same value on every instance
//	WASYNC_ADDR             listen address, default :8080
//	WASYNC_ALLOWED_ORIGINS  comma-separated web app origins allowed to call the API (CORS)
//	WASYNC_WEB_DIR          optional: serve the built web app (apps/web/dist) from the same origin
//	WASYNC_PUBLIC_URL       this service as WAHA reaches it, e.g. https://app.example.com; needed for STOP replies
//	WASYNC_WORKERS          parallel sending loops, default 4 (one workspace each)
//	WASYNC_TIMEZONE         time zone for "sent today", default UTC (e.g. Asia/Kolkata)
//	WASYNC_ROLE             all (default) | api | worker
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/api"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/auth"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/store"
	"github.com/iamhimanshuahuja/wasync/apps/cloud-worker/internal/worker"
	"github.com/jackc/pgx/v5/pgxpool"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func run(log *slog.Logger) error {
	dbURL := env("DATABASE_URL", "")
	supaURL := env("SUPABASE_URL", "")
	anon := env("SUPABASE_ANON_KEY", "")
	if dbURL == "" || supaURL == "" || anon == "" {
		return errors.New("DATABASE_URL, SUPABASE_URL and SUPABASE_ANON_KEY are required")
	}
	secret, err := hex.DecodeString(env("WASYNC_MEDIA_SECRET", ""))
	if err != nil || len(secret) < 32 {
		return errors.New("WASYNC_MEDIA_SECRET must be at least 32 random bytes in hex (openssl rand -hex 32)")
	}
	loc, err := time.LoadLocation(env("WASYNC_TIMEZONE", "UTC"))
	if err != nil {
		return fmt.Errorf("WASYNC_TIMEZONE: %w", err)
	}
	role := env("WASYNC_ROLE", "all")
	workers, _ := strconv.Atoi(env("WASYNC_WORKERS", "4"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = pool.Ping(pctx)
	cancel()
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}

	st := &store.Store{DB: pool}
	host, _ := os.Hostname()
	wk := &worker.Worker{DB: pool, Store: st, ID: fmt.Sprintf("%s-%d", host, os.Getpid()), Log: log.With("component", "worker")}

	done := make(chan struct{})
	if role == "all" || role == "worker" {
		go func() { defer close(done); wk.Run(ctx, workers) }()
		log.Info("worker started", "id", wk.ID, "loops", workers)
	} else {
		close(done)
	}
	if role == "worker" {
		<-done
		return nil
	}

	srv := &http.Server{
		Addr: env("WASYNC_ADDR", ":8080"),
		Handler: api.Routes(&api.Deps{
			Store: st, Worker: wk,
			Auth:           &auth.Verifier{SupabaseURL: supaURL, AnonKey: anon},
			MediaSecret:    secret,
			AllowedOrigins: strings.Split(env("WASYNC_ALLOWED_ORIGINS", ""), ","),
			WebDir:         env("WASYNC_WEB_DIR", ""),
			PublicURL:      env("WASYNC_PUBLIC_URL", ""),
			SupabaseURL:    supaURL,
			Location:       loc,
			Version:        version,
			StartedAt:      time.Now(),
			Log:            log,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "addr", srv.Addr, "version", version)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done // let an in-flight send record its outcome
	return nil
}
