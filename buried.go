package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

// remembered turns a grave back into the project it was, for drawing and counting.
func remembered(s *grave.Store, g *grave.Grave) *scan.Project {
	e := s.Read(g)
	return &scan.Project{Path: g.Path, Name: g.Name, Kind: e.Kind, Born: e.Born, Died: e.Died, Stack: e.Stack,
		LastWords: e.LastWords, Commits: e.Commits, Cause: g.Cause, SizeOnDisk: g.Bytes, Dead: true}
}

// atRest returns your own buried projects.
func atRest(s *grave.Store) (ps []*scan.Project) {
	for _, g := range s.List() {
		if g.State != "buried" {
			continue
		}
		if p := remembered(s, g); p.Kind == scan.Yours {
			ps = append(ps, p)
		}
	}
	return ps
}

func tally(all, buried []*scan.Project) string {
	out := count(len(all), "grave") + "."
	if len(buried) > 0 {
		out = fmt.Sprintf("%s, %d at rest.", count(len(all), "grave"), len(buried))
	}
	return out + " " + size(total(all)) + " of regret."
}

type weight struct {
	name  string
	bytes int64
}

func heaviest(m map[string]int64, n int) []weight {
	var out []weight
	for k, v := range m {
		out = append(out, weight{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].bytes != out[j].bytes {
			return out[i].bytes > out[j].bytes
		}
		return out[i].name < out[j].name
	})
	return out[:min(n, len(out))]
}

// visit shows a grave and what lies in it, without opening the archive.
func visit(s *grave.Store, g *grave.Grave) {
	fmt.Printf("\n%s\n", tombstone(remembered(s, g)))
	fmt.Println("  " + label("Buried", g.Buried.Local().Format("2 Jan 2006")+" from "+clean(g.Path)))
	fmt.Println("  " + label("Size", size(g.Bytes)+", now "+size(g.Archive)))
	if len(g.Left) > 0 {
		fmt.Println("  " + label("Left out", clean(strings.Join(g.Left, ", "))))
	}
	tops, files := map[string]int64{}, 0
	for _, e := range g.Entries {
		if e.Path == "." {
			continue
		}
		top, _, below := strings.Cut(e.Path, "/")
		if below || e.Mode.IsDir() {
			top += "/"
		}
		tops[top] += e.Size
		if e.Mode.IsRegular() {
			files++
		}
	}
	const most = 12
	fmt.Printf("\n  %s %s\n", bold("In the coffin"), grey(count(files, "file")))
	for _, w := range heaviest(tops, most) {
		fmt.Printf("    %10s  %s\n", size(w.bytes), clean(w.name))
	}
	if len(tops) > most {
		fmt.Println("    " + grey(fmt.Sprintf("and %d more", len(tops)-most)))
	}
	fmt.Printf("\n  %s\n", grey("Take one thing out: graveyard exhume "+g.ID+" <file or folder>"))
}

func exhume(s *grave.Store, name, what string) error {
	g, err := s.Find(name)
	if err != nil {
		return err
	}
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	var to string
	if err := withBar(s, func() (err error) { to, err = s.Exhume(g, what, here); return }); err != nil {
		return err
	}
	fmt.Printf("  %s %s is at %s. The grave is untouched.\n", green("Exhumed."), clean(what), clean(to))
	return nil
}
