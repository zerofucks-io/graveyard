// Package scan finds projects and decides which of them are dead. It only reads.
package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// DeadAfter is how long a project must be untouched to count as dead.
const DeadAfter = 182 * 24 * time.Hour

type Kind string

const (
	Yours      Kind = "yours"
	Stranger   Kind = "stranger"   // no commit by the current user
	Unverified Kind = "unverified" // no readable git history
)

type Project struct {
	Path, Name string
	Kind       Kind
	Born, Died time.Time
	Evidence   string // what Died is based on
	Stack      []string
	LastWords  string
	Cause      string
	LeftFor    string // the path of the project that replaced it
	Commits    int
	Dirty      bool
	Stashes    int
	NeededBy   []string // other projects that point into this one
	points     []string
	Linked     bool // a worktree or submodule checkout
	Dead       bool
	SizeOnDisk int64
	repo       repoInfo
}

type Skipped struct{ Path, Why string }

type Result struct {
	Projects []*Project
	Skipped  []Skipped
	Roots    []string
}

type Options struct {
	Roots    []string // empty means every local drive
	Now      time.Time
	Progress func(dir string)
	Avoid    []string // folders that hold graves
}

var manifests = []string{"package.json", "pyproject.toml", "requirements.txt", "setup.py", "Cargo.toml", "go.mod",
	"pom.xml", "build.gradle", "build.gradle.kts", "CMakeLists.txt", "Makefile", "composer.json", "Gemfile",
	"pubspec.yaml", "mix.exs", "Package.swift", "build.sbt", "deno.json", "stack.yaml", "build.zig",
	"project.clj", "shard.yml", "Project.toml", "DESCRIPTION", "dune-project", "foundry.toml", "project.godot"}

// weak manifests also turn up inside tools and SDKs, so on their own, without
// git, they don't make a project.
var weak = map[string]bool{"Makefile": true, "CMakeLists.txt": true, "DESCRIPTION": true, "setup.py": true}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type walker struct {
	home    string
	blocked map[string]string
	res     *Result
	found   []string
	seen    map[string]bool
	tick    func(string)
}

func (w *walker) skip(p, why string) {
	w.res.Skipped = append(w.res.Skipped, Skipped{p, why})
}

func list(dir string) (map[string]bool, []os.DirEntry) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name()] = true
	}
	return names, entries
}

// repoCount counts git repositories below dir, stopping at two.
func repoCount(dir, home string, depth int) int {
	_, entries := list(dir)
	n := 0
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !e.IsDir() || skipDir(p, e.Name(), home) != "" || depth > 3 {
			continue
		}
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			n++
		} else {
			n += repoCount(p, home, depth+1)
		}
		if n >= 2 {
			break
		}
	}
	return n
}

func (w *walker) walk(dir string, isRoot bool) {
	if w.seen[dir] {
		return
	}
	w.seen[dir] = true
	if w.tick != nil {
		w.tick(dir)
	}
	names, entries := list(dir)
	if names == nil {
		return
	}
	// Home and drive roots are never projects themselves.
	if !isRoot && dir != w.home {
		if why := installedByContent(dir, names); why != "" {
			w.skip(dir, why)
			return
		}
		if names[".git"] {
			w.found = append(w.found, dir)
			return
		}
		for _, m := range manifests {
			if names[m] && !weak[m] && repoCount(dir, w.home, 0) < 2 {
				w.found = append(w.found, dir)
				return
			}
		}
	}
	for _, e := range entries {
		if !e.IsDir() { // symlinks are not followed
			continue
		}
		p := filepath.Join(dir, e.Name())
		if why := w.blocked[p]; why != "" {
			if why != "mount point" {
				w.skip(p, why)
			}
		} else if why := skipDir(p, e.Name(), w.home); why != "" {
			if why != "hidden folder" && why != "dependencies" && why != "cache" {
				w.skip(p, why)
			}
		} else {
			w.walk(p, false)
		}
	}
}

