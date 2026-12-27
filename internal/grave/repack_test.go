package grave

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	f "github.com/zerofucks-io/graveyard/internal/fixture"
)

// conda builds a small but faithful environment.
func conda(t *testing.T, env string) {
	t.Helper()
	sp := "lib/python3.12/site-packages/"
	for name, body := range map[string]string{
		"conda-meta/history":                    "==> 2024 <==\n",
		"conda-meta/zlib-1.3-h1.json":           `{"name":"zlib","version":"1.3","build":"h1","channel":"https://conda.anaconda.org/conda-forge/linux-64","subdir":"linux-64","files":["lib/libz.so","` + sp + `pip-24.0.dist-info/RECORD","` + sp + `pip-24.0.dist-info/INSTALLER"]}`,
		"lib/libz.so":                           strings.Repeat("z", 5000),
		sp + "pip-24.0.dist-info/RECORD":        "pip/__init__.py,,\n",
		sp + "pip-24.0.dist-info/INSTALLER":     "conda\n",
		sp + "numpy-1.26.4.dist-info/RECORD":    "numpy/core.py,,\nnumpy/vendored/.git,,\n../../../bin/f2py,,\nnumpy-1.26.4.dist-info/RECORD,,\nnumpy-1.26.4.dist-info/INSTALLER,,\n",
		sp + "numpy-1.26.4.dist-info/INSTALLER": "pip\n",
		sp + "numpy/vendored/.git":              "gitdir: x",
		sp + "numpy/core.py":                    "x",
		sp + "numpy/core.pyc":                   "x",
		"bin/f2py":                              "x",
		"my-model.bin":                          "precious",
	} {
		f.Write(t, filepath.Join(env, filepath.FromSlash(name)), body)
	}
}

func checkEnv(t *testing.T, envs []*Env) {
	t.Helper()
	if len(envs) != 1 {
		t.Fatalf("found %d environments", len(envs))
	}
	e := envs[0]
	if e.Path != "env" || strings.Join(e.Conda, " ") != "zlib=1.3=h1" || strings.Join(e.Pip, " ") != "numpy==1.26.4" ||
		strings.Join(e.Channels, " ") != "https://conda.anaconda.org/conda-forge" || strings.Join(e.Strays, " ") != "my-model.bin" {
		t.Errorf("read as %+v", e)
	}
}

func TestCondaLeftOutAtBurial(t *testing.T) {
	s, _, dir := setup(t)
	conda(t, filepath.Join(dir, "env"))
	if plan, err := s.Plan(dir); err != nil || strings.Contains(strings.Join(plan.Left, " "), "env") {
		t.Fatalf("left out without being asked: %v %v", plan.Left, err)
	}
	envs := FindEnvs(dir)
	checkEnv(t, envs)
	plan, err := s.Plan(dir, envs...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Bury(plan, ""); err != nil {
		t.Fatal(err)
	}
	g := s.List()[0]
	for _, e := range g.Entries {
		if strings.HasPrefix(e.Path, "env/") {
			t.Fatalf("%s was archived", e.Path)
		}
	}
	if err := s.Raise(g); err != nil {
		t.Fatal(err)
	}
	list := read(t, filepath.Join(dir, RebuildDir, "env.yml"))
	for _, want := range []string{"zlib=1.3=h1", "numpy==1.26.4", "conda-forge", "- pip:"} {
		if !strings.Contains(list, want) {
			t.Errorf("missing %q in\n%s", want, list)
		}
	}
	f.Write(t, filepath.Join(dir, "env", "mine", ".git"), "gitdir: elsewhere")
	conda(t, filepath.Join(dir, "env"))
	if n := len(FindEnvs(dir)); n != 0 {
		t.Errorf("offered %d with a worktree inside", n)
	}
	os.RemoveAll(filepath.Join(dir, "env"))
	// Once git tracks something in it, it must not be offered.
	conda(t, filepath.Join(dir, "env"))
	f.Git(t, dir, f.Old, "add", "-f", "env/my-model.bin")
	if n := len(FindEnvs(dir)); n != 0 {
		t.Errorf("offered %d tracked environments", n)
	}
}

func TestRepack(t *testing.T) {
	s, _, dir := setup(t)
	conda(t, filepath.Join(dir, "env"))
	g := buryIt(t, s, dir, nil)
	envs, err := s.Envs(g)
	if err != nil {
		t.Fatal(err)
	}
	checkEnv(t, envs)

	// A crash once the new grave is ready leaves both; the next run tidies up.
	func() {
		crashHook = func() { panic("power cut") }
		defer func() { crashHook = func() {}; _ = recover() }()
		_, _ = s.Repack(g, envs)
	}()
	if n := len(s.List()); n != 2 {
		t.Fatalf("%d graves after the crash", n)
	}
	s = reopen(t)
	s.Recover()
	graves := s.List()
	if len(graves) != 1 || len(graves[0].Envs) != 1 || graves[0].Replaces != "" || !graves[0].Buried.Equal(g.Buried) {
		t.Fatalf("after recovery: %d graves", len(graves))
	}
	if len(s.Oddities()) != 0 || s.Check(graves[0]) != nil {
		t.Error("the repacked grave is not sound")
	}
	if err := s.Raise(graves[0]); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, ".env")) != "KEY=fake" || read(t, filepath.Join(dir, RebuildDir, "env.yml")) == "" {
		t.Error("something is missing")
	}
	if _, err := os.Stat(filepath.Join(dir, "env")); err == nil {
		t.Error("the environment is still there")
	}
}

