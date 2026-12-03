//go:build !notray

package tray

import (
	_ "embed"
	"runtime"

	"fyne.io/systray"
)

//go:embed icon.png
var iconPNG []byte

//go:embed icon.ico
var iconICO []byte

const Available = true

// Run blocks on the OS UI loop; call it from the main goroutine.
func Run(c Controller) {
	systray.Run(func() { onReady(c) }, func() {})
}

// Quit ends the UI loop (after the app has shut down).
func Quit() { systray.Quit() }

func onReady(c Controller) {
	if runtime.GOOS == "windows" {
		systray.SetIcon(iconICO)
	} else {
		systray.SetTemplateIcon(iconPNG, iconPNG)
	}
	systray.SetTooltip("WASync")

	title := systray.AddMenuItem("WASync", "")
	title.Disable()
	status := systray.AddMenuItem("Running", "")
	status.Disable()
	addr := systray.AddMenuItem("Local server: "+c.ServerAddress(), "")
	addr.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("Open Dashboard", "")
	queueItem := systray.AddMenuItem("View Queue Status", "")
	pause := systray.AddMenuItem("Pause All Campaigns", "")
	resume := systray.AddMenuItem("Resume Campaigns", "")
	systray.AddSeparator()
	settings := systray.AddMenuItem("Server Settings", "")
	restart := systray.AddMenuItem("Restart Local Server", "")
	updates := systray.AddMenuItem("Check for Updates", "")
	about := systray.AddMenuItem("About", "")
	systray.AddSeparator()
	exit := systray.AddMenuItem("Exit Application", "")

	ch, _ := c.Subscribe()
	render := func() {
		st := c.Status()
		status.SetTitle(Label(st.State))
		addr.SetTitle("Local server: " + c.ServerAddress())
	}
	render()

	go func() {
		for {
			select {
			case <-ch:
				render()
			case <-open.ClickedCh:
				c.OpenDashboard("/")
			case <-queueItem.ClickedCh:
				c.OpenDashboard("/queue")
			case <-pause.ClickedCh:
				_ = c.PauseAll()
				render()
			case <-resume.ClickedCh:
				_ = c.ResumeAll()
				render()
			case <-settings.ClickedCh:
				c.OpenDashboard("/settings")
			case <-restart.ClickedCh:
				_ = c.RestartServer()
				render()
			case <-updates.ClickedCh:
				c.CheckForUpdates()
			case <-about.ClickedCh:
				c.OpenDashboard("/about")
			case <-exit.ClickedCh:
				// Native dialogs differ per OS; when campaigns are running the
				// confirmation is shown in the dashboard instead.
				if c.ActiveCampaigns() > 0 {
					c.OpenDashboard("/exit")
					continue
				}
				c.Exit()
				return
			}
		}
	}()
}
