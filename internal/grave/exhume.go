package grave

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/zerofucks-io/graveyard/internal/scan"
)

// extract writes the archived entries that place accepts into root, under the
// name it returns. Links come last, so no file is ever written through one.
func extract(archive string, root *os.Root, m *meter, place func(name string) (string, bool)) error {
	type link struct{ name, target string }
	var links []link
	err := each(archive, func(h *tar.Header, r io.Reader) error {
		name := strings.TrimSuffix(h.Name, "/")
		if name == "." {
			return nil
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("unsafe path in archive: %s", h.Name)
		}
		to, ok := place(name)
		if !ok {
			return nil
		}
		to = filepath.FromSlash(to)
		switch h.Typeflag {
		case tar.TypeDir:
			return root.MkdirAll(to, 0o700)
		case tar.TypeSymlink:
			links = append(links, link{to, h.Linkname})
			return nil
		}
		f, err := root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, m.reader(r)); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	})
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := root.Symlink(l.target, l.name); err != nil {
			return fmt.Errorf("can't recreate link %s: %w", l.name, err)
		}
	}
	return nil
}

// Exhume copies one file or folder out of a grave into the folder into, and
// returns where it put it. The grave stays as it was, and nothing is overwritten.
func (s *Store) Exhume(g *Grave, what, into string) (string, error) {
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	what = path.Clean(filepath.ToSlash(what))
	if what == "." || !filepath.IsLocal(filepath.FromSlash(what)) {
		return "", fmt.Errorf("name a file or folder inside the project, such as src/main.go")
	}
	place := func(name string) (string, bool) {
		if name != what && !strings.HasPrefix(name, what+"/") {
			return "", false
		}
		return path.Base(what) + strings.TrimPrefix(name, what), true
	}
	var wanted []Entry
	var size int64
	for _, e := range g.Entries {
		if _, ok := place(e.Path); ok {
			wanted = append(wanted, e)
			size += e.Size
		}
	}
	if len(wanted) == 0 {
		for _, l := range g.Left {
			if what == l || strings.HasPrefix(what, l+"/") {
				return "", fmt.Errorf("%s was left out of the grave, because it can be rebuilt", l)
			}
		}
		return "", fmt.Errorf("there is no %s in that grave", what)
	}
	final := filepath.Join(into, path.Base(what))
	if _, err := os.Lstat(final); err == nil {
		return "", fmt.Errorf("%s already exists, so nothing was taken out", final)
	}
	tmp, err := os.MkdirTemp(into, ".graveyard-exhume-*")
	if err != nil {
		return "", err
	}
	defer remove(tmp)
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := extract(s.archive(g.ID), root, s.stage("Exhuming", size), place); err != nil {
		return "", err
	}
	for i := len(wanted) - 1; i >= 0; i-- { // deepest first, to keep folder dates
		e := wanted[i]
		to, _ := place(e.Path)
		to = filepath.FromSlash(to)
		if e.Mode.IsRegular() {
			sum, _, err := hashFile(filepath.Join(tmp, to), nil)
			if err != nil || sum != e.Sum {
				return "", fmt.Errorf("%s does not match what was buried, so nothing was taken out", e.Path)
			}
		}
		if e.Mode&os.ModeSymlink != 0 {
			continue
		}
		if err := root.Chmod(to, e.Mode.Perm()); err != nil {
			return "", err
		}
		_ = root.Chtimes(to, e.Time, e.Time)
	}
	// Windows won't rename out of a folder that is still open.
	if err := root.Close(); err != nil {
		return "", err
	}
	return final, os.Rename(filepath.Join(tmp, path.Base(what)), final)
}

// Peek reads small files out of a grave without restoring anything. It also
// returns the commits git logged in the folder.
func (s *Store) Peek(g *Grave, want func(name string) bool) (map[string][]byte, []scan.Commit, error) {
	docs, err := s.gather(g, "Listening", func(e Entry) bool {
		return e.Path == headLog || e.Size <= 1<<20 && !strings.HasPrefix(e.Path, ".git/") && want(e.Path)
	})
	log := docs[headLog]
	delete(docs, headLog)
	return docs, commitsIn(bytes.NewReader(log)), err
}
