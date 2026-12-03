package license

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/credentials"
)

// CacheFile holds the last license details seen from the server, so the
// dashboard can show the plan while offline. It never contains secrets.
const CacheFile = "license.json"

// State is what the dashboard shows about licensing.
type State struct {
	Edition       string `json:"edition"` // community | cloud
	CloudURL      string `json:"cloudUrl"`
	Activated     bool   `json:"activated"` // a device token is stored
	Revoked       bool   `json:"revoked"`   // the server no longer accepts the token
	WorkspaceName string `json:"workspaceName,omitempty"`
	DeviceName    string `json:"deviceName,omitempty"`
	License       *Plan  `json:"license"`
	WAHAManaged   bool   `json:"wahaManaged"` // WAHA settings come from the operator
	CheckedAt     int64  `json:"checkedAt"`   // unix ms of the last successful check
	SyncError     string `json:"syncError,omitempty"`
}

// NeedsActivation is true when this build/settings require a license and the
// computer has no working one. The dashboard then asks for a license key.
func (s State) NeedsActivation() bool {
	return s.Edition == "cloud" && (!s.Activated || s.Revoked)
}

type cache struct {
	WorkspaceName string `json:"workspaceName"`
	DeviceName    string `json:"deviceName"`
	License       *Plan  `json:"license"`
	WAHAManaged   bool   `json:"wahaManaged"`
	Revoked       bool   `json:"revoked"`
	CheckedAt     int64  `json:"checkedAt"`
}

// Manager activates this computer, keeps plan details current and applies the
// operator-managed WAHA connection (settings.json + keychain).
type Manager struct {
	settings *config.Store
	path     string
	version  string

	mu      sync.Mutex
	c       cache
	syncErr string
}

func NewManager(dataDir string, settings *config.Store, version string) *Manager {
	m := &Manager{settings: settings, path: filepath.Join(dataDir, CacheFile), version: version}
	if b, err := os.ReadFile(m.path); err == nil {
		_ = json.Unmarshal(b, &m.c)
	}
	return m
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked()
}

func (m *Manager) stateLocked() State {
	url := m.settings.Get().LicenseServer()
	ed := "community"
	if url != "" {
		ed = "cloud"
	}
	return State{
		Edition: ed, CloudURL: url, Activated: credentials.IsSet(credentials.DeviceToken),
		Revoked: m.c.Revoked, WorkspaceName: m.c.WorkspaceName, DeviceName: m.c.DeviceName,
		License: m.c.License, WAHAManaged: m.c.WAHAManaged, CheckedAt: m.c.CheckedAt, SyncError: m.syncErr,
	}
}

func (m *Manager) WAHAManaged() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.c.WAHAManaged
}

// Activate exchanges a license key for a device token and applies the
// returned plan and WAHA connection.
func (m *Manager) Activate(ctx context.Context, cloudURL, key, deviceName string) (State, error) {
	if cloudURL == "" {
		cloudURL = m.settings.Get().LicenseServer()
	}
	base, err := ValidateCloudURL(cloudURL)
	if err != nil {
		return m.State(), err
	}
	act, err := Activate(ctx, base, key, deviceName, m.version)
	if err != nil {
		return m.State(), err
	}
	if err := credentials.Set(credentials.DeviceToken, act.DeviceToken); err != nil {
		return m.State(), errors.New("could not store the device token in the OS credential store: " + err.Error())
	}
	if _, err := m.settings.Update(func(s *config.Settings) { s.CloudURL = base }); err != nil {
		return m.State(), err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.applyLocked(act.Config); err != nil {
		return m.stateLocked(), err
	}
	return m.stateLocked(), nil
}

// Deactivate forgets the device token and cached plan. WAHA settings stay as
// they are but become editable again.
func (m *Manager) Deactivate() (State, error) {
	if err := credentials.Set(credentials.DeviceToken, ""); err != nil {
		return m.State(), err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.c = cache{}
	m.syncErr = ""
	_ = os.Remove(m.path)
	return m.stateLocked(), nil
}

// Sync refreshes plan details and WAHA settings from the license server.
// A revoked device is recorded (the dashboard asks for a new key); an
// unreachable server keeps the last known state.
func (m *Manager) Sync(ctx context.Context) (State, error) {
	base := m.settings.Get().LicenseServer()
	tok, _ := credentials.Get(credentials.DeviceToken)
	if base == "" || tok == "" {
		return m.State(), nil
	}
	cfg, err := FetchConfig(ctx, base, tok, m.version)
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case errors.Is(err, ErrNotActive):
		m.c.Revoked = true
		m.c.WAHAManaged = false
		m.syncErr = ""
		m.saveLocked()
		return m.stateLocked(), nil
	case err != nil:
		m.syncErr = err.Error()
		return m.stateLocked(), err
	}
	if err := m.applyLocked(cfg); err != nil {
		return m.stateLocked(), err
	}
	return m.stateLocked(), nil
}

// Run syncs now and then every interval until ctx ends.
func (m *Manager) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, _ = m.Sync(sctx)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) applyLocked(cfg DeviceConfig) error {
	m.c = cache{WorkspaceName: cfg.WorkspaceName, DeviceName: cfg.DeviceName, License: cfg.License,
		CheckedAt: time.Now().UnixMilli()}
	m.syncErr = ""
	if w := cfg.WAHA; w != nil {
		session := w.Session
		if session == "" {
			session = "default"
		}
		if _, err := m.settings.Update(func(s *config.Settings) { s.WAHABaseURL, s.WAHASession = w.BaseURL, session }); err != nil {
			return err
		}
		if err := credentials.Set(credentials.WAHAAPIKey, w.APIKey); err != nil {
			return errors.New("could not store the WAHA API key in the OS credential store: " + err.Error())
		}
		m.c.WAHAManaged = true
	}
	m.saveLocked()
	return nil
}

func (m *Manager) saveLocked() {
	b, _ := json.MarshalIndent(m.c, "", "  ")
	tmp := m.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, m.path)
	}
}
