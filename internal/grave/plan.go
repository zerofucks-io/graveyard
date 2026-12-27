package grave

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

// recipes lists folders that may be left out, and the files that recreate them.
var recipes = map[string][]string{
	"node_modules": {"package.json"},
	".venv":        {"pyproject.toml", "requirements.txt"},
	"venv":         {"pyproject.toml", "requirements.txt"},
	"target":       {"Cargo.toml", "pom.xml"},
	".next":        {"package.json"},
	".gradle":      {"build.gradle", "build.gradle.kts"},
	"Pods":         {"Podfile"},
	".dart_tool":   {"pubspec.yaml"},
	".build":       {"Package.swift"},
	"_build":       {"mix.exs", "dune-project"},
	"deps":         {"mix.exs"},
	"vendor":       {"composer.lock", "Gemfile.lock"},
	".terraform":   {"main.tf"},
	"zig-cache":    {"build.zig"},
	".zig-cache":   {"build.zig"},
}

// Plan is what burying a folder would do.
type Plan struct {
	Path     string
	Entries  []Entry
	Left     []string // folders that can be rebuilt
	Bytes    int64    // to be archived
	Freed    int64    // total on disk
	Secrets  []string
	Recent   string // a file git ignores that changed lately
	RecentAt time.Time
	Packages map[string][]string
	Epitaph  *Epitaph // optional, kept with the grave
	Envs     []*Env   // conda environments to leave out
}

// rebuildable is true only if git ignores the folder, tracks nothing in it,
// it holds no repository of its own, and its recipe file exists.
func rebuildable(root, rel string) bool {
	dir := filepath.Join(root, rel)
	name := filepath.Base(dir)
	found := false
	for _, r := range recipes[name] {
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), r)); err == nil {
			found = true
		}
	}
	if !found {
		return false
	}
	if _, err := scan.Git(root, "check-ignore", "-q", "--", filepath.ToSlash(rel)+"/"); err != nil {
		return false
	}
	tracked, err := scan.Git(root, "ls-files", "--", filepath.ToSlash(rel))
	if err != nil || tracked != "" {
		return false
	}
	nested := false
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() == ".git" {
			nested = true
			return filepath.SkipAll
		}
		return nil
	})
	return !nested
}

// pythonPackages records what was installed in a virtualenv.
func pythonPackages(venv string) []string {
	var out []string
	for _, pat := range []string{"lib/python*/site-packages/*.dist-info", "Lib/site-packages/*.dist-info"} {
		m, _ := filepath.Glob(filepath.Join(venv, pat))
		for _, d := range m {
			out = append(out, strings.TrimSuffix(filepath.Base(d), ".dist-info"))
		}
	}
	return out
}

func hashFile(path string, m *meter) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, m.reader(f))
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// collect describes everything under root except the folders in skip.
func collect(root string, skip func(rel string) bool, m *meter) ([]Entry, error) {
	var entries []Entry
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("can't read %s: %w", p, err)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.IsDir() && rel != "." && skip(rel) {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !scan.Owned(info) {
			return fmt.Errorf("%s belongs to another user", p)
		}
		e := Entry{Path: filepath.ToSlash(rel), Mode: info.Mode(), Time: info.ModTime()}
		switch {
		case info.IsDir():
		case info.Mode()&os.ModeSymlink != 0:
			if e.Link, err = os.Readlink(p); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if e.Sum, e.Size, err = hashFile(p, m); err != nil {
				return fmt.Errorf("can't read %s: %w", p, err)
			}
		default:
			return fmt.Errorf("%s is a socket, pipe, device or junction", p)
		}
		entries = append(entries, e)
		return nil
	})
	if err == nil && !rootInfo.IsDir() {
		err = fmt.Errorf("%s is not a folder", root)
	}
	return entries, err
}

// protected rejects folders that must never be buried.
func (s *Store) protected(dir string) error {
	home, _ := os.UserHomeDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	switch {
	case filepath.Dir(dir) == dir:
		return fmt.Errorf("that is a whole drive")
	case home != "" && inside(home, dir):
		return fmt.Errorf("that is, or contains, your home folder")
	case inside(s.Dir, dir) || inside(dir, s.Dir) || inside(s.base, dir) || inside(dir, s.base):
		return fmt.Errorf("that overlaps the graveyard itself")
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || real != dir && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("not a real folder")
	}
	_, mounts := scan.Drives()
	for _, m := range mounts {
		if inside(m, real) {
			return fmt.Errorf("a drive is mounted at %s", m)
		}
	}
	if g, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		if !g.IsDir() {
			return fmt.Errorf("it is a linked worktree or submodule")
		}
		out, err := scan.Git(dir, "worktree", "list", "--porcelain")
		if err != nil {
			return fmt.Errorf("git can't read this repository")
		}
		if strings.Count("\n"+out, "\nworktree ") > 1 {
			return fmt.Errorf("it has linked worktrees elsewhere")
		}
	}
	return nil
}

// Plan reads the folder and works out what to keep, without the environments in
// leave. It changes nothing.
func (s *Store) Plan(dir string, leave ...*Env) (*Plan, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := s.protected(dir); err != nil {
		return nil, fmt.Errorf("refusing to bury %s: %w", dir, err)
	}
	p := &Plan{Path: dir, Packages: map[string][]string{}, Envs: leave}
	env := map[string]bool{}
	for _, e := range leave {
		env[e.Path] = true
	}
	_, gitErr := os.Lstat(filepath.Join(dir, ".git"))
	p.Entries, err = collect(dir, func(rel string) bool {
		if !env[filepath.ToSlash(rel)] && (gitErr != nil || recipes[filepath.Base(rel)] == nil || !rebuildable(dir, rel)) {
			return false
		}
		full := filepath.Join(dir, rel)
		p.Left = append(p.Left, filepath.ToSlash(rel))
		if pk := pythonPackages(full); len(pk) > 0 && !env[filepath.ToSlash(rel)] {
			p.Packages[filepath.ToSlash(rel)] = pk
		}
		filepath.WalkDir(full, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if i, err := d.Info(); err == nil {
					p.Freed += i.Size()
				}
			}
			return nil
		})
		return true
	}, s.stage("Reading", 0))
	if err != nil {
		return nil, fmt.Errorf("refusing to bury %s: %w", dir, err)
	}
	for _, e := range p.Entries {
		p.Bytes += e.Size
		base := filepath.Base(e.Path)
		if e.Mode.IsRegular() && !strings.HasPrefix(e.Path, ".git/") && e.Time.After(p.RecentAt) {
			p.Recent, p.RecentAt = e.Path, e.Time
		}
		if e.Mode.IsRegular() && (strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key")) {
			p.Secrets = append(p.Secrets, e.Path)
		}
	}
	p.Freed += p.Bytes
	return p, nil
}
