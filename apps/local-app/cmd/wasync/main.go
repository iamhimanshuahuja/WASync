// Command wasync is the WASync desktop launcher, local server and queue worker
// in one binary. Double-clicking it starts everything and opens the browser;
// a second launch just opens the running instance's dashboard.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/app"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/appdirs"
	"github.com/iamhimanshuahuja/wasync/apps/local-app/internal/tray"
)

// Set via -ldflags "-X main.version=..."
var version = "0.1.0-dev"

func main() {
	autostartFlag := flag.Bool("autostart", false, "launched at OS login; do not open the browser")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	headless := flag.Bool("headless", false, "run without tray icon (servers, CI)")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	dataDir, err := appdirs.DataDir()
	if err != nil {
		fatal(err)
	}
	logf, err := app.LogFile(dataDir)
	if err != nil {
		fatal(err)
	}
	defer logf.Close()
	// GUI builds on Windows have no console; stderr writes are harmless.
	logger := slog.New(slog.NewTextHandler(io.MultiWriter(logf, os.Stderr), nil))
	slog.SetDefault(logger)

	a, err := app.Start(app.Options{DataDir: dataDir, Version: version,
		Autostart: *autostartFlag, NoBrowser: *noBrowser, Logger: logger})
	if errors.Is(err, app.ErrActivatedExisting) {
		logger.Info("another instance is running; opened its dashboard")
		return
	}
	if err != nil {
		logger.Error("startup failed", "err", err)
		fatal(err)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sig:
			a.Exit()
		case <-a.Exited:
		}
		tray.Quit()
	}()

	if *headless || !tray.Available {
		<-a.Exited
		return
	}
	go func() { <-a.Exited; tray.Quit() }()
	tray.Run(a) // blocks on the main thread (required on macOS)
	a.Exit()
	<-a.Exited
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "WASync:", err)
	os.Exit(1)
}
