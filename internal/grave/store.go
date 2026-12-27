// Package grave archives projects and brings them back.
package grave

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
	Envs     []*Env              `json:"conda_envs,omitempty"`
	Replaces string              `json:"replaces,omitempty"` // the grave this one was repacked from
	Epitaph  *Epitaph            `json:"epitaph,omitempty"`
	Entries  []Entry             `json:"entries"`
}

// Store is the graveyard folder.
type Store struct {
	Dir      string
	Progress Progress // optional
	base     string   // the usual place, which may only point to Dir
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{Dir: dir, base: dir}
	if s.Dir, err = s.where(); err != nil {
		return nil, err
	}
	if st, err := os.Stat(s.Dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("your graveyard was moved to %s, which isn't there now. Is that drive connected?", s.Dir)
	}
	return s, nil
}

// where reads the pointer left behind when a graveyard is moved.
func (s *Store) where() (string, error) {
	b, err := os.ReadFile(filepath.Join(s.base, pointer))
	if errors.Is(err, os.ErrNotExist) {
		return s.base, nil
	}
	if to := strings.TrimSpace(string(b)); err == nil && filepath.IsAbs(to) {
		return to, nil
	}
	return "", fmt.Errorf("can't tell where the graveyard is: %s is unreadable", filepath.Join(s.base, pointer))
}

// Places returns every folder the graveyard uses.
func (s *Store) Places() []string { return []string{s.base, s.Dir} }

// files lists the graveyard's files with this ending.
func (s *Store) files(ending string) (out []string) {
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ending) {
			out = append(out, filepath.Join(s.Dir, e.Name()))
		}
	}
	return out
}

// lock keeps two graveyards from burying, raising or recovering at once. The
// OS drops it if the process dies, so a crash never leaves it stuck.
func (s *Store) lock() (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(s.base, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, errors.New("another graveyard is at work; try again when it has finished")
	}
	if now, err := s.where(); err != nil || now != s.Dir {
		f.Close()
		return nil, errors.New("the graveyard has just been moved; try again")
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
	var out []*Grave
	for _, f := range s.files(".json") {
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
