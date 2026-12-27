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
		LastWords: e.LastWords, Commits: e.Commits, LeftFor: e.LeftFor, Cause: g.Cause, SizeOnDisk: g.Bytes, Dead: true}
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

// coffin says what lies in a grave, without opening the archive.
func coffin(g *grave.Grave) []string {
	out := []string{label("Buried", g.Buried.Local().Format("2 Jan 2006")+" from "+clean(g.Path)),
		label("Size", size(g.Bytes)+", now "+size(g.Archive))}
	if len(g.Left) > 0 {
		out = append(out, label("Left out", clean(strings.Join(g.Left, ", "))))
	}
	tops, files := topFolders(g.Entries)
	const most = 12
	out = append(out, "", bold("In the coffin")+" "+grey(count(files, "file")))
	for _, w := range heaviest(tops, most) {
		out = append(out, fmt.Sprintf("  %10s  %s", size(w.bytes), clean(w.name)))
	}
	if len(tops) > most {
		out = append(out, "  "+grey(fmt.Sprintf("and %d more", len(tops)-most)))
	}
	return append(out, "", grey("Take one thing out: graveyard exhume "+g.ID+" <file or folder>"))
}

// topFolders adds up the sizes of the things at the top of a project.
func topFolders(entries []grave.Entry) (tops map[string]int64, files int) {
	tops = map[string]int64{}
	for _, e := range entries {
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
	return tops, files
}

func raise(s *grave.Store, g *grave.Grave) error {
	if err := withBar(s, func() error { return s.Raise(g) }); err != nil {
		return err
	}
	fmt.Printf("  %s %s is back at %s\n", green("It lives."), clean(g.Name), clean(g.Path))
	if len(g.Left) > 0 {
		fmt.Printf("  Rebuild when you need them: %s\n", clean(strings.Join(g.Left, ", ")))
	}
	if len(g.Envs)+len(g.Packages) > 0 {
		fmt.Printf("  The package lists are in %s, with the commands.\n", grave.RebuildDir)
	}
	return nil
}

// offerEnvs asks which conda environments to leave out.
func offerEnvs(envs []*grave.Env) (leave []*grave.Env) {
	for _, e := range envs {
		fmt.Printf("\n  %s is a conda environment: %s, %s and %s.\n", bold(clean(e.Path)), size(e.Size),
			count(len(e.Conda), "conda package"), count(len(e.Pip)+len(e.Local), "pip package"))
		fmt.Println("  Their names and versions would be kept. Installing them again needs the internet, and may not come out identical.")
		if n := len(e.Strays); n > 0 {
			var names []string
			for _, f := range e.Strays[:min(4, n)] {
				names = append(names, clean(f))
			}
			fmt.Printf("  %s %s in it came from no package, and would be lost (%s): %s\n", red("!"), count(n, "file"), size(e.StraySize), strings.Join(names, ", "))
		}
		if len(e.Local) > 0 {
			fmt.Printf("  %s installed from this computer or a private link, so not rebuilt for you: %s\n", red("!"), clean(strings.Join(e.Local, ", ")))
		}
		if yes("Leave it out?") {
			leave = append(leave, e)
		}
	}
	return leave
}

func repack(s *grave.Store, g *grave.Grave) error {
	var envs []*grave.Env
	if err := withBar(s, func() (err error) { envs, err = s.Envs(g); return }); err != nil {
		return err
	}
	if len(envs) == 0 {
		fmt.Println("  There is no conda environment in that grave, so there is nothing to slim down.")
		return nil
	}
	leave := offerEnvs(envs)
	if len(leave) == 0 {
		fmt.Println("  The grave is as it was.")
		return nil
	}
	var next *grave.Grave
	if err := withBar(s, func() (err error) { next, err = s.Repack(g, leave); return }); err != nil {
		return err
	}
	fmt.Printf("  %s %s went from %s to %s.\n", green("Repacked."), clean(g.Name), size(g.Archive), size(next.Archive))
	return nil
}

func check(s *grave.Store, graves []*grave.Grave, all bool) error {
	bad := 0
	for _, g := range graves {
		err := withBar(s, func() error { return s.Check(g) })
		if err != nil {
			bad++
			fmt.Printf("  %s  %s: %s\n", red("damaged"), bold(g.ID), clean(err.Error()))
			continue
		}
		fmt.Printf("  %s  %s\n", green("sound"), g.ID)
	}
	if all {
		for _, o := range s.Oddities() {
			bad++
			fmt.Printf("  %s  %s\n", red("odd"), clean(o))
		}
	}
	if bad > 0 {
		return fmt.Errorf("%s need a look; nothing was changed", count(bad, "thing"))
	}
	if len(graves) == 0 {
		fmt.Println("  Nothing is buried.")
	}
	return nil
}

func move(s *grave.Store, to string) error {
	graves := s.List()
	var sum int64
	for _, g := range graves {
		sum += g.Archive
	}
	from := s.Dir
	fmt.Printf("  %s, %s, from %s\n", count(len(graves), "grave"), size(sum), clean(from))
	fmt.Println("  Every file is copied and compared before the old one is deleted. Older versions of graveyard won't find the new place.")
	if !yes("Move the graveyard to " + clean(to) + "?") {
		return nil
	}
	if err := withBar(s, func() error { return s.Move(to) }); err != nil {
		return err
	}
	fmt.Printf("  %s The graveyard is now at %s\n", green("Moved."), clean(s.Dir))
	return nil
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
