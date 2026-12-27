package grave

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// syncDir flushes a folder's own entries, so a renamed file survives a power cut.
// Windows can't do this, and doesn't need it: NTFS journals its renames.
func syncDir(dir string) error {
	if os.PathSeparator == '\\' {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// onlyArchived is true if everything left in root is also in the archive, so
// deleting it loses nothing.
func onlyArchived(root string, g *Grave) bool {
	left, want := map[string]bool{}, map[string]Entry{}
	for _, l := range g.Left {
		left[l] = true
	}
	for _, e := range g.Entries {
		want[e.Path] = e
	}
	now, err := collect(root, func(rel string) bool { return left[filepath.ToSlash(rel)] }, nil)
	if err != nil {
		return false
	}
	for _, e := range now {
		old, ok := want[e.Path]
		if !ok || old.Sum != e.Sum || old.Link != e.Link || old.Mode.Type() != e.Mode.Type() {
			return false
		}
	}
	return true
}

// Recover finishes or undoes burials that a crash interrupted. It deletes only
// what it has just checked is in both places, and reports what it did.
func (s *Store) Recover() []string {
	// If it's locked, that burial is still running, not interrupted.
	unlock, err := s.lock()
	if err != nil {
		return nil
	}
	defer unlock()
	var notes []string
	s.tidy()
	for _, g := range s.List() {
		if g.Replaces != "" && verify(s.archive(g.ID), g.Entries, nil) == nil {
			_ = s.supersede(g) // a repack was cut short once its new grave was ready
		}
		if g.State != "deleting" {
			continue
		}
		plan := &Plan{Path: g.Path, Entries: g.Entries, Left: g.Left}
		aside := g.Path + doomed
		_, errHere := os.Lstat(g.Path)
		_, errAside := os.Lstat(aside)
		undo := func() {
			os.Remove(s.record(g.ID))
			os.Remove(s.archive(g.ID))
			notes = append(notes, fmt.Sprintf("%s: the interrupted burial was undone. The folder is untouched.", g.Name))
		}
		finish := func() {
			g.State = "buried"
			if s.save(g) == nil {
				notes = append(notes, fmt.Sprintf("%s: the interrupted burial is complete.", g.Name))
			}
		}
		damaged := verify(s.archive(g.ID), g.Entries, nil) != nil
		switch {
		case errAside == nil && errHere != nil && unchanged(aside, plan, nil) == nil:
			if os.Rename(aside, g.Path) == nil {
				undo()
				continue
			}
		case errAside == nil && !damaged && onlyArchived(aside, g):
			if remove(aside) == nil {
				finish()
				continue
			}
		case errAside != nil && errHere == nil && unchanged(g.Path, plan, nil) == nil:
			undo()
			continue
		case errAside != nil && os.IsNotExist(errHere) && !damaged:
			finish()
			continue
		}
		notes = append(notes, fmt.Sprintf("%s: a burial was interrupted and needs a look. Nothing was deleted. Compare %s with the archive %s",
			g.Name, aside, s.archive(g.ID)))
	}
	// Half-written archives were never used, so nothing depends on them.
	for _, p := range s.files(".partial") {
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
			os.Remove(p)
		}
	}
	return notes
}
