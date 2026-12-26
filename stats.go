package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

func lifespan(d time.Duration) string {
	days := int(d.Hours() / 24)
	switch {
	case days < 1:
		return "less than a day"
	case days == 1:
		return "1 day"
	case days < 60:
		return fmt.Sprintf("%d days", days)
	case days < 730:
		return fmt.Sprintf("%d months", days/30)
	}
	return fmt.Sprintf("%.1f years", float64(days)/365)
}

// top returns the most common key, alphabetically first on a tie.
func top(m map[string]int) (string, int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	best := ""
	for _, k := range keys {
		if best == "" || m[k] > m[best] {
			best = k
		}
	}
	return best, m[best]
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// stats is the coroner's report on the user's own projects.
func stats(ps []*scan.Project) []string {
	if len(ps) == 0 {
		return []string{"No graves of yours. Suspicious."}
	}
	life := func(p *scan.Project) time.Duration { return p.Died.Sub(p.Born) }
	oldest, youngest, loved := ps[0], ps[0], ps[0]
	var sum time.Duration
	langs, months, causes := map[string]int{}, map[string]int{}, map[string]int{}
	night := 0
	for _, p := range ps {
		sum += life(p)
		if life(p) > life(oldest) {
			oldest = p
		}
		if life(p) < life(youngest) {
			youngest = p
		}
		if p.Commits > loved.Commits {
			loved = p
		}
		if len(p.Stack) > 0 {
			langs[p.Stack[0]]++
		}
		months[p.Died.Local().Month().String()]++
		cause := p.Cause
		if strings.HasPrefix(cause, "Left for ") {
			cause = "Left for someone newer"
		}
		causes[cause]++
		if p.Died.Local().Hour() < 5 {
			night++
		}
	}
	line := func(label, text string) string { return fmt.Sprintf("%-20s %s", label, text) }
	out := []string{
		line("Graves", fmt.Sprintf("%d, %s of regret", len(ps), size(total(ps)))),
		line("Average lifespan", lifespan(sum/time.Duration(len(ps)))),
		line("Longest life", clean(oldest.Name)+", "+lifespan(life(oldest))),
		line("Shortest life", clean(youngest.Name)+", "+lifespan(life(youngest))),
		line("Most loved", clean(loved.Name)+", "+count(loved.Commits, "commit")),
	}
	if l, n := top(langs); n > 0 {
		out = append(out, line("Weapon of choice", fmt.Sprintf("%s (%s)", l, count(n, "victim"))))
	}
	m, n := top(months)
	out = append(out, line("Deadliest month", fmt.Sprintf("%s (%s)", m, count(n, "death"))))
	cause, n := top(causes)
	out = append(out, line("Top cause of death", fmt.Sprintf("%s (%d)", clean(cause), n)))
	if night > 0 {
		out = append(out, line("Died after midnight", fmt.Sprintf("%d. Go to bed.", night)))
	}
	return out
}
