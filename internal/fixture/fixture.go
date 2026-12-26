// Package fixture builds fake homes and projects for tests.
package fixture

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const Me = "me@example.test"

var Old = time.Now().AddDate(-2, 0, 0)

// Home points HOME and git at an empty folder and returns it.
func Home(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, ".gitconfig")
	Write(t, cfg, "[user]\n\temail = "+Me+"\n\tname = Me\n[init]\n\tdefaultBranch = main\n[core]\n\tautocrlf = false\n")
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return dir
}

func Write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func Git(t *testing.T, dir string, when time.Time, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	stamp := when.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Age sets the date of every file under dir.
func Age(t *testing.T, dir string, when time.Time) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			_ = os.Chtimes(p, when, when)
		}
		return nil
	})
}

// Repo makes a project with one commit, dated when.
func Repo(t *testing.T, dir, email, message string, when time.Time) {
	t.Helper()
	Write(t, filepath.Join(dir, "main.go"), "package main\n")
	Write(t, filepath.Join(dir, "go.mod"), "module x\n")
	Git(t, dir, when, "init", "-q")
	Git(t, dir, when, "add", "-A")
	Git(t, dir, when, "-c", "user.email="+email, "commit", "-qm", message)
	Age(t, dir, when)
}
