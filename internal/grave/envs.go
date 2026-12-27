package grave

import (
	"archive/tar"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

// Env is a conda environment inside a project. It can be left out of a grave,
// because the lists kept here are enough to install it again.
type Env struct {
	Path     string   `json:"path"`
	Conda    []string `json:"conda"` // name=version=build
	Channels []string `json:"channels,omitempty"`
	Pip      []string `json:"pip,omitempty"`   // name==version, or name @ link
	Local    []string `json:"local,omitempty"` // installed from somewhere on this computer
	Size     int64    `json:"size"`

	Strays    []string `json:"-"` // files no package put there
	StraySize int64    `json:"-"`
}

const maxDoc = 32 << 20

// envDoc is true for the files inside an environment that say what it holds.
func envDoc(name string) bool {
	base, dir := path.Base(name), path.Dir(name)
	return strings.HasSuffix(dir, "conda-meta") && strings.HasSuffix(base, ".json") ||
		strings.HasSuffix(dir, ".dist-info") && (base == "RECORD" || base == "INSTALLER" || base == "direct_url.json")
}

// describe works out what an environment holds. Paths are relative to it.
func describe(at string, sizes map[string]int64, docs map[string][]byte) *Env {
	e := &Env{Path: at}
	owned := map[string]bool{}
	channels := map[string]int{}
	for name, b := range docs {
		dir, base := path.Dir(name), path.Base(name)
		switch {
		case dir == "conda-meta":
			var p struct {
				Name, Version, Build, Channel, Subdir string
				Files                                 []string
			}
			if json.Unmarshal(b, &p) != nil || p.Name == "" {
				continue
			}
			e.Conda = append(e.Conda, p.Name+"="+p.Version+"="+p.Build)
			if p.Channel != "" {
				channels[strings.TrimSuffix(strings.TrimSuffix(p.Channel, "/"), "/"+p.Subdir)]++
			}
			for _, f := range p.Files {
				owned[path.Clean(filepath.ToSlash(f))] = true
			}
		case base == "RECORD":
			r := csv.NewReader(bytes.NewReader(b))
			r.FieldsPerRecord = -1
			for {
				row, err := r.Read()
				if err != nil {
					break
				}
				if len(row) > 0 && !path.IsAbs(row[0]) {
					owned[path.Join(path.Dir(dir), filepath.ToSlash(row[0]))] = true
				}
			}
			if strings.TrimSpace(string(docs[dir+"/INSTALLER"])) == "conda" {
				continue
			}
			pin := pinned(strings.TrimSuffix(path.Base(dir), ".dist-info"))
			if b := docs[dir+"/direct_url.json"]; b != nil {
				if link := linkIn(b); link != "" {
					name, _, _ := strings.Cut(pin, "==")
					e.Pip = append(e.Pip, name+" @ "+link)
					continue
				}
				e.Local = append(e.Local, pin)
			} else {
				e.Pip = append(e.Pip, pin)
			}
		}
	}
	for f, n := range sizes {
		e.Size += n
		if !owned[f] && path.Dir(f) != "conda-meta" && !strings.HasSuffix(f, ".pyc") {
			e.Strays = append(e.Strays, f)
			e.StraySize += n
		}
	}
	for c := range channels {
		e.Channels = append(e.Channels, c)
	}
	sort.Slice(e.Channels, func(i, j int) bool {
		a, b := e.Channels[i], e.Channels[j]
		return channels[a] > channels[b] || channels[a] == channels[b] && a < b
	})
	sort.Strings(e.Conda)
	sort.Strings(e.Pip)
	sort.Strings(e.Local)
	sort.Slice(e.Strays, func(i, j int) bool { // biggest first
		a, b := e.Strays[i], e.Strays[j]
		return sizes[a] > sizes[b] || sizes[a] == sizes[b] && a < b
	})
	return e
}

// replaceable is false if there is no package list, or a linked worktree inside.
// Some packages ship a .git file of their own, which means nothing.
func (e *Env) replaceable() bool {
	for _, f := range e.Strays {
		if path.Base(f) == ".git" {
			return false
		}
	}
	return len(e.Conda) > 0
}

// linkIn returns the web address a package was installed from. One that holds a
// password or token is left out, since the list ends up in the project folder.
func linkIn(direct []byte) string {
	var d struct {
		URL string `json:"url"`
		VCS struct {
			Name   string `json:"vcs"`
			Commit string `json:"commit_id"`
		} `json:"vcs_info"`
	}
	if json.Unmarshal(direct, &d) != nil {
		return ""
	}
	u, err := url.Parse(d.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" {
		return ""
	}
	if d.VCS.Name != "" {
		return d.VCS.Name + "+" + d.URL + "@" + d.VCS.Commit
	}
	return d.URL
}

// pinned turns "numpy-1.26.4" into "numpy==1.26.4".
func pinned(dist string) string {
	if i := strings.LastIndex(dist, "-"); i > 0 {
		return dist[:i] + "==" + dist[i+1:]
	}
	return dist
}

// FindEnvs looks for conda environments that a burial could leave out. One that
// holds a repository, or files the project's git tracks, is never offered.
func FindEnvs(dir string) []*Env {
	var out []*Env
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		if p == dir {
			return nil
		}
		if _, err := os.Stat(filepath.Join(p, "conda-meta", "history")); err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if tracked, _ := scan.Git(dir, "ls-files", "--", rel); tracked != "" {
			return filepath.SkipDir
		}
		sizes, docs, nested := map[string]int64{}, map[string][]byte{}, false
		walkErr := filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Name() == ".git" && d.IsDir() {
				nested = true
				return filepath.SkipAll
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			name, err := filepath.Rel(p, f)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			sizes[name] = info.Size()
			if envDoc(name) && info.Size() < maxDoc {
				docs[name], err = os.ReadFile(f)
			}
			return err
		})
		if e := describe(rel, sizes, docs); walkErr == nil && !nested && e.replaceable() {
			out = append(out, e)
		}
		return filepath.SkipDir
	})
	return out
}

