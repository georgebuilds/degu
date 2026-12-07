//go:build !windows

package api

import "os/exec"

func configureSubprocess(_ *exec.Cmd) {}
