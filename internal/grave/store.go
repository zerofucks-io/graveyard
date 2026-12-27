// Package grave archives projects and brings them back.
package grave

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Entry is one file, folder or link inside an archive.
type Entry struct {
	Path string      `json:"path"`
	Mode os.FileMode `json:"mode"`
	Size int64       `json:"size,omitempty"`
	Sum  string      `json:"sha256,omitempty"`
	Link string      `json:"link,omitempty"`
	Time time.Time   `json:"mtime"`
}

// Grave is the record kept beside each archive.
type Grave struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Path     string              `json:"path"`
	State    string              `json:"state"` // deleting, buried
	Buried   time.Time           `json:"buried"`
	Cause    string              `json:"cause"`
	Bytes    int64               `json:"bytes"`
	Archive  int64               `json:"archive_bytes"`
	Left     []string            `json:"left_out,omitempty"`
	Packages map[string][]string `json:"python_packages,omitempty"`
	Epitaph  *Epitaph            `json:"epitaph,omitempty"`
	Entries  []Entry             `json:"entries"`
}

// Store is the graveyard folder.
type Store struct {
	Dir      string
	Progress Progress // optional
}

// Open returns the store in $GRAVEYARD_HOME, or ~/.graveyard.
func Open() (*Store, error) {
	dir := os.Getenv("GRAVEYARD_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, ".graveyard")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, os.MkdirAll(dir, 0o700)
}

// lock keeps two graveyards from burying, raising or recovering at once. The
// OS drops it if the process dies, so a crash never leaves it stuck.
func (s *Store) lock() (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, errors.New("another graveyard is at work; try again when it has finished")
	}
	return func() { f.Close() }, nil
}

func (s *Store) archive(id string) string { return filepath.Join(s.Dir, id+".tar.gz") }
func (s *Store) record(id string) string  { return filepath.Join(s.Dir, id+".json") }

func writeFile(path string, b []byte) error {
	tmp := path + ".partial"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) save(g *Grave) error {
	b, err := json.MarshalIndent(g, "", " ")
	if err != nil {
		return err
	}
	return writeFile(s.record(g.ID), b)
}

// List returns every grave, newest first.
func (s *Store) List() []*Grave {
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	var out []*Grave
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var g Grave
		if json.Unmarshal(b, &g) == nil && g.ID != "" {
			out = append(out, &g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Buried.After(out[j].Buried) })
	return out
}

// Spared returns the folders the user told us to leave alone for good.
func (s *Store) Spared() map[string]bool {
	m := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "spared")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// Spare remembers a folder to leave alone.
func (s *Store) Spare(path string) error {
	m := s.Spared()
	m[path] = true
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(s.Dir, "spared"), b)
}
