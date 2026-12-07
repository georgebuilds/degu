//go:build windows

package api

import (
	"os"
	"syscall"
)

const (
	winFileAttributeHidden = 0x2
	winFileAttributeSystem = 0x4
)

func isHiddenOrSystem(d os.DirEntry) bool {
	info, err := d.Info()
	if err != nil {
		return false
	}
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attr == nil {
		return false
	}
	return attr.FileAttributes&(winFileAttributeHidden|winFileAttributeSystem) != 0
}
