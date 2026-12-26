package grave

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	f "github.com/zerofucks-io/graveyard/internal/fixture"
)

func setup(t *testing.T) (*Store, string, string) {
	home := f.Home(t)
	t.Setenv("GRAVEYARD_HOME", filepath.Join(home, ".graveyard"))
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "code", "app")
	f.Write(t, filepath.Join(dir, ".gitignore"), "node_modules/\n.env\ndata/\n")
	f.Write(t, filepath.Join(dir, "package.json"), "{}")
	f.Repo(t, dir, f.Me, "work", f.Old)
	f.Write(t, filepath.Join(dir, "node_modules", "dep", "index.js"), "dep")
	f.Write(t, filepath.Join(dir, ".env"), "KEY=fake")
	f.Write(t, filepath.Join(dir, "data", "users.db"), "rows")
	f.Write(t, filepath.Join(dir, "main.go"), "package main // uncommitted\n")
	return s, home, dir
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

func TestBuryThenRaise(t *testing.T) {
	s, home, dir := setup(t)
	outside := filepath.Join(home, "precious")
	f.Write(t, filepath.Join(outside, "keep"), "keep me")
	links := runtime.GOOS != "windows"
	if links {
		if err := os.Symlink(outside, filepath.Join(dir, "shortcut")); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "main.go"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Left, ",") != "node_modules" {
		t.Fatalf("left out %v", plan.Left)
	}
	stages := map[string]int64{}
	s.Progress = func(stage string, done, total int64) {
		if done < stages[stage] || total > 0 && done > total {
			t.Errorf("%s went to %d of %d", stage, done, total)
		}
		stages[stage] = done
	}
	g, err := s.Bury(plan, "test")
	for _, stage := range []string{"Archiving", "Verifying", "Rechecking"} {
		if stages[stage] != plan.Bytes {
			t.Errorf("%s stopped at %d of %d", stage, stages[stage], plan.Bytes)
		}
	}
	clear(stages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("folder still there")
	}
	if read(t, filepath.Join(outside, "keep")) != "keep me" {
		t.Fatal("deleting followed a link out of the folder")
	}

	f.Write(t, filepath.Join(dir, "new"), "x")
	if err := s.Raise(g); err == nil {
		t.Fatal("raise overwrote an existing folder")
	}
	os.RemoveAll(dir)
	if err := s.Raise(g); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{".env": "KEY=fake", "data/users.db": "rows", "main.go": "package main // uncommitted\n"} {
		if got := read(t, filepath.Join(dir, file)); got != want {
			t.Errorf("%s = %q", file, got)
		}
	}
	f.Git(t, dir, f.Old, "fsck")
	if links {
		if target, err := os.Readlink(filepath.Join(dir, "shortcut")); err != nil || target != outside {
			t.Errorf("link: %q %v", target, err)
		}
		if st, _ := os.Stat(filepath.Join(dir, "main.go")); st.Mode().Perm() != 0o750 {
			t.Errorf("mode %v", st.Mode())
		}
	}
	if len(s.List()) != 0 {
		t.Error("grave record left behind")
	}
}

func TestChangeDuringBurialKeepsEverything(t *testing.T) {
	s, _, dir := setup(t)
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	testHook = func() { f.Write(t, filepath.Join(dir, "late.txt"), "written after archiving") }
	defer func() { testHook = func() {} }()
	if _, err := s.Bury(plan, ""); err == nil {
		t.Fatal("buried a folder that changed")
	}
	if read(t, filepath.Join(dir, "late.txt")) == "" || read(t, filepath.Join(dir, ".env")) == "" {
		t.Fatal("files lost")
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "app-*")); len(left) != 0 {
		t.Errorf("leftovers %v", left)
	}
}

func TestRecipeAndTrackingRules(t *testing.T) {
	s, _, dir := setup(t)
	// Ignored but not on the list, and on the list but without a recipe: both kept.
	f.Write(t, filepath.Join(dir, "sub", "target", "out"), "x")
	f.Write(t, filepath.Join(dir, ".gitignore"), "node_modules/\ntarget/\ndata/\n")
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Left, ",") != "node_modules" {
		t.Fatalf("left out %v", plan.Left)
	}
	f.Git(t, dir, f.Old, "add", "-f", "node_modules/dep/index.js")
	if plan, err = s.Plan(dir); err != nil || len(plan.Left) != 0 {
		t.Fatalf("a tracked dependency folder was left out: %v %v", plan.Left, err)
	}
}

