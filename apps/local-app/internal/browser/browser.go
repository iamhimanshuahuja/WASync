// Package browser opens URLs in the user's default browser without a console.
package browser

import (
	"os/exec"
	"runtime"
)

// Open is a variable so tests and headless mode can replace it.
var Open = func(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	hideWindow(cmd)
	return cmd.Start()
}
