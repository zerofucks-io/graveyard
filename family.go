package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

var generation = regexp.MustCompile(`[-_. ]*(v?\d+|old|new|final|copy|backup|bak|rewrite|next|legacy)$`)

// stem is a name without its version: "todo-app-v3" and "todo-app-final" are both "todo-app".
func stem(name string) string {
	s := strings.ToLower(name)
	for {
		short := generation.ReplaceAllString(s, "")
		if short == s || len(short) < 3 {
			return s
		}
		s = short
	}
}

type member struct {
	*scan.Project
	buried bool
}

// families groups projects that share a name, or were left for one another.
func families(all []member) [][]member {
	boss := make([]int, len(all))
	for i := range boss {
		boss[i] = i
	}
	var head func(int) int
	head = func(i int) int {
		if boss[i] != i {
			boss[i] = head(boss[i])
		}
		return boss[i]
	}
	for i, a := range all {
		for j, b := range all {
			if i != j && (stem(a.Name) == stem(b.Name) || a.LeftFor != "" && a.LeftFor == b.Path) {
				boss[head(i)] = head(j)
			}
		}
	}
	groups := map[int][]member{}
	for i, m := range all {
		groups[head(i)] = append(groups[head(i)], m)
	}
	var out [][]member
	for _, g := range groups {
		if len(g) > 1 {
			sort.SliceStable(g, func(i, j int) bool { return g[i].Born.Before(g[j].Born) })
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i][0].Path < out[j][0].Path
	})
	return out
}

func familyLines(groups [][]member) (out []string) {
	for _, g := range groups {
		last := g[0].Died
		names := map[string]string{}
		for _, m := range g {
			names[m.Path] = m.Name
			if m.Died.After(last) {
				last = m.Died
			}
		}
		out = append(out, bold("The "+clean(stem(g[0].Name))+" family")+"  "+
			grey(fmt.Sprintf("%d generations in %s", len(g), lifespan(last.Sub(g[0].Born)))))
		for i, m := range g {
			joint, mark, fate := "├─", grey("✝"), "dead"
			if i == len(g)-1 {
				joint = "└─"
			}
			switch {
			case m.buried:
				fate = "buried"
			case !m.Dead:
				mark, fate = green("●"), "alive"
			}
			if heir := names[m.LeftFor]; heir != "" {
				fate += ", left for " + clean(heir)
			}
			out = append(out, fmt.Sprintf("  %s %s %s  %s", grey(joint), mark, bold(clean(m.Name)), grey(dates(m.Project)+", "+fate)))
		}
		out = append(out, "")
	}
	return out
}
