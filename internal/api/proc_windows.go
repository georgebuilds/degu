//go:build windows

package api

import (
	"os/exec"
	"syscall"
)

// configureSubprocess suppresses console window creation when spawning helper
// CLI binaries (such as ffmpeg) from a Windows GUI-subsystem desktop process.
func configureSubprocess(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
