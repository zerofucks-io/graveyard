package grave

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Check reads a whole archive and compares it with its record.
func (s *Store) Check(g *Grave) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var size int64
	for _, e := range g.Entries {
		size += e.Size
	}
	return verify(s.archive(g.ID), g.Entries, s.stage("Checking", size))
}

// Oddities lists files in the graveyard that don't belong to a readable grave.
func (s *Store) Oddities() (out []string) {
	for _, f := range s.files(".json") {
		var g Grave
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &g) != nil || g.ID == "" {
			out = append(out, filepath.Base(f)+" can't be read, so its grave is missing from the list")
		}
	}
	for _, f := range s.files(".tar.gz") {
		if _, err := os.Stat(strings.TrimSuffix(f, ".tar.gz") + ".json"); err != nil {
			out = append(out, filepath.Base(f)+" has no record beside it")
		}
	}
	return out
}
