// Package appdirs resolves the per-user directories WASync stores data in.
//
// Data never lives in the installation directory, so upgrades and
// uninstall/reinstall cycles keep the database, settings and activation.
//
//	Windows: %LOCALAPPDATA%\WASync
//	macOS:   ~/Library/Application Support/WASync
//	Linux:   $XDG_DATA_HOME/wasync (or ~/.local/share/wasync)
//
// WASYNC_DATA_DIR overrides the location (used by tests and portable mode).
package appdirs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const AppName = "WASync"

// DataDir returns (and creates) the application data directory.
func DataDir() (string, error) {
	dir, err := resolve()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func resolve() (string, error) {
	if d := os.Getenv("WASYNC_DATA_DIR"); d != "" {
		return d, nil
	}
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, AppName), nil
		}
		return "", errors.New("LOCALAPPDATA is not set")
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", AppName), nil
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, "wasync"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", "wasync"), nil
	}
}

// Sub returns a subdirectory of the data dir, creating it.
func Sub(name string) (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(base, name)
	return p, os.MkdirAll(p, 0o700)
}
