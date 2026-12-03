package app

import (
	"context"
	"net"
	"strconv"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/queue"
)

// ReleasesURL is opened by "Check for Updates" until the cloud update
// endpoint (application_versions table) is wired in.
var ReleasesURL = "https://github.com/iamhimanshuahuja/WASync/releases"

func (a *App) PauseAll() error  { return a.Worker.SetPaused(context.Background(), true) }
func (a *App) ResumeAll() error { return a.Worker.SetPaused(context.Background(), false) }
func (a *App) RestartServer() error {
	s := a.Settings.Get()
	return a.Server.Restart(s.PreferredPort, s.AutoSelectPort)
}
func (a *App) CheckForUpdates() { _ = a.opts.OpenBrowser(ReleasesURL) }
func (a *App) ServerAddress() string {
	return net.JoinHostPort(a.Server.Host(), strconv.Itoa(a.Server.Port()))
}
func (a *App) Status() queue.Status                     { return a.Worker.Status() }
func (a *App) Subscribe() (<-chan queue.Status, func()) { return a.Worker.Subscribe() }