func TestRepackRefusesDamage(t *testing.T) {
	s, _, dir := setup(t)
	conda(t, filepath.Join(dir, "env"))
	g := buryIt(t, s, dir, nil)
	envs, _ := s.Envs(g)
	for i := range g.Entries {
		if g.Entries[i].Path == ".env" {
			g.Entries[i].Sum = strings.Repeat("0", 64)
		}
	}
	if _, err := s.Repack(g, envs); err == nil {
		t.Error("repacked a damaged grave")
	}
	if left := s.List(); len(left) != 1 || left[0].ID != g.ID || len(s.files(".partial")) != 0 {
		t.Error("the old grave was touched")
	}
}

func TestCheckFindsTrouble(t *testing.T) {
	s, _, dir := setup(t)
	g := buryIt(t, s, dir, nil)
	if err := s.Check(g); err != nil {
		t.Error(err)
	}
	b, _ := os.ReadFile(s.archive(g.ID))
	b[len(b)/2] ^= 0xff
	if err := os.WriteFile(s.archive(g.ID), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Check(g) == nil {
		t.Error("missed a flipped bit")
	}
	f.Write(t, filepath.Join(s.Dir, "lost.tar.gz"), "x")
	f.Write(t, filepath.Join(s.Dir, "bad.json"), "{")
	if n := len(s.Oddities()); n != 2 {
		t.Errorf("%d oddities", n)
	}
}

func reopen(t *testing.T) *Store {
	t.Helper()
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMove(t *testing.T) {
	s, home, dir := setup(t)
	g := buryIt(t, s, dir, nil)
	if err := s.Spare("/x"); err != nil {
		t.Fatal(err)
	}
	usual := s.Dir
	busy := filepath.Join(home, "busy")
	f.Write(t, filepath.Join(busy, "thesis.doc"), "x")
	for _, bad := range []string{busy, usual, filepath.Join(usual, "in"), home} {
		if s.Move(bad) == nil {
			t.Errorf("moved to %s", bad)
		}
	}
	to := filepath.Join(home, "big drive", "graves [1]")
	func() { // cut short after the switch
		crashHook = func() { panic("power cut") }
		defer func() { crashHook = func() {}; _ = recover() }()
		_ = s.Move(to)
	}()
	s = reopen(t)
	if s.Dir != to || len(s.List()) != 1 || !s.Spared()["/x"] {
		t.Fatalf("now at %s with %d graves", s.Dir, len(s.List()))
	}
	s.Recover()
	if left, _, _ := belongs(usual); len(left) != 0 {
		t.Errorf("left behind %v", left)
	}
	if err := s.protected(filepath.Dir(to)); err == nil {
		t.Error("would bury the graveyard")
	}

	// A missing drive must be an error, not an empty graveyard.
	if err := os.Rename(to, to+"-unplugged"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(); err == nil {
		t.Error("opened an empty graveyard instead")
	}
	if err := os.Rename(to+"-unplugged", to); err != nil {
		t.Fatal(err)
	}

	s = reopen(t)
	stale := reopen(t)
	if err := s.Move(usual); err != nil {
		t.Fatal(err)
	}
	if err := stale.Check(g); err == nil {
		t.Error("another graveyard went on using the old place")
	}
	s = reopen(t)
	if s.Dir != usual {
		t.Errorf("back at %s", s.Dir)
	}
	if err := s.Raise(s.List()[0]); err != nil {
		t.Error(err)
	}
}

func TestLinkIn(t *testing.T) {
	for in, want := range map[string]string{
		`{"url":"https://x.test/a.whl","archive_info":{}}`:                          "https://x.test/a.whl",
		`{"url":"https://x.test/r.git","vcs_info":{"vcs":"git","commit_id":"abc"}}`: "git+https://x.test/r.git@abc",
		`{"url":"https://user:secret@x.test/a.whl"}`:                                "",
		`{"url":"https://x.test/a.whl?token=secret"}`:                               "",
		`{"url":"file:///home/me/lib","dir_info":{"editable":true}}`:                "",
	} {
		if got := linkIn([]byte(in)); got != want {
			t.Errorf("%s gave %q", in, got)
		}
	}
}
