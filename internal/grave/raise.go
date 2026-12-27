package grave

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NameOf is the name part of a grave's id.
func NameOf(id string) string {
	if i := len(id) - len("-20060102-150405.000"); i > 0 {
		return id[:i]
	}
	return id
}

// Find returns the grave with this id or, if only one has it, this name or path.
func (s *Store) Find(what string) (*Grave, error) {
	var matches []*Grave
	abs, _ := filepath.Abs(what)
	for _, g := range s.List() {
		if g.ID == what {
			return g, nil
		}
		if g.Name == what || g.Path == abs || NameOf(g.ID) == what {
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

// RebuildDir is where Raise puts the package lists of what was left out.
const RebuildDir = "graveyard-rebuild"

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
	// The record goes with the grave, so its package lists must be kept elsewhere.
	if lists := recipesFor(g); len(lists) > 0 {
		if err := root.MkdirAll(RebuildDir, 0o755); err != nil {
			return err
		}
		for name, body := range lists {
			f, err := root.OpenFile(filepath.Join(RebuildDir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if os.IsExist(err) {
				f, err = root.OpenFile(filepath.Join(RebuildDir, g.ID+"-"+name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			}
			if err != nil {
				return err
			}
			_, err = f.WriteString(body)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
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

// Names lists the names of the graves without opening their records.
func (s *Store) Names() (out []string) {
	for _, f := range s.files(".json") {
		out = append(out, NameOf(strings.TrimSuffix(filepath.Base(f), ".json")))
	}
	return out
}
