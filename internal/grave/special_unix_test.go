//go:build !windows

package grave

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSpecialAndUnreadableFilesBlockBurial(t *testing.T) {
	s, _, dir := setup(t)
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plan(dir); err == nil {
		t.Error("planned a folder with a pipe in it")
	}
	os.Remove(pipe)
	if os.Getuid() == 0 {
		return
	}
	if err := os.Chmod(filepath.Join(dir, ".env"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plan(dir); err == nil {
		t.Error("planned a folder with an unreadable file")
	}
}
