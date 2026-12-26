package inuse_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	f "github.com/zerofucks-io/graveyard/internal/fixture"
	"github.com/zerofucks-io/graveyard/internal/inuse"
)

func TestWhatKeepsAFolderAlive(t *testing.T) {
	home := f.Home(t)
	dir := func(n string) string {
		p := filepath.Join(home, n)
		f.Write(t, filepath.Join(p, "file"), "x")
		return p
	}
	running, shell, path, idle := dir("running"), dir("shell"), dir("onpath"), dir("idle")
	dir("idle-v2")
	f.Write(t, filepath.Join(home, ".bashrc"), "source "+filepath.ToSlash(shell)+"/env.sh\nalias x='cd ~/idle-v2'\n")
	t.Setenv("PATH", path+string(os.PathListSeparator)+os.Getenv("PATH"))

	args := []string{"sleep", "30"}
	if runtime.GOOS == "windows" {
		args = []string{"ping", "-n", "30", "127.0.0.1"}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = running
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(500 * time.Millisecond)

	s := inuse.Take()
	for _, d := range []string{running, shell, path} {
		if len(s.Uses(d)) == 0 {
			t.Errorf("%s is in use but was not noticed", filepath.Base(d))
		}
	}
	if why := s.Uses(idle); len(why) != 0 {
		t.Errorf("idle reported in use: %v", why) // "idle-v2" must not match "idle"
	}
}
