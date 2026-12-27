package scan

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Git runs git in dir without letting the repository's own configuration
// execute anything: no fsmonitor, no hooks, no index refresh, no signature
// checks, and no fetching of missing objects.
func Git(dir string, args ...string) (string, error) {
	base := []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=",
		"-c", "log.showSignature=false", "-C", dir}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.String(), err
}

type repoInfo struct {
	ok          bool
	first, last time.Time
	commits     int
	authors     map[string]bool
	message     string
	dirty       bool
	unknown     bool // state could not be read safely
	remote      bool
	stashes     int
	stashed     time.Time
}

func readRepo(dir string) repoInfo {
	r := repoInfo{authors: map[string]bool{}}
	if _, err := Git(dir, "rev-parse", "--git-dir"); err != nil {
		return r
	}
	r.ok = true
	log, _ := Git(dir, "log", "--exclude=refs/stash", "--all", "--format=%ct%x09%ae%x09%s")
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		sec, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil {
			continue
		}
		t := time.Unix(sec, 0)
		r.commits++
		r.authors[strings.ToLower(f[1])] = true
		if r.first.IsZero() || t.Before(r.first) {
			r.first = t
		}
		if t.After(r.last) {
			r.last, r.message = t, f[2]
		}
	}
	// A repo-local content filter would run during `status`, so don't run it.
	cfg, _ := Git(dir, "config", "--includes", "--show-scope", "--get-regexp", `^filter\..*\.(clean|process)$`)
	for _, line := range strings.Split(cfg, "\n") {
		if strings.HasPrefix(line, "local") || strings.HasPrefix(line, "worktree") {
			r.unknown = true
		}
	}
	if !r.unknown {
		st, err := Git(dir, "status", "--porcelain", "--ignore-submodules=all")
		r.dirty = strings.TrimSpace(st) != ""
		r.unknown = err != nil
	}
	rem, _ := Git(dir, "remote")
	r.remote = strings.TrimSpace(rem) != ""
	st, _ := Git(dir, "stash", "list", "--format=%ct")
	for _, line := range strings.Fields(st) {
		r.stashes++
		if sec, err := strconv.ParseInt(line, 10, 64); err == nil && time.Unix(sec, 0).After(r.stashed) {
			r.stashed = time.Unix(sec, 0)
		}
	}
	return r
}

// emails returns every address that identifies the current user.
func emails(repos []string) map[string]bool {
	set := map[string]bool{}
	add := func(s string) {
		for _, e := range strings.Fields(strings.ToLower(s)) {
			set[e] = true
		}
	}
	if out, err := exec.Command("git", "config", "--global", "--includes", "--get-all", "user.email").Output(); err == nil {
		add(string(out))
	}
	for _, d := range repos {
		out, _ := Git(d, "config", "--local", "--get-all", "user.email")
		add(out)
	}
	return set
}
