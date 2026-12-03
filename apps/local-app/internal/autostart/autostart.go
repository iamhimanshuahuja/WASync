// Package autostart registers WASync to launch at OS login (per user, no
// admin rights). The login launch passes --autostart so the browser is not
// opened; the app sits in the tray and resumes the queue.
package autostart

import "os"

const AppID = "com.wasync.app"

func exePath() (string, error) { return os.Executable() }

// Set enables or disables start-on-login.
func Set(enabled bool) error {
	if enabled {
		return enable()
	}
	return disable()
}
