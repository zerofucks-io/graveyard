package scan

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Files that can point at a neighbouring project.
var linkFiles = map[string]bool{"package.json": true, "go.mod": true, "go.work": true, "Cargo.toml": true,
	"pyproject.toml": true, "requirements.txt": true, "setup.cfg": true, "pubspec.yaml": true, "Gemfile": true,
	"composer.json": true, "tsconfig.json": true, "pnpm-workspace.yaml": true, "settings.gradle": true,
	"CMakeLists.txt": true, "Makefile": true, "docker-compose.yml": true, "docker-compose.yaml": true,
	"compose.yml": true, "compose.yaml": true, "Package.swift": true, "mix.exs": true}

var pathToken = regexp.MustCompile(`\.\.?/[^\s"'` + "`" + `,;:)\]}]+|(?:[A-Za-z]:)?/[^\s"'` + "`" + `,;:)\]}]+`)

// pointsTo lists paths outside dir that the project's manifests and links use.
func pointsTo(dir string, files []string) []string {
	var out []string
	add := func(p string) {
		if p = filepath.Clean(p); !within(p, dir) {
			out = append(out, p)
		}
	}
	for _, f := range files {
		full := filepath.Join(dir, filepath.FromSlash(f))
		info, err := os.Lstat(full)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if t, err := filepath.EvalSymlinks(full); err == nil {
				add(t)
			}
			continue
		}
		base := filepath.Base(full)
		if !linkFiles[base] && !strings.HasSuffix(base, ".csproj") {
			continue
		}
		b, err := readSmall(full)
		if err != nil {
			continue
		}
		for _, tok := range pathToken.FindAllString(strings.ReplaceAll(string(b), `\`, "/"), -1) {
			p := filepath.FromSlash(tok)
			if !filepath.IsAbs(p) {
				p = filepath.Join(filepath.Dir(full), p)
			}
			add(p)
		}
	}
	// `npm link` and pnpm leave links in node_modules, which git ignores.
	for _, pat := range []string{"node_modules/*", "node_modules/@*/*"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, l := range m {
			if info, err := os.Lstat(l); err == nil && info.Mode()&os.ModeSymlink != 0 {
				if t, err := filepath.EvalSymlinks(l); err == nil {
					add(t)
				}
			}
		}
	}
	return out
}

// neighbours marks projects that another project still points into.
func neighbours(all []*Project) {
	for _, p := range all {
		for _, o := range all {
			if o == p {
				continue
			}
			for _, target := range o.points {
				if within(target, p.Path) {
					p.NeededBy = append(p.NeededBy, o.Name)
					break
				}
			}
		}
	}
}