func TestRefusals(t *testing.T) {
	s, home, dir := setup(t)
	for _, p := range []string{home, filepath.Dir(home), s.Dir} {
		if _, err := s.Plan(p); err == nil {
			t.Errorf("would bury %s", p)
		}
	}
	f.Git(t, dir, f.Old, "worktree", "add", "-q", filepath.Join(home, "wt"))
	for _, p := range []string{dir, filepath.Join(home, "wt")} {
		if _, err := s.Plan(p); err == nil {
			t.Errorf("would bury a repository with worktrees: %s", p)
		}
	}
}

func TestDamagedOrHostileArchive(t *testing.T) {
	s, home, dir := setup(t)
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.Bury(plan, "")
	if err != nil {
		t.Fatal(err)
	}
	evil, err := os.Create(s.archive(g.ID))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(evil)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "../escaped", Typeflag: tar.TypeReg, Mode: 0o644})
	tw.Close()
	gz.Close()
	evil.Close()
	if err := s.Raise(g); err == nil {
		t.Fatal("raised a tampered archive")
	}
	for _, p := range []string{dir, filepath.Join(home, "code", "escaped")} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s was created", p)
		}
	}
}

// A panic at each point stands in for a crash or power cut.
func TestCrashRecovery(t *testing.T) {
	crash := func(s *Store, p *Plan) {
		defer func() { _ = recover() }()
		_, _ = s.Bury(p, "")
	}
	reset := func() { testHook, crashHook = func() {}, func() {} }
	for name, arm := range map[string]func(dir string){
		"before the move": func(string) { testHook = func() { panic("cut") } },
		"after the move":  func(string) { crashHook = func() { panic("cut") } },
		"halfway through deleting": func(dir string) {
			crashHook = func() { os.Remove(filepath.Join(dir+doomed, "main.go")); panic("cut") }
		},
		"after deleting": func(dir string) {
			crashHook = func() { _ = remove(dir + doomed); panic("cut") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, dir := setup(t)
			defer reset()
			plan, err := s.Plan(dir)
			if err != nil {
				t.Fatal(err)
			}
			arm(dir)
			crash(s, plan)
			reset()
			if notes := s.Recover(); len(notes) != 1 {
				t.Errorf("notes: %v", notes)
			}
			if left := s.List(); len(left) == 1 { // finished: bring it back
				if err := s.Raise(left[0]); err != nil {
					t.Fatal(err)
				}
			}
			if read(t, filepath.Join(dir, ".env")) != "KEY=fake" || read(t, filepath.Join(dir, "main.go")) != "package main // uncommitted\n" {
				t.Error("work was lost")
			}
			if _, err := os.Lstat(dir + doomed); err == nil {
				t.Error("leftover folder")
			}
		})
	}
}

func TestRecoveryNeverDeletesNewWork(t *testing.T) {
	s, _, dir := setup(t)
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	crashHook = func() { f.Write(t, filepath.Join(dir+doomed, "new.txt"), "new"); panic("cut") }
	func() {
		defer func() { _ = recover() }()
		_, _ = s.Bury(plan, "")
	}()
	crashHook = func() {}
	s.Recover()
	if read(t, filepath.Join(dir+doomed, "new.txt")) != "new" || len(s.List()) != 1 {
		t.Error("recovery threw something away")
	}
}

func TestSecondGraveyardStaysOutOfTheWay(t *testing.T) {
	s, _, dir := setup(t)
	plan, err := s.Plan(dir)
	if err != nil {
		t.Fatal(err)
	}
	other := &Store{Dir: s.Dir}
	ran := false
	testHook = func() { // the record says "deleting", as after a crash
		ran = true
		if notes := other.Recover(); len(notes) != 0 {
			t.Errorf("recovered a burial that was still running: %v", notes)
		}
		if _, err := other.Bury(plan, ""); err == nil {
			t.Error("two burials ran at once")
		}
	}
	defer func() { testHook = func() {} }()
	g, err := s.Bury(plan, "")
	if err != nil || !ran {
		t.Fatal(ran, err)
	}
	if err := s.Raise(g); err != nil {
		t.Fatal(err)
	}
}
