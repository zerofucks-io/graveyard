package main

import (
	"fmt"
	"sort"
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

// coroner is the report on the user's own dead projects.
type coroner struct {
	Graves         int     `json:"graves"`
	AtRest         int     `json:"at_rest"`
	Bytes          int64   `json:"bytes"`
	AverageDays    float64 `json:"average_days"`
	Oldest         string  `json:"longest_life"`
	OldestDays     float64 `json:"longest_life_days"`
	Youngest       string  `json:"shortest_life"`
	YoungestDays   float64 `json:"shortest_life_days"`
	Loved          string  `json:"most_loved"`
	LovedCommits   int     `json:"most_loved_commits"`
	Weapon         string  `json:"weapon_of_choice"`
	WeaponVictims  int     `json:"weapon_victims"`
	DeadliestMonth string  `json:"deadliest_month"`
	MonthDeaths    int     `json:"deadliest_month_deaths"`
	TopCause       string  `json:"top_cause"`
	TopCauseDeaths int     `json:"top_cause_deaths"`
	AfterMidnight  int     `json:"died_after_midnight"`
}

const day = 24 * time.Hour

func days(n float64) time.Duration { return time.Duration(n * float64(day)) }

func (c coroner) average() time.Duration { return days(c.AverageDays) }

func coronerOf(ps []*scan.Project) coroner {
	c := coroner{Graves: len(ps), Bytes: total(ps)}
	if len(ps) == 0 {
		return c
	}
	life := func(p *scan.Project) time.Duration { return p.Died.Sub(p.Born) }
	oldest, youngest, loved := ps[0], ps[0], ps[0]
	langs, months, causes := map[string]int{}, map[string]int{}, map[string]int{}
	sum := 0.0
	for _, p := range ps {
		sum += life(p).Hours() / 24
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
		causes[anonymous(p.Cause)]++
		if p.Died.Local().Hour() < 5 {
			c.AfterMidnight++
		}
	}
	c.AverageDays = sum / float64(len(ps))
	c.Oldest, c.OldestDays = oldest.Name, life(oldest).Hours()/24
	c.Youngest, c.YoungestDays = youngest.Name, life(youngest).Hours()/24
	c.Loved, c.LovedCommits = loved.Name, loved.Commits
	c.Weapon, c.WeaponVictims = top(langs)
	c.DeadliestMonth, c.MonthDeaths = top(months)
	c.TopCause, c.TopCauseDeaths = top(causes)
	return c
}

func (c coroner) lines() []string {
	if c.Graves == 0 {
		return []string{"No graves of yours. Suspicious."}
	}
	out := []string{
		label("Graves", fmt.Sprintf("%d, %s of regret", c.Graves, size(c.Bytes))),
		label("Average lifespan", lifespan(c.average())),
		label("Longest life", clean(c.Oldest)+", "+lifespan(days(c.OldestDays))),
		label("Shortest life", clean(c.Youngest)+", "+lifespan(days(c.YoungestDays))),
		label("Most loved", clean(c.Loved)+", "+count(c.LovedCommits, "commit")),
	}
	if c.WeaponVictims > 0 {
		out = append(out, label("Weapon of choice", fmt.Sprintf("%s (%s)", c.Weapon, count(c.WeaponVictims, "victim"))))
	}
	out = append(out, label("Deadliest month", fmt.Sprintf("%s (%s)", c.DeadliestMonth, count(c.MonthDeaths, "death"))),
		label("Top cause of death", fmt.Sprintf("%s (%d)", clean(c.TopCause), c.TopCauseDeaths)))
	if c.AfterMidnight > 0 {
		out = append(out, label("Died after midnight", fmt.Sprintf("%d. Go to bed.", c.AfterMidnight)))
	}
	if c.AtRest > 0 {
		out = append(out, label("At rest", fmt.Sprintf("%d of them, safely buried", c.AtRest)))
	}
	return out
}
