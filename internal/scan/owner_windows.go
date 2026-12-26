package scan

import "os"

// Owned is always true on Windows, where system folders are excluded by path.
func Owned(os.FileInfo) bool { return true }
