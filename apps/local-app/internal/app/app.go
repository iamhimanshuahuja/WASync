// Package app wires the local application together and implements the launch
// workflow from docs/ARCHITECTURE.md section "Launch sequence".
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/api"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/autostart"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/browser"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/campaigns"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/database"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/instance"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/license"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/queue"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/retention"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/security"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/server"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/webui"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/waha"
)

type Options struct {
	DataDir     string
	Version     string
	Autostart   bool // launched at OS login: don't open the browser
	NoBrowser   bool
	Logger      *slog.Logger
	OpenBrowser func(string) error
}

type App struct {
	opts      Options
	Log       *slog.Logger
	Lock      *instance.Lock
	DB        *sql.DB
	Settings  *config.Store
	Server    *server.Server
	Worker    *queue.Worker
	Campaigns *campaigns.Service
	License   *license.Manager
	Guard     *security.Guard

	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	exitOnce sync.Once
	Exited   chan struct{}
}

// ErrActivatedExisting means another instance was running and has been asked
// to open its dashboard; the caller should exit 0.
var ErrActivatedExisting = errors.New("activated existing instance")

// Start runs launch steps 1-14. Step 15 (tray) is done by the caller because
// macOS requires the menu bar loop on the main thread.
func Start(o Options) (*App, error) {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.OpenBrowser == nil {
		o.OpenBrowser = browser.Open
	}
	a := &App{opts: o, Log: o.Logger, Exited: make(chan struct{})}

	// 1-2. Single instance.
	lock, err := instance.Acquire(o.DataDir)
	if errors.Is(err, instance.ErrAlreadyRunning) {
		if err := instance.ActivateExisting(o.DataDir); err != nil {
			return nil, err
		}
		return nil, ErrActivatedExisting
	}
	if err != nil {
		return nil, fmt.Errorf("single-instance lock: %w", err)
	}
	a.Lock = lock
	ok := false
	defer func() {
		if !ok {
			a.cleanup()
		}
	}()

	// 3. Configuration.
	if a.Settings, err = config.Open(o.DataDir); err != nil {
		return nil, err
	}
	s := a.Settings.Get()

	// 4-5. Database + migrations.
	if a.DB, err = database.Open(o.DataDir); err != nil {
		return nil, err
	}

	a.Campaigns = &campaigns.Service{DB: a.DB}
	a.Guard = security.NewGuard(a.DB)
	a.License = license.NewManager(o.DataDir, a.Settings, o.Version)
	a.Worker = queue.New(queue.Options{DB: a.DB, Sender: a.sender, Authorizer: a.authorizer})

	deps := &api.Deps{
		DB: a.DB, Settings: a.Settings, Worker: a.Worker, Campaigns: a.Campaigns, Guard: a.Guard,
		Version: o.Version, DataDir: o.DataDir, Edition: func() string { return a.authorizer().Edition() },
		License:        a.License,
		InstanceSecret: lock.Secret,
		OpenDashboard:  func() { a.OpenDashboard("/") },
		RequestExit:    a.Exit,
		ApplySettings:  a.applySettings,
		PortChanged:    func(url string) { a.OpenDashboard("/settings") },
	}
	handler := api.Routes(deps, webui.Handler())
	a.Server = server.New(s.Host, handler)
	deps.Server = a.Server
	a.Server.OnPortChange(func(port int) {
		if err := lock.Publish(s.Host, port); err != nil {
			a.Log.Error("publish instance info", "err", err)
		}
	})

	// 6-9. Bind preferred port (fallback to OS-assigned) and serve.
	if err := a.Server.Start(s.PreferredPort, s.AutoSelectPort); err != nil {
		return nil, err
	}
	if a.Server.FellBack() {
		a.Log.Warn("preferred port busy, using OS-assigned port", "preferred", s.PreferredPort, "active", a.Server.Port())
	}

	a.ctx, a.cancel = context.WithCancel(context.Background())

	// 12. Restore persisted campaign state (reconcile interrupted sends).
	if n, err := a.Worker.Recover(a.ctx); err != nil {
		return nil, err
	} else if n > 0 {
		a.Log.Warn("marked interrupted messages as unknown (not resent)", "count", n)
	}

	// 10-11. Queue worker (license is validated per send via the Authorizer).
	if s.BackgroundProcessing {
		a.wg.Add(1)
		go func() { defer a.wg.Done(); a.Worker.Run(a.ctx) }()
	}
	// Scheduled campaigns start on time even with no dashboard open.
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.Campaigns.RunScheduler(a.ctx, 15*time.Second,
			func(err error) { a.Log.Error("starting scheduled campaigns", "err", err) }, a.Worker.Nudge)
	}()
	// Plan details + operator-managed WAHA settings, refreshed periodically.
	a.wg.Add(1)
	go func() { defer a.wg.Done(); a.License.Run(a.ctx, 10*time.Minute) }()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		retention.Loop(a.ctx, a.DB, func() int { return a.Settings.Get().RetentionDays })
	}()

	// 13. Health check.
	if err := waitHealthy(a.Server.URL(), 5*time.Second); err != nil {
		return nil, err
	}

	// 14. Browser.
	if s.OpenBrowserOnLaunch && !o.Autostart && !o.NoBrowser {
		a.OpenDashboard("/")
	}
	ok = true
	a.Log.Info("WASync started", "url", a.Server.URL(), "data", o.DataDir, "edition", a.authorizer().Edition())
	return a, nil
}

