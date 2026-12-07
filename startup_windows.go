//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// reportStartupError displays a native Windows MessageBox when stderr is not
// attached to a console (GUI-subsystem launch) so fatal startup errors never
// vanish silently.
func reportStartupError(title, msg string) {
	if fi, err := os.Stderr.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return
	}
	tPtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	mPtr, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	const mbIconError = 0x00000010
	user32 := syscall.NewLazyDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	_, _, _ = msgBox.Call(
		0,
		uintptr(unsafe.Pointer(mPtr)),
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(mbIconError),
	)
}
