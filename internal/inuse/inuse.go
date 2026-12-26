// Package inuse finds reasons why an old folder is still needed.
package inuse

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Ref is a path that something on this machine depends on.
type Ref struct{ Path, Why string }

// Snapshot is everything known about what is in use right now.
type Snapshot struct {
	Refs   []Ref
	texts  []text
	Failed []string // checks that could not run; burial is refused if any
	Warned []string
}

type text struct{ source, body string }

// Take collects processes, startup entries, links and shell settings.
func Take() *Snapshot {
	s := &Snapshot{}
	home, _ := os.UserHomeDir()
	processes(s)
	startup(s, home)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		s.ref(p, "it is on your PATH")
	}
	for _, f := range []string{".bashrc", ".bash_profile", ".profile", ".bash_aliases", ".zshrc", ".zprofile",
		".zshenv", ".config/fish/config.fish", "Documents/PowerShell/Microsoft.PowerShell_profile.ps1",
		"Documents/WindowsPowerShell/Microsoft.PowerShell_profile.ps1"} {
		s.file(filepath.Join(home, f), "your shell setup "+f+" mentions it")
	}
	for _, d := range []string{".local/bin", "bin", "Desktop", ".npm-global/lib/node_modules", ".local/lib/node_modules"} {
		s.links(filepath.Join(home, d))
	}
	s.links("/usr/local/bin")
	s.links("/usr/local/lib/node_modules")
	// Editable Python installs record the source folder in these files.
	for _, g := range []string{".local/lib/python*/site-packages", "*/lib/python*/site-packages",
		".*/lib/python*/site-packages", "*/envs/*/lib/python*/site-packages"} {
		for _, pat := range []string{"*.pth", "*.dist-info/direct_url.json"} {
			m, _ := filepath.Glob(filepath.Join(home, g, pat))
			for _, f := range m {
				s.file(f, "a Python environment installed it in editable mode")
			}
		}
	}
	docker(s)
	return s
}

func (s *Snapshot) ref(path, why string) {
	if filepath.IsAbs(path) {
		s.Refs = append(s.Refs, Ref{filepath.Clean(path), why})
	}
}

func (s *Snapshot) file(path, why string) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		s.Failed = append(s.Failed, "could not read "+path)
		return
	}
	s.texts = append(s.texts, text{why, string(b)})
}

// files reads every file matching the pattern.
func (s *Snapshot) files(pattern, why string) {
	m, _ := filepath.Glob(pattern)
	for _, f := range m {
		s.file(f, why+" "+filepath.Base(f)+" mentions it")
	}
}

func (s *Snapshot) links(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), "@") {
			s.links(p)
		} else if e.Type()&os.ModeSymlink != 0 {
			if target, err := filepath.EvalSymlinks(p); err == nil {
				s.ref(target, "the link "+p+" points into it")
			}
		}
	}
}

func docker(s *Snapshot) {
	if _, err := exec.LookPath("docker"); err != nil {
		return
	}
	ids, err := exec.Command("docker", "ps", "-aq").Output()
	if err != nil {
		s.Warned = append(s.Warned, "Docker is installed but not reachable, so container mounts were not checked")
		return
	}
	if len(strings.Fields(string(ids))) == 0 {
		return
	}
	args := append([]string{"inspect", "--format", "{{range .Mounts}}{{println .Source}}{{end}}"}, strings.Fields(string(ids))...)
	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		s.Failed = append(s.Failed, "could not inspect Docker containers")
		return
	}
	for _, p := range strings.Split(string(out), "\n") {
		s.ref(strings.TrimSpace(p), "a Docker container mounts it")
	}
}

func fold(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(filepath.ToSlash(p))
	}
	return p
}

// mentions reports whether body refers to dir or something inside it.
func mentions(body, dir string) bool {
	for {
		i := strings.Index(body, dir)
		if i < 0 {
			return false
		}
		body = body[i+len(dir):]
		if body == "" || strings.IndexByte("/\"' \t\r\n:;,)]}=", body[0]) >= 0 {
			return true
		}
	}
}

// Uses lists why dir is in use. An empty result means nothing was found.
func (s *Snapshot) Uses(dir string) []string {
	forms := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		forms = append(forms, real)
	}
	seen := map[string]bool{}
	var why []string
	add := func(w string) {
		if !seen[w] {
			seen[w] = true
			why = append(why, w)
		}
	}
	home, _ := os.UserHomeDir()
	for _, form := range forms {
		d := fold(form)
		for _, r := range s.Refs {
			p := fold(r.Path)
			if p == d || strings.HasPrefix(p, strings.TrimSuffix(d, "/")+"/") {
				add(r.Why)
			}
		}
		variants := []string{d}
		if rel, err := filepath.Rel(home, form); err == nil && !strings.HasPrefix(rel, "..") {
			rel = fold(filepath.ToSlash(rel))
			for _, prefix := range []string{"~/", "$HOME/", "${HOME}/", "%h/", "%userprofile%/"} {
				variants = append(variants, fold(prefix)+rel)
			}
		}
		for _, t := range s.texts {
			body := fold(t.body)
			for _, v := range variants {
				if mentions(body, v) {
					add(t.source)
				}
			}
		}
	}
	return why
}