// gather reads the archived files that want accepts, going through it once.
func (s *Store) gather(g *Grave, stage string, want func(e Entry) bool) (map[string][]byte, error) {
	docs, wanted := map[string][]byte{}, map[string]bool{}
	var size int64
	for _, e := range g.Entries {
		size += e.Size
		if e.Mode.IsRegular() && e.Size < maxDoc && want(e) {
			wanted[e.Path] = true
		}
	}
	if len(wanted) == 0 {
		return docs, nil
	}
	m := s.stage(stage, size)
	err := each(s.archive(g.ID), func(h *tar.Header, r io.Reader) error {
		if h.Typeflag != tar.TypeReg {
			return nil
		}
		if !wanted[h.Name] {
			_, err := io.Copy(io.Discard, m.reader(r))
			return err
		}
		b, err := io.ReadAll(m.reader(r))
		docs[h.Name] = b
		if err == nil && len(docs) == len(wanted) {
			return errFound // the rest can't matter
		}
		return err
	})
	if err == errFound {
		err = nil
	}
	return docs, err
}

// Envs finds the conda environments inside a grave.
func (s *Store) Envs(g *Grave) ([]*Env, error) {
	var roots []string
	for _, e := range g.Entries {
		if at, ok := strings.CutSuffix(e.Path, "/conda-meta/history"); ok && !strings.HasPrefix(e.Path, ".git/") {
			roots = append(roots, at)
		}
	}
	// Leave alone any that holds a repository.
	var keep []string
	for _, at := range roots {
		nested := false
		for _, e := range g.Entries {
			nested = nested || strings.HasPrefix(e.Path, at+"/") && path.Base(e.Path) == ".git" && e.Mode.IsDir()
		}
		if !nested {
			keep = append(keep, at)
		}
	}
	if len(keep) == 0 {
		return nil, nil
	}
	docs, err := s.gather(g, "Looking", func(e Entry) bool {
		if e.Path == ".git/index" {
			return true
		}
		for _, at := range keep {
			if name, ok := strings.CutPrefix(e.Path, at+"/"); ok && envDoc(name) {
				return true
			}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	var out []*Env
	for _, at := range keep {
		if bytes.Contains(docs[".git/index"], []byte(at+"/")) { // git tracks files in it
			continue
		}
		sizes, inside := map[string]int64{}, map[string][]byte{}
		for _, e := range g.Entries {
			if name, ok := strings.CutPrefix(e.Path, at+"/"); ok && e.Mode.IsRegular() {
				sizes[name] = e.Size
				if b, ok := docs[e.Path]; ok {
					inside[name] = b
				}
			}
		}
		if e := describe(at, sizes, inside); e.replaceable() {
			out = append(out, e)
		}
	}
	return out, nil
}

// recipesFor returns the files that help rebuild what a grave left out.
func recipesFor(g *Grave) map[string]string {
	out := map[string]string{}
	flat := func(p string) string { return strings.Trim(strings.ReplaceAll(p, "/", "-"), ".") }
	for _, e := range g.Envs {
		var b strings.Builder
		file := flat(e.Path) + ".yml"
		fmt.Fprintf(&b, "# From the project folder: conda env create -p %q -f graveyard-rebuild/%s\n", "./"+e.Path, file)
		if len(e.Channels) > 0 {
			b.WriteString("channels:\n")
			for _, c := range e.Channels {
				fmt.Fprintf(&b, "  - %q\n", c)
			}
		}
		b.WriteString("dependencies:\n")
		for _, p := range e.Conda {
			fmt.Fprintf(&b, "  - %q\n", p)
		}
		if len(e.Pip) > 0 {
			b.WriteString("  - pip:\n")
			for _, p := range e.Pip {
				fmt.Fprintf(&b, "      - %q\n", p)
			}
		}
		for _, p := range e.Local {
			fmt.Fprintf(&b, "# installed from this computer or a private link, so add it yourself: %q\n", p)
		}
		out[file] = b.String()
	}
	for venv, list := range g.Packages {
		var b strings.Builder
		file := flat(venv) + ".txt"
		fmt.Fprintf(&b, "# What %q held. Make a new one, then: pip install -r graveyard-rebuild/%s\n", venv, file)
		for _, p := range list {
			b.WriteString(pinned(p) + "\n")
		}
		out[file] = b.String()
	}
	return out
}
