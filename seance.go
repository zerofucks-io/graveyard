package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

// remains is what a project left to pick it up from.
type remains struct {
	project *scan.Project
	history []scan.Commit // oldest first
	files   []string      // everything in it
	docs    map[string][]byte
	changed []string // uncommitted
	touched []string // the files edited last
	missing []string // left out of the grave
	buried  *grave.Grave
}

var manifestNames = map[string]bool{"package.json": true, "Makefile": true, "pyproject.toml": true}

func telling(name string) bool { return manifestNames[name] || scan.Source(name) }

func latest(times map[string]time.Time, n int) []string {
	var names []string
	for f := range times {
		names = append(names, f)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := times[names[i]], times[names[j]]
		return a.After(b) || a.Equal(b) && names[i] < names[j]
	})
	return names[:min(n, len(names))]
}

func fromFolder(p *scan.Project) remains {
	r := remains{project: p, history: scan.History(p.Path), files: scan.Files(p.Path, p.HasGit()), changed: scan.Uncommitted(p)}
	r.docs = scan.Docs(p, r.files, telling)
	times := map[string]time.Time{}
	for _, f := range r.files {
		if st, err := os.Lstat(filepath.Join(p.Path, filepath.FromSlash(f))); err == nil && scan.Source(f) {
			times[f] = st.ModTime()
		}
	}
	r.touched = latest(times, 3)
	return r
}

func fromGrave(s *grave.Store, g *grave.Grave) (remains, error) {
	r := remains{project: remembered(s, g), missing: g.Left, buried: g}
	times := map[string]time.Time{}
	for _, e := range g.Entries {
		if e.Mode.IsRegular() && !strings.HasPrefix(e.Path, ".git/") {
			r.files = append(r.files, e.Path)
			if scan.Source(e.Path) {
				times[e.Path] = e.Time
			}
		}
	}
	r.touched = latest(times, 3)
	err := withBar(s, func() (err error) { r.docs, r.history, err = s.Peek(g, telling); return })
	return r, err
}

var target = regexp.MustCompile(`(?m)^([A-Za-z][\w-]*)\s*:([^=]|$)`)

// howToRun guesses the commands from the build files. It runs none of them.
func howToRun(files []string, docs map[string][]byte) (out []string) {
	has := map[string]bool{}
	for _, f := range files {
		has[f] = true
	}
	add := func(cmds ...string) { out = append(out, cmds...) }
	if has["package.json"] {
		tool := "npm"
		for _, l := range []struct{ lock, tool string }{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}} {
			if has[l.lock] {
				tool = l.tool
			}
		}
		add(tool + " install")
		var pkg struct{ Scripts map[string]string }
		_ = json.Unmarshal(docs["package.json"], &pkg)
		for _, group := range [][]string{{"dev", "start", "serve"}, {"test"}} {
			for _, name := range group {
				if pkg.Scripts[name] != "" {
					add(tool + " run " + name)
					break
				}
			}
		}
	}
	if has["go.mod"] {
		if has["main.go"] {
			add("go run .")
		}
		add("go test ./...")
	}
	if has["Cargo.toml"] {
		add("cargo run", "cargo test")
	}
	if has["pyproject.toml"] || has["requirements.txt"] || has["setup.py"] {
		add("python -m venv .venv, then activate it")
		if has["requirements.txt"] {
			add("pip install -r requirements.txt")
		} else {
			add("pip install -e .")
		}
	}
	switch {
	case has["manage.py"]:
		add("python manage.py runserver")
	case has["main.py"]:
		add("python main.py")
	case has["app.py"]:
		add("python app.py")
	}
	for _, m := range []struct{ file, cmd string }{{"docker-compose.yml", "docker compose up"}, {"compose.yaml", "docker compose up"},
		{"compose.yml", "docker compose up"}, {"docker-compose.yaml", "docker compose up"}, {"Gemfile", "bundle install"},
		{"composer.json", "composer install"}, {"mix.exs", "mix deps.get"}, {"pubspec.yaml", "flutter pub get, or dart pub get"},
		{"Package.swift", "swift run"}, {"pom.xml", "mvn verify"}, {"build.zig", "zig build"}} {
		if has[m.file] {
			add(m.cmd)
		}
	}
	if has["Makefile"] {
		var names []string
		for _, m := range target.FindAllSubmatch(docs["Makefile"], -1) {
			if n := string(m[1]); len(names) < 5 {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			add("make, with a target such as " + strings.Join(names, ", "))
		}
	}
	return out
}

// seance tells how to pick a project up again.
func seance(r remains) []string {
	var out []string
	block := func(name string, lines []string) {
		for i, l := range lines {
			if i > 0 {
				name = ""
			}
			out = append(out, label(name, clean(l)))
		}
	}
	some := func(all []string, n int) []string {
		if len(all) > n {
			return append(append([]string{}, all[:n]...), fmt.Sprintf("and %d more", len(all)-n))
		}
		return all
	}
	promises := scan.Promises(r.docs)
	last := ""
	if n := len(r.history); n > 0 {
		last = r.history[n-1].Subject
	}

	var advice string
	switch {
	case len(r.changed) > 0:
		advice = "Finish the change you were in the middle of. It was never committed."
	case r.project.Stashes > 0:
		advice = "Look at the stash first: git stash show -p"
	case scan.Unfinished(last):
		advice = "Start where the last commit stops. It says it isn't done."
	case len(promises) > 0:
		advice = fmt.Sprintf("Keep one promise: %s, line %d.", promises[0].File, promises[0].Line)
	default:
		advice = "Run it once, and see whether you still want it."
	}
	if r.buried != nil {
		out = append(out, label("Bring it back", "graveyard raise "+r.buried.ID))
	}
	block("Start here", []string{advice})
	block("Unfinished", some(r.changed, 6))
	var said []string
	for i := len(r.history) - 1; i >= max(0, len(r.history)-5); i-- {
		said = append(said, r.history[i].When.Local().Format("2 Jan 2006")+"  "+r.history[i].Subject)
	}
	block("It last said", said)
	block("Last touched", r.touched)
	var owed []string
	for _, p := range promises {
		t := []rune(p.Text)
		if len(t) > 70 {
			t = append(t[:69], '…')
		}
		owed = append(owed, fmt.Sprintf("%s:%d  %s", p.File, p.Line, string(t)))
	}
	block("Promises", some(owed, 5))
	block("Rebuild", r.missing)
	block("Try", howToRun(r.files, r.docs))
	for _, f := range r.files {
		if b := strings.ToLower(path.Base(f)); f == path.Base(f) && strings.HasPrefix(b, "readme") {
			block("Read", []string{f})
			break
		}
	}
	return out
}

func seanceCmd(s *grave.Store, what string) error {
	var r remains
	if st, err := os.Stat(what); err == nil && st.IsDir() {
		p, err := examine(s, what)
		if err != nil {
			return err
		}
		r = fromFolder(p)
	} else {
		g, err := s.Find(what)
		if err != nil {
			return err
		}
		if r, err = fromGrave(s, g); err != nil {
			return err
		}
	}
	fmt.Printf("\n  %s  %s\n\n", bold(clean(r.project.Name)), grey(dates(r.project)))
	for _, l := range seance(r) {
		fmt.Println("  " + l)
	}
	return nil
}
