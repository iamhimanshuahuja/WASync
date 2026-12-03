// Package tray shows the Windows system-tray / macOS menu-bar icon.
package tray

import "github.com/iamhimanshuahuja/wasync/apps/local-app/internal/queue"

// Controller is what the tray needs from the app.
type Controller interface {
	OpenDashboard(path string)
	PauseAll() error
	ResumeAll() error
	RestartServer() error
	CheckForUpdates()
	ServerAddress() string
	ActiveCampaigns() int
	Status() queue.Status
	Subscribe() (<-chan queue.Status, func())
	Exit()
}

// Label maps worker state to the status line shown in the menu.
func Label(s queue.State) string {
	switch s {
	case queue.StateProcessing:
		return "Processing campaign"
	case queue.StatePaused:
		return "Paused"
	case queue.StateWAHADown:
		return "WAHA disconnected"
	case queue.StateOffline:
		return "Internet disconnected"
	case queue.StateLicenseExp:
		return "License expired"
	case queue.StateQuota:
		return "Quota exhausted"
	case queue.StateNotActivated:
		return "Device not activated"
	case queue.StateError:
		return "Error"
	default:
		return "Running"
	}
}
