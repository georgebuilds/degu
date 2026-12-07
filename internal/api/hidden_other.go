//go:build !windows

package api

import "os"

func isHiddenOrSystem(_ os.DirEntry) bool {
	return false
}
