package grave

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

const doomed = ".graveyard-doomed"

// testHook lets tests change files between archiving and deleting.
var testHook = func() {}

// crashHook lets tests stop just before the delete.
var crashHook = func() {}

func header(e Entry) *tar.Header {
	h := &tar.Header{Name: e.Path, Mode: int64(e.Mode.Perm()), ModTime: e.Time, Format: tar.FormatPAX}
	switch {
	case e.Mode.IsDir():
		h.Typeflag, h.Name = tar.TypeDir, e.Path+"/"
	case e.Mode&os.ModeSymlink != 0:
		h.Typeflag, h.Linkname = tar.TypeSymlink, e.Link
	default:
		h.Typeflag, h.Size = tar.TypeReg, e.Size
	}
	return h
}

func (s *Store) write(path string, root string, entries []Entry, m *meter) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := header(e)
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		src, err := os.Open(filepath.Join(root, filepath.FromSlash(e.Path)))
		if err != nil {
			return err
		}
		_, err = io.CopyN(tw, m.reader(src), e.Size)
		src.Close()
		if err != nil {
			return fmt.Errorf("%s changed while being archived: %w", e.Path, err)
		}
	}
	return errors.Join(tw.Close(), gz.Close(), f.Sync())
}

// each reads an archive from start to end.
func each(path string, fn func(*tar.Header, io.Reader) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			// Reading to the end makes gzip check its checksum.
			_, err = io.Copy(io.Discard, gz)
			return err
		}
		if err != nil {
			return err
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
}

// verify reads the archive back and compares every entry with what was found on disk.
func verify(path string, entries []Entry, m *meter) error {
	want := map[string]Entry{}
	for _, e := range entries {
		want[e.Path] = e
	}
	err := each(path, func(h *tar.Header, r io.Reader) error {
		name := strings.TrimSuffix(h.Name, "/")
		e, ok := want[name]
		if !ok {
			return fmt.Errorf("unexpected entry %s", name)
		}
		if h.Typeflag == tar.TypeReg {
			sum := sha256.New()
			if _, err := io.Copy(sum, m.reader(r)); err != nil {
				return err
			}
			if hex.EncodeToString(sum.Sum(nil)) != e.Sum {
				return fmt.Errorf("%s does not match", name)
			}
		}
		if h.Linkname != e.Link {
			return fmt.Errorf("link %s does not match", name)
		}
		delete(want, name)
		return nil
	})
	if err == nil && len(want) > 0 {
		err = fmt.Errorf("%d entries are missing", len(want))
	}
	return err
}

// unchanged checks that the folder still holds exactly what was archived.
func unchanged(root string, p *Plan, m *meter) error {
	left := map[string]bool{}
	for _, l := range p.Left {
		left[l] = true
	}
	now, err := collect(root, func(rel string) bool { return left[filepath.ToSlash(rel)] }, m)
	if err != nil {
		return err
	}
	want := map[string]Entry{}
	for _, e := range p.Entries {
		want[e.Path] = e
	}
	for _, e := range now {
		old, ok := want[e.Path]
		if !ok || old.Sum != e.Sum || old.Link != e.Link || old.Mode.Type() != e.Mode.Type() {
			return fmt.Errorf("%s changed", e.Path)
		}
	}
	if len(now) != len(want) {
		return fmt.Errorf("files disappeared")
	}
	return nil
}

// remove deletes a folder without following links, including read-only files.
func remove(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&os.ModeSymlink == 0 {
			mode := os.FileMode(0o600)
			if d.IsDir() {
				mode = 0o700
			}
			_ = os.Chmod(p, mode)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

func newID(dir string, now time.Time) string {
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>| [`+"]", r) {
			return '-'
		}
		return r
	}, filepath.Base(dir))
	return fmt.Sprintf("%s-%s", clean, now.UTC().Format("20060102-150405.000"))
}

// Bury archives the planned folder, verifies the archive, and only then deletes.
func (s *Store) Bury(p *Plan, cause string) (*Grave, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := s.protected(p.Path); err != nil {
		return nil, err
	}
	if u, err := disk.Usage(s.Dir); err != nil || u.Free < uint64(p.Bytes)+64<<20 {
		return nil, fmt.Errorf("not enough free space in %s for %d bytes", s.Dir, p.Bytes)
	}
	g := &Grave{ID: newID(p.Path, time.Now()), Name: filepath.Base(p.Path), Path: p.Path, Buried: time.Now(),
		Cause: cause, Bytes: p.Freed, Left: p.Left, Packages: p.Packages, Envs: p.Envs, Entries: p.Entries, Epitaph: p.Epitaph, State: "deleting"}
	final := s.archive(g.ID)
	partial := final + ".partial"
	err = s.write(partial, p.Path, p.Entries, s.stage("Archiving", p.Bytes))
	if err == nil {
		err = verify(partial, p.Entries, s.stage("Verifying", p.Bytes))
	}
	if err == nil {
		err = os.Rename(partial, final)
	}
	if err != nil {
		os.Remove(partial)
		return nil, fmt.Errorf("archive failed, nothing was deleted: %w", err)
	}
	if st, err := os.Stat(final); err == nil {
		g.Archive = st.Size()
	}
	abort := func(err error) (*Grave, error) {
		os.Remove(final)
		os.Remove(s.record(g.ID))
		return nil, fmt.Errorf("nothing was deleted: %w", err)
	}
	// The record is written before the folder moves, so a crash is recoverable.
	if err := s.save(g); err != nil {
		return abort(err)
	}
	// Both must be on disk for good before the original is touched.
	if err := syncDir(s.Dir); err != nil {
		return abort(err)
	}
	testHook()
	aside := p.Path + doomed
	if _, err := os.Lstat(aside); err == nil {
		return abort(fmt.Errorf("%s already exists", aside))
	}
	if err := os.Rename(p.Path, aside); err != nil {
		return abort(fmt.Errorf("the folder is busy: %w", err))
	}
	if err := unchanged(aside, p, s.stage("Rechecking", p.Bytes)); err != nil {
		if back := os.Rename(aside, p.Path); back != nil {
			return nil, fmt.Errorf("folder changed (%v); it is now at %s", err, aside)
		}
		return abort(err)
	}
	crashHook()
	s.stage("Deleting", 0)
	if err := remove(aside); err != nil {
		return nil, fmt.Errorf("the archive is safe, but part of the folder is left at %s: %w", aside, err)
	}
	g.State = "buried"
	return g, s.save(g)
}
