package grave

import (
	"archive/tar"
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

// Epitaph is what the tombstone said, so a buried project isn't forgotten.
type Epitaph struct {
	Kind      scan.Kind `json:"kind"`
	Born      time.Time `json:"born"`
	Died      time.Time `json:"died"`
	Stack     []string  `json:"stack,omitempty"`
	LastWords string    `json:"last_words,omitempty"`
	Commits   int       `json:"commits,omitempty"`
	LeftFor   string    `json:"left_for,omitempty"`
}

// EpitaphOf copies a project's tombstone.
func EpitaphOf(p *scan.Project) *Epitaph {
	return &Epitaph{Kind: p.Kind, Born: p.Born, Died: p.Died, Stack: p.Stack, LastWords: p.LastWords, Commits: p.Commits, LeftFor: p.LeftFor}
}

var errFound = errors.New("found")

const headLog = ".git/logs/HEAD"

// Read returns a grave's epitaph. Graves dug before epitaphs were kept get one
// worked out from the record and git's own log of what was done in the folder.
// It changes nothing.
func (s *Store) Read(g *Grave) *Epitaph {
	if g.Epitaph != nil {
		return g.Epitaph
	}
	e := &Epitaph{Kind: scan.Unverified}
	var files []string
	logged := false
	for _, f := range g.Entries {
		logged = logged || f.Path == headLog
		if !f.Mode.IsRegular() || strings.HasPrefix(f.Path, ".git/") {
			continue
		}
		files = append(files, f.Path)
		if f.Time.Year() < 1990 || f.Time.After(g.Buried) {
			continue
		}
		if e.Born.IsZero() || f.Time.Before(e.Born) {
			e.Born = f.Time
		}
		if f.Time.After(e.Died) {
			e.Died = f.Time
		}
	}
	e.Stack = scan.Languages(files)
	if logged {
		e.Kind = scan.Stranger
		// The log sits near the front of the archive, so this is quick even for a huge one.
		_ = each(s.archive(g.ID), func(h *tar.Header, r io.Reader) error {
			if h.Name != headLog {
				return nil
			}
			e.fromLog(r)
			return errFound
		})
	}
	if e.Died.IsZero() {
		e.Born, e.Died = g.Buried, g.Buried
	}
	return e
}

// fromLog fills in what git's own log tells. Only commits made in this very
// folder are in it, so any at all means the project was yours.
func (e *Epitaph) fromLog(r io.Reader) {
	log := commitsIn(r)
	if len(log) == 0 {
		return
	}
	last := log[len(log)-1]
	e.Kind, e.Commits, e.LastWords = scan.Yours, len(log), last.Subject
	e.Born, e.Died = log[0].When, last.When
}

// commitsIn reads lines like "<old> <new> Name <mail> 1700000000 +0100\tcommit: message".
func commitsIn(r io.Reader) (out []scan.Commit) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		who, what, ok := strings.Cut(sc.Text(), "\t")
		f := strings.Fields(who)
		if !ok || len(f) < 4 {
			continue
		}
		sec, err := strconv.ParseInt(f[len(f)-2], 10, 64)
		action, message, _ := strings.Cut(what, ": ")
		if err != nil || action != "commit" && !strings.HasPrefix(action, "commit (") {
			continue
		}
		c := scan.Commit{When: time.Unix(sec, 0), Subject: message}
		if action == "commit (amend)" && len(out) > 0 {
			out[len(out)-1] = c
		} else {
			out = append(out, c)
		}
	}
	return out
}
