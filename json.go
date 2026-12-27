package main

import (
	"encoding/json"
	"os"
	"time"

	"github.com/zerofucks-io/graveyard/internal/grave"
	"github.com/zerofucks-io/graveyard/internal/scan"
)

type jsonProject struct {
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Dead         bool      `json:"dead"`
	Spared       bool      `json:"spared"`
	Owner        scan.Kind `json:"owner"`
	Born         time.Time `json:"born"`
	LastActivity time.Time `json:"last_activity"`
	Evidence     string    `json:"evidence"`
	Stack        []string  `json:"stack"`
	LastWords    string    `json:"last_words"`
	Cause        string    `json:"cause,omitempty"`
	LeftFor      string    `json:"left_for,omitempty"`
	Commits      int       `json:"commits"`
	Uncommitted  bool      `json:"uncommitted"`
	Stashes      int       `json:"stashes"`
	Bytes        int64     `json:"bytes"`
	InUse        []string  `json:"in_use"`
}

type jsonSkipped struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type jsonGrave struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Buried   time.Time      `json:"buried"`
	Cause    string         `json:"cause"`
	Bytes    int64          `json:"bytes"`
	Archive  int64          `json:"archive_bytes"`
	LeftOut  []string       `json:"left_out"`
	Epitaph  *grave.Epitaph `json:"epitaph"`
	Complete bool           `json:"complete"`
}

func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// some makes an empty list print as [] and not null.
func some(s []string) []string { return append([]string{}, s...) }

func scanJSON(res *scan.Result, c *cemetery, spared map[string]bool) error {
	out := struct {
		Roots    []string      `json:"searched"`
		Warnings []string      `json:"warnings"`
		Projects []jsonProject `json:"projects"`
		Skipped  []jsonSkipped `json:"skipped"`
	}{some(res.Roots), some(append(append([]string{}, c.snap.Warned...), c.snap.Failed...)), []jsonProject{}, []jsonSkipped{}}
	for _, p := range res.Projects {
		j := jsonProject{Name: p.Name, Path: p.Path, Dead: p.Dead, Spared: spared[p.Path], Owner: p.Kind, Born: p.Born, LastActivity: p.Died,
			Evidence: p.Evidence, Stack: some(p.Stack), LastWords: p.LastWords, LeftFor: p.LeftFor, Commits: p.Commits,
			Uncommitted: p.Dirty, Stashes: p.Stashes, Bytes: p.SizeOnDisk, InUse: some(append(neededBy(p), c.snap.Uses(p.Path)...))}
		if p.Dead {
			j.Cause = p.Cause
		}
		out.Projects = append(out.Projects, j)
	}
	for _, k := range res.Skipped {
		out.Skipped = append(out.Skipped, jsonSkipped(k))
	}
	return printJSON(out)
}

func listJSON(s *grave.Store) error {
	out := []jsonGrave{}
	for _, g := range s.List() {
		out = append(out, jsonGrave{g.ID, g.Name, g.Path, g.Buried, g.Cause, g.Bytes, g.Archive, some(g.Left), s.Read(g), g.State == "buried"})
	}
	return printJSON(out)
}
