//go:build linux

package server

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// OpenBrowser opens url in the user's default browser on Linux.
//
// Refuses to invoke xdg-open when neither DISPLAY nor WAYLAND_DISPLAY is set
// (headless/SSH sessions), and starts xdg-open in its own session (Setsid) so
// pressing Ctrl-C on the CLI does not terminate the launched browser.
func OpenBrowser(url string) error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("no graphical display (DISPLAY and WAYLAND_DISPLAY are unset)")
	}
	cmd := exec.Command("xdg-open", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
