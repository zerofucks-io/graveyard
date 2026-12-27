package grave

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	f "github.com/zerofucks-io/graveyard/internal/fixture"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

func buryIt(t *testing.T, s *Store, dir string, e *Epitaph) *Grave {
	t.Helper()
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	plan.Epitaph = e
	if _, err := s.Bury(plan, "test"); err != nil {
		t.Fatal(err)
	}
	return s.List()[0] // as read back from disk
}

func TestEpitaphs(t *testing.T) {
	s, home, dir := setup(t)
	g := buryIt(t, s, dir, &Epitaph{Kind: scan.Yours, LastWords: "bye", Commits: 7})
	if e := s.Read(g); e.LastWords != "bye" || e.Commits != 7 {
		t.Errorf("kept %+v", e)
	}

	// A grave from before epitaphs is read from git's log inside the archive.
	old := filepath.Join(home, "code", "old")
	f.Repo(t, old, f.Me, "first", f.Old)
	f.Git(t, old, f.Old.AddDate(0, 1, 0), "-c", "user.email="+f.Me, "commit", "-q", "--allow-empty", "-m", "fix: the end")
	e := s.Read(buryIt(t, s, old, nil))
	if e.Kind != scan.Yours || e.LastWords != "fix: the end" || e.Commits != 2 || strings.Join(e.Stack, "") != "Go" ||
		e.Born.Unix() != f.Old.Unix() || e.Died.Unix() != f.Old.AddDate(0, 1, 0).Unix() {
		t.Errorf("worked out %+v", e)
	}

	// Only cloned, never committed to.
	src, clone := filepath.Join(home, "src"), filepath.Join(home, "code", "clone")
	f.Repo(t, src, "x@y.test", "theirs", f.Old)
	f.Git(t, home, f.Old, "clone", "-q", src, clone)
	if e := s.Read(buryIt(t, s, clone, nil)); e.Kind != scan.Stranger {
		t.Errorf("a clone is %s", e.Kind)
	}

	plain := filepath.Join(home, "code", "plain")
	f.Write(t, filepath.Join(plain, "a.py"), "x")
	f.Age(t, plain, f.Old)
	if e := s.Read(buryIt(t, s, plain, nil)); e.Kind != scan.Unverified || e.Died.Unix() != f.Old.Unix() {
		t.Errorf("without git %+v", e)
	}
}

func TestExhume(t *testing.T) {
	s, home, dir := setup(t)
	f.Write(t, filepath.Join(dir, "src", "deep", "a.txt"), "a")
	f.Write(t, filepath.Join(dir, "src-other"), "no")
	g := buryIt(t, s, dir, nil)
	into := filepath.Join(home, "out")
	if err := os.Mkdir(into, 0o755); err != nil {
		t.Fatal(err)
	}
	if to, err := s.Exhume(g, ".env", into); err != nil || read(t, to) != "KEY=fake" {
		t.Errorf("file: %q %v", to, err)
	}
	if to, err := s.Exhume(g, "src/", into); err != nil || read(t, filepath.Join(to, "deep", "a.txt")) != "a" {
		t.Errorf("folder: %q %v", to, err)
	}
	if to, err := s.Exhume(g, "src/deep/a.txt", into); err != nil || to != filepath.Join(into, "a.txt") {
		t.Errorf("nested file: %q %v", to, err)
	}
	f.Write(t, filepath.Join(into, "main.go"), "mine")
	for _, bad := range []string{"main.go", "nope", ".", "../x", "/etc", "node_modules/dep"} {
		if to, err := s.Exhume(g, bad, into); err == nil {
			t.Errorf("exhumed %q to %s", bad, to)
		}
	}
	if read(t, filepath.Join(into, "main.go")) != "mine" {
		t.Error("overwrote a file")
	}
	if left, _ := os.ReadDir(into); len(left) != 4 {
		t.Errorf("leftovers in %v", left)
	}
	if err := s.Raise(g); err != nil {
		t.Errorf("the grave was disturbed: %v", err)
	}
}

func TestExhumeRefusesDamage(t *testing.T) {
	s, home, dir := setup(t)
	g := buryIt(t, s, dir, nil)
	for i := range g.Entries {
		if g.Entries[i].Path == ".env" {
			g.Entries[i].Sum = strings.Repeat("0", 64)
		}
	}
	if _, err := s.Exhume(g, ".env", home); err == nil {
		t.Error("handed out a file that doesn't match")
	}
	if _, err := os.Lstat(filepath.Join(home, ".env")); err == nil {
		t.Error("left the bad file behind")
	}
}
