package scan

import (
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Commit is one moment in a project's life.
type Commit struct {
	When    time.Time
	Subject string
}

// History returns every commit on every branch, oldest first.
func History(dir string) []Commit {
	out, _ := Git(dir, "log", "--exclude=refs/stash", "--all", "--format=%ct%x09%s")
	var all []Commit
	for _, line := range strings.Split(out, "\n") {
		stamp, subject, ok := strings.Cut(line, "\t")
		if sec, err := strconv.ParseInt(stamp, 10, 64); ok && err == nil {
			all = append(all, Commit{time.Unix(sec, 0), subject})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].When.Before(all[j].When) })
	return all
}

// Unpushed counts commits that no remote branch has. It is 0 without a remote.
func Unpushed(dir string) int {
	if rem, _ := Git(dir, "remote"); strings.TrimSpace(rem) == "" {
		return 0
	}
	out, _ := Git(dir, "rev-list", "--count", "--branches", "--not", "--remotes")
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n
}

// HasGit is true if the project has a readable git history.
func (p *Project) HasGit() bool { return p.repo.ok }

// Uncommitted lists changed files. It is empty if they can't be read safely.
func Uncommitted(p *Project) (out []string) {
	if !p.repo.ok || p.repo.unknown {
		return nil
	}
	st, _ := Git(p.Path, "status", "--porcelain", "-z", "--no-renames", "--ignore-submodules=all")
	for _, line := range strings.Split(st, "\x00") {
		if len(line) > 3 {
			out = append(out, line[3:])
		}
	}
	return out
}

// Source is true for a file of code, outside installed packages and hidden folders.
func Source(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	for _, d := range parts[:len(parts)-1] {
		if skipNames[d] != "" || strings.HasPrefix(d, ".") || d == "target" || d == "vendor" || d == "conda-meta" {
			return false
		}
	}
	return languages[strings.ToLower(filepath.Ext(name))] != ""
}

// Docs reads those of the project's files that want accepts.
func Docs(p *Project, files []string, want func(name string) bool) map[string][]byte {
	docs := map[string][]byte{}
	for _, f := range files {
		if want(f) {
			if b, err := readSmall(filepath.Join(p.Path, filepath.FromSlash(f))); err == nil {
				docs[f] = b
			}
		}
	}
	return docs
}

var promise = regexp.MustCompile(`\b(TODO|FIXME|HACK|XXX)\b.*`)

// Promise is a TODO somebody meant to keep.
type Promise struct {
	File string
	Line int
	Text string
}

// Promises finds the TODOs in source files.
func Promises(docs map[string][]byte) (out []Promise) {
	for f, b := range docs {
		if !Source(f) || bytes.Contains(b, []byte{0}) {
			continue
		}
		for i, line := range bytes.Split(b, []byte("\n")) {
			if m := promise.Find(line); m != nil {
				out = append(out, Promise{f, i + 1, strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(m)), "*/"))})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].File < out[j].File || out[i].File == out[j].File && out[i].Line < out[j].Line
	})
	return out
}
