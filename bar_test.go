package main

import (
	"strings"
	"testing"
	"time"
)

func TestBarLine(t *testing.T) {
	half := barLine("Archiving", 50<<20, 100<<20, 5*time.Second, 0)
	for _, want := range []string{" 50%", strings.Repeat("█", 12) + strings.Repeat("░", 12), "50.0 MB/100.0 MB", "[00:05<00:05, 10.0 MB/s]"} {
		if !strings.Contains(half, want) {
			t.Errorf("missing %q in %q", want, half)
		}
	}
	for _, c := range [][2]int64{{0, 0}, {5, 0}, {0, 10}, {10, 10}, {20, 10}} { // must not panic
		barLine("x", c[0], c[1], 0, 13)
	}
}