func waitHealthy(base string, timeout time.Duration) error {
	c := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := c.Get(base + "/api/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("local server did not become healthy at %s", base)
}

// OpenDashboard opens a signed-in browser tab at the given in-app path.
func (a *App) OpenDashboard(path string) {
	url := a.Guard.NewLaunchURL(a.Server.URL(), path)
	if err := a.opts.OpenBrowser(url); err != nil {
		a.Log.Error("open browser", "err", err)
	}
}

// sender builds a WAHA client from current settings + keychain.
func (a *App) sender() waha.Sender {
	s := a.Settings.Get()
	key, _ := credentials.Get(credentials.WAHAAPIKey)
	return waha.New(s.WAHABaseURL, s.WAHASession, key)
}

func (a *App) authorizer() license.Authorizer {
	s := a.Settings.Get()
	url := s.LicenseServer()
	if url == "" {
		return license.Community{}
	}
	tok, _ := credentials.Get(credentials.DeviceToken)
	return license.NewCloud(url, tok)
}

func (a *App) applySettings(old, next config.Settings) error {
	if old.StartOnLogin != next.StartOnLogin {
		if err := autostart.Set(next.StartOnLogin); err != nil {
			return err
		}
	}
	a.Worker.Nudge()
	return nil
}

// ActiveCampaigns is used by the tray to decide whether to confirm on exit.
func (a *App) ActiveCampaigns() int {
	n, _ := a.Campaigns.ActiveCount(context.Background())
	return n
}

// Exit stops the worker (state is already persisted after every transition),
// drains HTTP and releases the instance lock. Safe to call more than once.
func (a *App) Exit() {
	a.exitOnce.Do(func() {
		a.Log.Info("shutting down")
		if a.cancel != nil {
			a.cancel()
		}
		done := make(chan struct{})
		go func() { a.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(50 * time.Second): // an in-flight WAHA call has 45s
			a.Log.Warn("worker did not stop in time")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = a.Server.Shutdown(ctx)
		cancel()
		a.cleanup()
		close(a.Exited)
	})
}

func (a *App) cleanup() {
	if a.DB != nil {
		_, _ = a.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		_ = a.DB.Close()
	}
	if a.Lock != nil {
		a.Lock.Release()
	}
}

// LogFile opens the rotating-by-size log file in the data dir.
func LogFile(dataDir string) (*os.File, error) {
	p := filepath.Join(dataDir, "wasync.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 10<<20 {
		_ = os.Rename(p, p+".1")
	}
	return os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
