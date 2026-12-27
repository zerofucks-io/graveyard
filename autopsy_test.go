package main

import (
	"strings"
	"testing"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

func TestPulse(t *testing.T) {
	at := func(days ...int) (out []time.Time) {
		for _, d := range days {
			out = append(out, time.Date(2024, 1, 1+d, 12, 0, 0, 0, time.UTC))
		}
		return out
	}
	for want, got := range map[string]string{"": pulse(nil, 5), "█": pulse(at(0), 5), "█·█": pulse(at(0, 2), 5),
		"█···▄": pulse(at(0, 1, 100), 5)} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestAutopsyAndOmens(t *testing.T) {
	now := time.Date(2024, 9, 1, 12, 0, 0, 0, time.Local)
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	dead := &scan.Project{Name: "x", Dead: true, Born: ago(400), Died: ago(200), Cause: "Old age", Evidence: "last commit", Dirty: true, Stashes: 2}
	out := strings.Join(autopsy(dead, []scan.Commit{{When: ago(400), Subject: "init"}, {When: ago(200), Subject: "evil\x1b[2J"}}, 1, 3, now), "\n")
	for _, want := range []string{"Old age", "2 commits", "Longest coma", "uncommitted work, 2 stashes, 1 commit never pushed, 3 broken promises"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[2J") {
		t.Error("a commit message reached the terminal raw")
	}
	alive := &scan.Project{Name: "y", Path: "/y", Kind: scan.Yours, Born: ago(400), Died: ago(172)}
	if out := strings.Join(autopsy(alive, nil, 0, 0, now), "\n"); !strings.Contains(out, "10 days to live") {
		t.Error(out)
	}
	signs := omens([]*scan.Project{dead, alive, {Path: "/busy", Kind: scan.Yours, Died: ago(3)},
		{Path: "/theirs", Kind: scan.Stranger, Died: ago(172)}, {Path: "/spared", Kind: scan.Yours, Died: ago(172)}},
		map[string]bool{"/spared": true}, now)
	if len(signs) != 1 || !strings.Contains(signs[0], "10 days") {
		t.Errorf("omens %q", signs)
	}
}
