//go:build linux

package autostart

import (
	"os"
	"testing"
)

func TestEnableDisable(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	p, _ := desktopPath()
	if _, err := os.Stat(p); err != nil {
		t.Fatal("desktop entry not written")
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("desktop entry not removed")
	}
}
