package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

// pulse draws commits over time, one character per slice of the project's life.
func pulse(when []time.Time, width int) string {
	if len(when) == 0 {
		return ""
	}
	first, last := when[0], when[len(when)-1]
	days := int(last.Sub(first).Hours()/24) + 1
	beats := make([]int, max(1, min(width, days)))
	most := 0
	for _, t := range when {
		i := 0
		if span := last.Sub(first); span > 0 {
			i = min(int(float64(t.Sub(first))/float64(span)*float64(len(beats))), len(beats)-1)
		}
		beats[i]++
		most = max(most, beats[i])
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, n := range beats {
		if n == 0 {
			b.WriteRune('·')
			continue
		}
		b.WriteRune(levels[int(math.Ceil(float64(n)/float64(most)*float64(len(levels))))-1])
	}
	return b.String()
}

func label(name, text string) string { return fmt.Sprintf("%-20s %s", name, text) }

// daysLeft is how long a living project has before it counts as dead.
func daysLeft(p *scan.Project, now time.Time) int {
	return max(0, int(math.Ceil((scan.DeadAfter-now.Sub(p.Died)).Hours()/24)))
}

// autopsy tells how a project lived and died.
func autopsy(p *scan.Project, history []scan.Commit, unpushed, promises int, now time.Time) []string {
	const date = "Mon 2 Jan 2006"
	out := []string{label("Born", p.Born.Local().Format(date))}
	if p.Dead {
		out = append(out, label("Time of death", p.Died.Local().Format(date+", 15:04")+", by "+clean(p.Evidence)),
			label("Cause", clean(p.Cause)))
	} else {
		out = append(out, label("Last sign of life", p.Died.Local().Format(date+", 15:04")+", by "+clean(p.Evidence)),
			label("Prognosis", count(daysLeft(p, now), "day")+" to live, unless you touch it"))
	}
	out = append(out, label("Lived", lifespan(p.Died.Sub(p.Born))))
	if len(p.Stack) > 0 {
		out = append(out, label("Made of", strings.Join(p.Stack, ", ")))
	}
	if len(history) > 0 {
		var when []time.Time
		perDay := map[string]int{}
		night, weekend, busiest, busy := 0, 0, "", 0
		for _, c := range history {
			t := c.When.Local()
			when = append(when, t)
			d := t.Format(date)
			if perDay[d]++; perDay[d] > busy {
				busiest, busy = d, perDay[d]
			}
			if t.Hour() < 5 || t.Hour() >= 22 {
				night++
			}
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				weekend++
			}
		}
		out = append(out, label("Pulse", green(pulse(when, 40))+"  "+count(len(history), "commit")))
		if len(history) > 1 {
			out = append(out, label("Best day", busiest+", "+count(busy, "commit")),
				label("Habits", fmt.Sprintf("%d%% late at night, %d%% on weekends", night*100/len(history), weekend*100/len(history))))
			var long time.Duration
			var from time.Time
			for i := 1; i < len(when); i++ {
				if gap := when[i].Sub(when[i-1]); gap > long {
					long, from = gap, when[i-1]
				}
			}
			if long > 30*24*time.Hour {
				out = append(out, label("Longest coma", lifespan(long)+", from "+from.Format("Jan 2006")))
			}
		}
		title := "Final words"
		if !p.Dead {
			title = "Latest words"
		}
		for i, c := range history[max(0, len(history)-3):] {
			if i > 0 {
				title = ""
			}
			out = append(out, label(title, c.When.Local().Format("2 Jan 2006")+"  "+clean(c.Subject)))
		}
	}
	var loose []string
	if p.Dirty {
		loose = append(loose, "uncommitted work")
	}
	if p.Stashes == 1 {
		loose = append(loose, "1 stash")
	} else if p.Stashes > 1 {
		loose = append(loose, fmt.Sprintf("%d stashes", p.Stashes))
	}
	if unpushed > 0 {
		loose = append(loose, count(unpushed, "commit")+" never pushed")
	}
	if promises > 0 {
		loose = append(loose, count(promises, "broken promise")+" (TODO, FIXME)")
	}
	if len(loose) > 0 {
		out = append(out, label("Left behind", strings.Join(loose, ", ")))
	}
	return out
}

func autopsyOf(p *scan.Project) []string {
	docs := scan.Docs(p, scan.Files(p.Path, p.HasGit()), scan.Source)
	return autopsy(p, scan.History(p.Path), scan.Unpushed(p.Path), len(scan.Promises(docs)), time.Now())
}

func showAutopsy(p *scan.Project) {
	fmt.Println()
	for _, l := range autopsyOf(p) {
		fmt.Println("  " + l)
	}
}

// fading returns your living projects that have gone quiet, the nearest to death first.
func fading(ps []*scan.Project, spared map[string]bool, now time.Time) (out []*scan.Project) {
	for _, p := range ps { // already sorted by last activity, oldest first
		if !p.Dead && p.Kind == scan.Yours && !spared[p.Path] && now.Sub(p.Died) >= scan.DeadAfter/3 {
			out = append(out, p)
		}
	}
	return out
}

// omens lists your living projects that have gone quiet, the nearest to death first.
func omens(ps []*scan.Project, spared map[string]bool, now time.Time) []string {
	var out []string
	for _, p := range fading(ps, spared, now) {
		left := daysLeft(p, now)
		const width = 20
		full := min(width, int(math.Ceil(float64(left)/scan.DeadAfter.Hours()*24*width)))
		bar := green(strings.Repeat("█", full))
		if left <= 30 {
			bar = red(strings.Repeat("█", full))
		}
		out = append(out, fmt.Sprintf("%s%s  %-9s %s  %s", bar, grey(strings.Repeat("░", width-full)),
			count(left, "day"), bold(clean(p.Name)), grey(clean(p.Path))))
	}
	return out
}
