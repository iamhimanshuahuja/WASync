// Package config holds local server settings persisted as JSON in the data dir.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 18765
	FileName    = "settings.json"
)

// Settings mirrors packages/api-contracts/schemas/local-settings.schema.json.
type Settings struct {
	Host                 string `json:"host"`
	PreferredPort        int    `json:"preferredPort"`
	AutoSelectPort       bool   `json:"autoSelectPort"`
	OpenBrowserOnLaunch  bool   `json:"openBrowserOnLaunch"`
	BackgroundProcessing bool   `json:"backgroundProcessing"`
	StartOnLogin         bool   `json:"startOnLogin"`
	DesktopNotifications bool   `json:"desktopNotifications"`

	// WAHA connection (API key is NOT stored here; it lives in the OS keychain).
	WAHABaseURL string `json:"wahaBaseUrl"`
	WAHASession string `json:"wahaSession"`

	// Cloud control plane (licensing/quota). Empty = community (offline) mode.
	CloudURL string `json:"cloudUrl"`

	RetentionDays int `json:"retentionDays"`
}

// DefaultCloudURL is the license server baked into commercial builds:
//
//	go build -ldflags "-X github.com/iamhimanshuahuja/wasync/apps/local-app/internal/config.DefaultCloudURL=https://<project>.supabase.co/functions/v1"
//
// Empty (open-source builds) means the community edition unless the user
// enters a license server when activating.
var DefaultCloudURL = ""

func Defaults() Settings {
	return Settings{
		Host:                 DefaultHost,
		PreferredPort:        DefaultPort,
		AutoSelectPort:       true,
		OpenBrowserOnLaunch:  true,
		BackgroundProcessing: true,
		StartOnLogin:         false,
		DesktopNotifications: true,
		WAHABaseURL:          "http://127.0.0.1:3000",
		WAHASession:          "default",
		CloudURL:             DefaultCloudURL,
		RetentionDays:        30,
	}
}

// LicenseServer is the configured license server, falling back to the
// build-time default.
func (s Settings) LicenseServer() string {
	if s.CloudURL != "" {
		return s.CloudURL
	}
	return DefaultCloudURL
}

var ErrInvalidPort = errors.New("port must be between 1024 and 65535")

// ValidatePort rejects privileged and out-of-range ports so the app never
// needs administrator rights to bind.
func ValidatePort(p int) error {
	if p < 1024 || p > 65535 {
		return ErrInvalidPort
	}
	return nil
}

func (s Settings) Validate() error {
	if err := ValidatePort(s.PreferredPort); err != nil {
		return err
	}
	if s.Host != "127.0.0.1" && s.Host != "::1" && s.Host != "localhost" {
		// Non-loopback binding is deliberately not supported from the settings
		// file: exposing the dashboard to the network needs a real auth design.
		return fmt.Errorf("host %q is not a loopback address", s.Host)
	}
	if s.RetentionDays < 1 || s.RetentionDays > 365 {
		return errors.New("retentionDays must be between 1 and 365")
	}
	return nil
}

// Store loads and saves settings atomically.
type Store struct {
	mu   sync.RWMutex
	path string
	cur  Settings
}

func Open(dir string) (*Store, error) {
	st := &Store{path: filepath.Join(dir, FileName), cur: Defaults()}
	b, err := os.ReadFile(st.path)
	if errors.Is(err, os.ErrNotExist) {
		return st, st.save(st.cur)
	}
	if err != nil {
		return nil, err
	}
	s := Defaults() // unknown/missing keys keep defaults after upgrades
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("settings file is corrupt: %w", err)
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("settings file invalid: %w", err)
	}
	st.cur = s
	return st, nil
}

func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.cur
}

func (st *Store) Path() string { return st.path }

// Update validates and persists; on error nothing changes.
func (st *Store) Update(fn func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.cur
	fn(&next)
	if err := next.Validate(); err != nil {
		return st.cur, err
	}
	if err := st.save(next); err != nil {
		return st.cur, err
	}
	st.cur = next
	return next, nil
}

func (st *Store) save(s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}
