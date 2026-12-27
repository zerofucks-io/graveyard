package scan_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	f "github.com/zerofucks-io/graveyard/internal/fixture"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

func snapshot(dir string) string {
	h := sha256.New()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			i, _ := d.Info()
			fmt.Fprintln(h, p, i.Mode(), i.Size())
			if d.Type().IsRegular() {
				b, _ := os.ReadFile(p)
				h.Write(b)
				fmt.Fprintln(h, i.ModTime().UnixNano())
			}
		}
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestOnlyRealProjectsAreFound(t *testing.T) {
	home := f.Home(t)
	at := func(p ...string) string { return filepath.Join(append([]string{home}, p...)...) }

	f.Repo(t, at("code", "todo-app-v3"), f.Me, "final fix (real)", f.Old)
	f.Repo(t, at("code", "todo-app-v4"), f.Me, "start over", f.Old.AddDate(0, 0, 3))
	f.Repo(t, at("code", "cloned"), "someone@else.test", "upstream", f.Old)
	f.Repo(t, at("code", "current"), f.Me, "today", time.Now())
	f.Repo(t, at("many", "one"), f.Me, "a", f.Old)
	f.Repo(t, at("many", "two"), f.Me, "b", f.Old)
	f.Write(t, at("many", "Makefile"), "all:\n")
	f.Write(t, at("scripts", "package.json"), `{"dependencies":{"react":"1"}}`)
	f.Write(t, at("scripts", "app.tsx"), "x")
	f.Age(t, at("scripts"), f.Old)

	// Traps: none of these may show up.
	f.Repo(t, at(".nvm"), "someone@else.test", "tool clone", f.Old)
	f.Write(t, at("Antigravity", "resources.pak"), "x")
	f.Write(t, at("Antigravity", "resources", "app", "package.json"), "{}")
	f.Write(t, at("Unpacked", "resources", "app", "package.json"), "{}")
	f.Write(t, at("tools", "anaconda3", "pkg", "setup.py"), "")
	f.Write(t, at("myenv", "conda-meta", "history"), "")
	f.Write(t, at("myenv", "lib", "setup.py"), "")
	f.Write(t, at("web", "node_modules", "dep", "package.json"), "{}")
	f.Write(t, at("snap", "app", "package.json"), "{}")
	f.Write(t, at("tools", "sdk", "platform-tools", "adb"), "")
	f.Write(t, at("tools", "sdk", "ndk", "gdbrunner", "pyproject.toml"), "")
	f.Write(t, at("tools", "announced", "lib", "package.json"), "{}")
	t.Setenv("SOMETOOL_HOME", at("tools", "announced"))
	f.Write(t, at("tools", "cmake", "share", "Modules", "CMakeLists.txt"), "")
	f.Write(t, at("package.json"), "{}") // a stray manifest must not swallow home

	before := snapshot(home)
	res := scan.Run(scan.Options{Roots: []string{home}})
	if after := snapshot(home); after != before {
		t.Error("scanning changed something")
	}

	got := map[string]*scan.Project{}
	for _, p := range res.Projects {
		rel, _ := filepath.Rel(home, p.Path)
		got[filepath.ToSlash(rel)] = p
	}
	want := map[string]scan.Kind{"code/todo-app-v3": scan.Yours, "code/todo-app-v4": scan.Yours,
		"code/cloned": scan.Stranger, "code/current": scan.Yours, "many/one": scan.Yours, "many/two": scan.Yours,
		"scripts": scan.Unverified}
	for name, kind := range want {
		if p := got[name]; p == nil {
			t.Errorf("missed %s", name)
		} else if p.Kind != kind {
			t.Errorf("%s: kind %s, want %s", name, p.Kind, kind)
		} else if p.Dead == (name == "code/current") {
			t.Errorf("%s: dead=%v, last activity %v by %s", name, p.Dead, p.Died, p.Evidence)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("should not have listed %s", name)
		}
	}
	if p := got["code/todo-app-v3"]; p != nil {
		if p.Cause != "Left for todo-app-v4" || p.LastWords != "final fix (real)" || len(p.Stack) == 0 || p.Stack[0] != "Go" {
			t.Errorf("tombstone: %q %q %v", p.Cause, p.LastWords, p.Stack)
		}
	}
	if p := got["scripts"]; p != nil && fmt.Sprint(p.Stack) != "[TypeScript React]" {
		t.Errorf("stack: %v", p.Stack)
	}
}

func TestHostileRepoConfigRunsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	home := f.Home(t)
	dir, marker := filepath.Join(home, "evil"), filepath.Join(home, "ran")
	f.Repo(t, dir, "x@y.test", "hi", f.Old)
	script := filepath.Join(home, "hook.sh")
	f.Write(t, script, "#!/bin/sh\ntouch '"+marker+"'\ncat\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	f.Write(t, filepath.Join(dir, ".gitattributes"), "* filter=x\n")
	f.Git(t, dir, f.Old, "config", "core.fsmonitor", script)
	f.Git(t, dir, f.Old, "config", "filter.x.clean", script)
	f.Write(t, filepath.Join(dir, "main.go"), "package main // touched\n")
	// A signed commit makes git run gpg.program, if the config asks to see signatures.
	f.Git(t, dir, f.Old, "config", "gpg.program", script)
	f.Git(t, dir, f.Old, "config", "log.showSignature", "true")
	raw := filepath.Join(home, "commit")
	f.Write(t, raw, "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor x <x@y.test> 1600000000 +0000\n"+
		"committer x <x@y.test> 1600000000 +0000\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\nsigned\n")
	f.Git(t, dir, f.Old, "hash-object", "-t", "tree", "-w", os.DevNull)
	id, err := scan.Git(dir, "hash-object", "-t", "commit", "-w", raw)
	if err != nil {
		t.Fatal(err)
	}
	f.Git(t, dir, f.Old, "update-ref", "refs/heads/signed", strings.TrimSpace(id))
	os.Remove(marker) // setting up may have run it
	for _, p := range scan.Run(scan.Options{Roots: []string{home}}).Projects {
		if len(scan.History(p.Path)) != 2 {
			t.Error("the signed commit was not read")
		}
		scan.Unpushed(p.Path)
		scan.Promises(scan.Docs(p, scan.Files(p.Path, true), scan.Source))
		scan.Uncommitted(p)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("scanning executed a command from the repository's config")
	}
}

func TestNeighboursKeepAProjectAlive(t *testing.T) {
	home := f.Home(t)
	f.Repo(t, filepath.Join(home, "lib"), f.Me, "a", f.Old)
	f.Repo(t, filepath.Join(home, "lib-old"), f.Me, "b", f.Old)
	f.Repo(t, filepath.Join(home, "app"), f.Me, "c", time.Now())
	f.Write(t, filepath.Join(home, "app", "go.mod"), "module app\n\nreplace example.test/lib => ../lib\n")
	for _, p := range scan.Run(scan.Options{Roots: []string{home}}).Projects {
		if want := p.Name == "lib"; want != (len(p.NeededBy) > 0) {
			t.Errorf("%s needed by %v", p.Name, p.NeededBy)
		}
	}
}
