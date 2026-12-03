// Package credentials stores secrets (WAHA API key, device token) in the OS
// credential store: Windows Credential Manager, macOS Keychain, or the Secret
// Service on Linux. Secrets are never written to settings.json or SQLite and
// are never returned to browser JavaScript.
package credentials

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const service = "WASync"

const (
	WAHAAPIKey  = "waha-api-key"
	DeviceToken = "device-token"
)

func Get(key string) (string, error) {
	v, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

func Set(key, value string) error {
	if value == "" {
		err := keyring.Delete(service, key)
		if errors.Is(err, keyring.ErrNotFound) {
			return nil
		}
		return err
	}
	return keyring.Set(service, key, value)
}

func IsSet(key string) bool {
	v, err := Get(key)
	return err == nil && v != ""
}

// UseMock swaps in an in-memory store (tests, headless CI).
func UseMock() { keyring.MockInit() }
