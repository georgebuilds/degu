//go:build darwin

package main

import (
	"os"
	"os/exec"
)

// reportStartupError displays a native macOS alert when stderr is not attached
// to a terminal (e.g. launched from Finder) so fatal startup errors such as
// App Translocation or read-only media folders never fail silently.
func reportStartupError(title, msg string) {
	if fi, err := os.Stderr.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return
	}
	cmd := exec.Command(
		"/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "display alert (item 1 of argv) message (item 2 of argv) as critical",
		"-e", "end run",
		"--",
		title,
		msg,
	)
	_ = cmd.Run()
}
