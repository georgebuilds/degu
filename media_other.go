//go:build !windows

package main

func startDesktopMediaServer(_ string) (string, func()) {
	return "", func() {}
}
