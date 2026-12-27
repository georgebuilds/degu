//go:build !windows && !linux

package main

func startDesktopMediaServer(_ string) (string, func()) {
	return "", func() {}
}