// Files lists the project's own files: those git does not ignore, or, without
// git, everything outside the usual dependency and build folders.
func Files(dir string, isRepo bool) []string {
	if isRepo {
		out, err := Git(dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		if err == nil {
			var files []string
			for _, f := range strings.Split(out, "\x00") {
				if strings.HasSuffix(f, "/") { // a nested repository
					for _, n := range Files(filepath.Join(dir, f), false) {
						files = append(files, f+n)
					}
				} else if f != "" {
					files = append(files, f)
				}
			}
			return files
		}
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if p != dir && (strings.HasPrefix(n, ".") || skipNames[strings.ToLower(n)] != "" || n == "target" || n == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(dir, p); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files
}

func (w *walker) inspect(dir string, mine map[string]bool, now time.Time) *Project {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil
	}
	if !Owned(info) {
		w.skip(dir, "owned by another user")
		return nil
	}
	p := &Project{Path: dir, Name: filepath.Base(dir), Kind: Unverified}
	if g, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		p.Linked = !g.IsDir()
		p.repo = readRepo(dir)
	}
	r := p.repo
	if r.ok && r.commits > 0 {
		p.Kind = Stranger
		for a := range r.authors {
			if mine[a] {
				p.Kind = Yours
			}
		}
		p.Born, p.Died, p.Evidence = r.first, r.last, "last commit"
		p.LastWords, p.Commits = r.message, r.commits
	}
	p.Dirty, p.Stashes = r.dirty, r.stashes
	if r.stashed.After(p.Died) {
		p.Died, p.Evidence = r.stashed, "last stash"
	}

	files := Files(dir, r.ok)
	var oldest time.Time
	for _, f := range files {
		st, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		p.SizeOnDisk += st.Size()
		m := st.ModTime()
		if m.After(now.Add(24*time.Hour)) || m.Year() < 1990 { // broken clocks
			continue
		}
		if oldest.IsZero() || m.Before(oldest) {
			oldest = m
		}
		if m.After(p.Died) {
			p.Died, p.Evidence = m, "last file edit ("+f+")"
		}
	}
	if p.Born.IsZero() {
		p.Born = oldest
	}
	p.Stack = Stack(dir, files)
	p.points = pointsTo(dir, files)
	p.Dead = !p.Died.IsZero() && now.Sub(p.Died) > DeadAfter
	if p.Dead { // the whole folder, including history and dependencies
		p.SizeOnDisk = diskSize(dir)
	}
	return p
}

func diskSize(dir string) (n int64) {
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

var unfinished = regexp.MustCompile(`(?i)\b(wip|todo|tmp|temp|almost|work in progress)\b`)

// Unfinished is true if a commit message admits there is more to do.
func Unfinished(message string) bool { return unfinished.MatchString(message) }

func causes(all []*Project) {
	for _, p := range all {
		var next *Project
		for _, o := range all {
			gap := o.Born.Sub(p.Died)
			if o != p && o.Kind == Yours && gap > -48*time.Hour && gap < 7*24*time.Hour && o.Born.After(p.Born) &&
				(next == nil || o.Born.Before(next.Born)) {
				next = o
			}
		}
		if next != nil && p.Dead {
			p.LeftFor = next.Path
		}
		life := p.Died.Sub(p.Born)
		switch {
		case p.Dirty:
			p.Cause = "Interrupted mid-sentence"
		case next != nil:
			p.Cause = "Left for " + next.Name
		case p.Commits == 1:
			p.Cause = "Never got past hello"
		case p.repo.ok && !p.repo.remote:
			p.Cause = "Nobody ever knew"
		case p.repo.ok && p.Commits > 5 && life <= 72*time.Hour:
			p.Cause = "Burned out in a weekend"
		case unfinished.MatchString(p.LastWords):
			p.Cause = "Died a work in progress"
		case p.Commits >= 300:
			p.Cause = "Loved, then forgotten"
		case life > 2*365*24*time.Hour:
			p.Cause = "Old age"
		default:
			p.Cause = "Faded away quietly"
		}
	}
}

// Run scans and classifies. It writes nothing.
func Run(o Options) *Result {
	res := &Result{}
	home, _ := os.UserHomeDir()
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	drives, mounts := Drives()
	roots := o.Roots
	if len(roots) == 0 {
		roots = drives
		if runtime.GOOS == "windows" || len(roots) == 0 {
			roots = append(roots, home)
		}
	}
	w := &walker{home: home, res: res, seen: map[string]bool{}, blocked: map[string]string{}, tick: o.Progress}
	for d, why := range toolDirs(home) {
		w.blocked[d] = why
	}
	for _, m := range mounts {
		w.blocked[m] = "mount point" // eligible drives are walked as their own root
	}
	for _, g := range o.Avoid {
		w.blocked[filepath.Clean(g)] = "graveyard archives"
	}
	for _, r := range roots {
		r = filepath.Clean(r)
		res.Roots = append(res.Roots, r)
		for _, s := range systemDirs(r) {
			w.blocked[s] = "system folder"
		}
		w.walk(r, true)
	}

	owned := packaged(w.found)
	var repos, keep []string
	for _, d := range w.found {
		if owned[d] {
			w.skip(d, "installed by the package manager")
			continue
		}
		keep = append(keep, d)
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			repos = append(repos, d)
		}
	}
	mine := emails(repos)
	for _, d := range keep {
		if o.Progress != nil {
			o.Progress(d)
		}
		if p := w.inspect(d, mine, o.Now); p != nil {
			res.Projects = append(res.Projects, p)
		}
	}
	neighbours(res.Projects)
	causes(res.Projects)
	sort.Slice(res.Projects, func(i, j int) bool { return res.Projects[i].Died.Before(res.Projects[j].Died) })
	return res
}
