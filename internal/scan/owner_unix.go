//go:build !windows

package scan

import (
	"os"
	"syscall"
)

// Owned reports whether the current user owns the file.
func Owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || int(st.Uid) == os.Getuid()
}
