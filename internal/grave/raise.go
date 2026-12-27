package grave

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Find returns the grave with this id or, if only one has it, this name or path.
func (s *Store) Find(what string) (*Grave, error) {
	var matches []*Grave
	abs, _ := filepath.Abs(what)
	for _, g := range s.List() {
		if g.ID == what {
			return g, nil
		}
		if g.Name == what || g.Path == abs {
			matches = append(matches, g)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("nothing called %q is buried", what)
	case 1:
		return matches[0], nil
	}
	ids := make([]string, len(matches))
	for i, g := range matches {
		ids[i] = g.ID
	}
	return nil, fmt.Errorf("several graves match; use one of: %s", strings.Join(ids, ", "))
}

// Raise restores a grave to where it was. It never overwrites anything.
func (s *Store) Raise(g *Grave) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Lstat(g.Path); err == nil {
		return fmt.Errorf("%s already exists, so nothing was restored", g.Path)
	}
	var size int64
	for _, e := range g.Entries {
		size += e.Size
	}
	if err := verify(s.archive(g.ID), g.Entries, s.stage("Verifying", size)); err != nil {
		return fmt.Errorf("the archive is damaged, so nothing was restored: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(g.Path), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(g.Path), ".graveyard-raise-*")
	if err != nil {
		return err
	}
	defer remove(tmp) // a no-op once it has been renamed into place
	// os.Root refuses any path that would leave the folder, links included.
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer root.Close()

	everything := func(name string) (string, bool) { return name, true }
	if err := extract(s.archive(g.ID), root, s.stage("Restoring", size), everything); err != nil {
		return err
	}
	checking := s.stage("Checking", size)
	for _, e := range g.Entries {
		if e.Mode.IsRegular() {
			sum, _, err := hashFile(filepath.Join(tmp, filepath.FromSlash(e.Path)), checking)
			if err != nil || sum != e.Sum {
				return fmt.Errorf("restored %s does not match; the archive was kept", e.Path)
			}
		}
	}
	// Deepest first, so setting a folder's date isn't undone by its contents.
	for i := len(g.Entries) - 1; i >= 0; i-- {
		e := g.Entries[i]
		if e.Mode&os.ModeSymlink != 0 {
			continue
		}
		name := filepath.FromSlash(e.Path)
		if err := root.Chmod(name, e.Mode.Perm()); err != nil {
			return err
		}
		_ = root.Chtimes(name, e.Time, e.Time)
	}
	// Windows won't rename a folder that is still open.
	if err := root.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, g.Path); err != nil {
		return err
	}
	if err := os.Remove(s.archive(g.ID)); err != nil {
		return err
	}
	return os.Remove(s.record(g.ID))
}
