package grave

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
)

// pointer is a file in the usual place that says where the graveyard went.
const pointer = "moved-to"

func inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// belongs lists the names in dir that make up a graveyard.
func belongs(dir string) (names []string, others int, err error) {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		switch n := e.Name(); {
		case n == "lock" || n == pointer:
		case e.Type().IsRegular() && (n == "spared" || strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".tar.gz")):
			names = append(names, n)
		case strings.HasSuffix(n, ".partial"):
		default:
			others++
		}
	}
	return names, others, err
}

// resolve follows links in the part of the path that exists already.
func resolve(p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if up := filepath.Dir(p); os.IsNotExist(err) && up != p {
		real, err = resolve(up)
		return filepath.Join(real, filepath.Base(p)), err
	}
	return real, err
}

func same(a, b string, m *meter) bool {
	x, _, err := hashFile(a, m)
	if err != nil {
		return false
	}
	y, _, err := hashFile(b, m)
	return err == nil && x == y
}

func copyFile(from, to string, m *meter) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	partial := to + ".partial"
	out, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, m.reader(in))
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		os.Remove(partial)
		return err
	}
	return os.Rename(partial, to)
}

// Move takes the whole graveyard to another folder. Every file is copied and
// compared before the old ones go, and a pointer is left in the usual place.
func (s *Store) Move(to string) error {
	to, err := filepath.Abs(to)
	if err != nil {
		return err
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	// Compare real locations, so a link can't make the graveyard move onto itself.
	from, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		return err
	}
	real, err := resolve(to)
	if err != nil {
		return err
	}
	home, err := filepath.EvalSymlinks(s.base)
	if err != nil {
		return err
	}
	if inside(real, from) || inside(from, real) || real != home && inside(real, home) {
		return fmt.Errorf("%s overlaps the graveyard as it is now", to)
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	names, _, err := belongs(s.Dir)
	if err != nil {
		return err
	}
	// What is there already must be left over from an earlier try.
	mine := map[string]bool{}
	for _, n := range names {
		mine[n] = true
	}
	there, others, err := belongs(to)
	if err != nil {
		return err
	}
	for _, n := range there {
		if !mine[n] {
			others++
		}
	}
	if others > 0 {
		return fmt.Errorf("%s is not empty; name a new or empty folder", to)
	}
	var size int64
	for _, n := range names {
		st, err := os.Stat(filepath.Join(s.Dir, n))
		if err != nil {
			return err
		}
		size += st.Size()
	}
	if u, err := disk.Usage(to); err != nil || u.Free < uint64(size)+64<<20 {
		return fmt.Errorf("not enough free space in %s for %d bytes", to, size)
	}
	copying := s.stage("Copying", size)
	for _, n := range names {
		if err := copyFile(filepath.Join(s.Dir, n), filepath.Join(to, n), copying); err != nil {
			return fmt.Errorf("the graveyard has not moved: %w", err)
		}
	}
	comparing := s.stage("Comparing", 2*size)
	for _, n := range names {
		if !same(filepath.Join(s.Dir, n), filepath.Join(to, n), comparing) {
			return fmt.Errorf("the graveyard has not moved: the copy of %s does not match", n)
		}
	}
	if err := syncDir(to); err != nil {
		return err
	}
	mark := filepath.Join(s.base, pointer)
	if real == home {
		err = os.Remove(mark)
		to = s.base
	} else {
		err = writeFile(mark, []byte(to))
	}
	if err = errors.Join(err, syncDir(s.base)); err != nil {
		return fmt.Errorf("the graveyard has not moved: %w", err)
	}
	old := s.Dir
	s.Dir = to
	crashHook()
	for _, n := range names {
		err = errors.Join(err, os.Remove(filepath.Join(old, n)))
	}
	if err != nil {
		return fmt.Errorf("the graveyard is now at %s, but parts of the old one are left at %s: %w", to, old, err)
	}
	return nil
}

// tidy finishes a move that was cut short after the graveyard's new place was set.
func (s *Store) tidy() {
	if s.Dir == s.base {
		return
	}
	names, _, _ := belongs(s.base)
	for _, n := range names {
		old, now := filepath.Join(s.base, n), filepath.Join(s.Dir, n)
		if _, err := os.Stat(now); err == nil && same(old, now, nil) {
			os.Remove(old)
		}
	}
}
