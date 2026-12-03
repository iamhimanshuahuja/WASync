//go:build notray

package tray

const Available = false

// Run blocks until the app exits (headless build: no tray).
func Run(c Controller) { <-make(chan struct{}) }

func Quit() {}
