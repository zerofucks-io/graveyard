package main

import (
	"strings"
	"testing"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

func TestStats(t *testing.T) {
	if len(coronerOf(nil).lines()) != 1 {
		t.Error("empty cemetery")
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2024, m, d, 12, 0, 0, 0, time.Local) }
	out := strings.Join(coronerOf([]*scan.Project{
		{Name: "a", Born: day(1, 1), Died: day(3, 1), Commits: 9, Stack: []string{"Go"}, Cause: "Left for b"},
		{Name: "b", Born: day(3, 2), Died: day(3, 5), Commits: 1, Stack: []string{"Go", "SQL"}, Cause: "Left for c"},
	}).lines(), "\n")
	for _, want := range []string{"a, 2 months", "b, 3 days", "a, 9 commits", "Go (2 victims)", "March (2 deaths)", "Left for someone newer (2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "midnight") {
		t.Error("nobody died at night")
	}
}
