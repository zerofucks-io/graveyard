package grave

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

// Repack writes a grave again without some conda environments. The new grave is
// complete, checked and on disk before the old one goes.
func (s *Store) Repack(g *Grave, leave []*Env) (*Grave, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if len(leave) == 0 {
		return nil, fmt.Errorf("there is nothing to leave out")
	}
	next := *g
	next.ID, next.Replaces, next.Entries = newID(g.Path, time.Now()), g.ID, nil
	next.Epitaph = s.Read(g)
	next.Left = append([]string{}, g.Left...)
	next.Envs = append([]*Env{}, g.Envs...)
	for _, e := range leave {
		next.Left, next.Envs = append(next.Left, e.Path), append(next.Envs, e)
	}
	keep, all := map[string]Entry{}, map[string]bool{}
	var kept, total int64
	for _, e := range g.Entries {
		total += e.Size
		all[e.Path] = true
		out := false
		for _, l := range leave {
			out = out || e.Path == l.Path || strings.HasPrefix(e.Path, l.Path+"/")
		}
		if !out {
			keep[e.Path] = e
			next.Entries = append(next.Entries, e)
			kept += e.Size
		}
	}
	if u, err := disk.Usage(s.Dir); err != nil || u.Free < uint64(min(kept, g.Archive))+64<<20 {
		return nil, fmt.Errorf("not enough free space in %s", s.Dir)
	}
	final := s.archive(next.ID)
	partial := final + ".partial"
	fail := func(err error) (*Grave, error) {
		os.Remove(partial)
		os.Remove(final)
		os.Remove(s.record(next.ID))
		return nil, fmt.Errorf("the grave was left as it is: %w", err)
	}
	if err := s.copyEntries(g, partial, keep, s.stage("Repacking", total)); err != nil {
		return fail(err)
	}
	if err := verify(partial, next.Entries, s.stage("Verifying", kept)); err != nil {
		return fail(err)
	}
	if err := os.Rename(partial, final); err != nil {
		return fail(err)
	}
	st, err := os.Stat(final)
	if err != nil {
		return fail(err)
	}
	next.Archive = st.Size()
	if err := errors.Join(s.save(&next), syncDir(s.Dir)); err != nil {
		return fail(err)
	}
	crashHook()
	return &next, s.supersede(&next)
}

// supersede removes the grave that a repacked one replaces.
func (s *Store) supersede(g *Grave) error {
	for _, p := range []string{s.archive(g.Replaces), s.record(g.Replaces)} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	g.Replaces = ""
	return s.save(g)
}

func (s *Store) copyEntries(g *Grave, to string, keep map[string]Entry, m *meter) (err error) {
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	err = each(s.archive(g.ID), func(h *tar.Header, r io.Reader) error {
		e, ok := keep[strings.TrimSuffix(h.Name, "/")]
		if !ok {
			_, err := io.Copy(io.Discard, m.reader(r))
			return err
		}
		if err := tw.WriteHeader(header(e)); err != nil || h.Typeflag != tar.TypeReg {
			return err
		}
		sum := sha256.New()
		if _, err := io.Copy(io.MultiWriter(tw, sum), m.reader(r)); err != nil {
			return err
		}
		if hex.EncodeToString(sum.Sum(nil)) != e.Sum {
			return fmt.Errorf("%s is damaged in the old archive", e.Path)
		}
		return nil
	})
	return errors.Join(err, tw.Close(), gz.Close(), f.Sync())
}
