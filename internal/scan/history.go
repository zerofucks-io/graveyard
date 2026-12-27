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

var promise = regexp.MustCompile(`\b(TODO|FIXME|HACK|XXX)\b`)

// Promises counts the TODOs left in the project's source.
func Promises(p *Project) (n int) {
	for _, f := range Files(p.Path, p.repo.ok) {
		if languages[strings.ToLower(filepath.Ext(f))] == "" {
			continue
		}
		b, err := readSmall(filepath.Join(p.Path, filepath.FromSlash(f)))
		if err == nil && !bytes.Contains(b, []byte{0}) {
			n += len(promise.FindAll(b, -1))
		}
	}
	return n
}
