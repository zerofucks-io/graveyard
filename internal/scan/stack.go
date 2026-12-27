package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// languages maps a file extension to the language it is written in.
var languages = map[string]string{
	".go": "Go", ".rs": "Rust", ".py": "Python", ".ipynb": "Jupyter",
	".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "JavaScript",
	".ts": "TypeScript", ".tsx": "TypeScript", ".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin",
	".scala": "Scala", ".groovy": "Groovy", ".clj": "Clojure", ".cljs": "Clojure",
	".c": "C", ".h": "C", ".cpp": "C++", ".cc": "C++", ".cxx": "C++", ".hpp": "C++",
	".cs": "C#", ".fs": "F#", ".vb": "Visual Basic", ".swift": "Swift", ".m": "Objective-C",
	".rb": "Ruby", ".php": "PHP", ".pl": "Perl", ".lua": "Lua", ".r": "R", ".jl": "Julia",
	".dart": "Dart", ".ex": "Elixir", ".exs": "Elixir", ".erl": "Erlang", ".hs": "Haskell",
	".ml": "OCaml", ".nim": "Nim", ".zig": "Zig", ".cr": "Crystal", ".d": "D",
	".elm": "Elm", ".sol": "Solidity", ".v": "Verilog", ".vhd": "VHDL", ".asm": "Assembly", ".s": "Assembly",
	".sh": "Shell", ".bash": "Shell", ".zsh": "Shell", ".ps1": "PowerShell",
	".sql": "SQL", ".tf": "Terraform", ".nix": "Nix", ".gd": "GDScript", ".f90": "Fortran",
	".html": "HTML", ".css": "CSS", ".scss": "CSS", ".vue": "Vue", ".svelte": "Svelte",
}

// markup only names a stack when nothing else does.
var markup = map[string]bool{"HTML": true, "CSS": true, "Shell": true}

var frameworks = map[string]string{
	"next": "Next.js", "react": "React", "vue": "Vue", "svelte": "Svelte", "@angular/core": "Angular",
	"express": "Express", "@nestjs/core": "NestJS", "electron": "Electron", "@tauri-apps/api": "Tauri",
	"react-native": "React Native", "astro": "Astro",
}

var pyFrameworks = []struct{ key, name string }{
	{"django", "Django"}, {"fastapi", "FastAPI"}, {"flask", "Flask"}, {"torch", "PyTorch"}, {"streamlit", "Streamlit"},
}

// Stack describes the top languages of a project, then its main framework.
func Stack(dir string, files []string) []string {
	return append(Languages(files), framework(dir)...)
}

// Languages returns the two most used languages, leaving out installed packages.
func Languages(files []string) []string {
	count := map[string]int{}
files:
	for _, f := range files {
		for _, part := range strings.Split(strings.ToLower(f), "/") {
			if skipNames[part] != "" {
				continue files
			}
		}
		if l := languages[strings.ToLower(filepath.Ext(f))]; l != "" {
			count[l]++
		}
	}
	var real []string
	for l := range count {
		if !markup[l] {
			real = append(real, l)
		}
	}
	if len(real) == 0 {
		for l := range count {
			real = append(real, l)
		}
	}
	sort.Slice(real, func(i, j int) bool {
		if count[real[i]] != count[real[j]] {
			return count[real[i]] > count[real[j]]
		}
		return real[i] < real[j]
	})
	if len(real) > 2 {
		real = real[:2]
	}
	return real
}

func framework(dir string) []string {
	var pkg struct {
		Dependencies, DevDependencies map[string]string
	}
	if b, err := readSmall(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(b, &pkg) == nil {
		var found []string
		for dep, name := range frameworks {
			if pkg.Dependencies[dep] != "" || pkg.DevDependencies[dep] != "" {
				found = append(found, name)
			}
		}
		sort.Strings(found)
		if len(found) > 0 {
			return found[:1]
		}
	}
	for _, f := range []string{"pyproject.toml", "requirements.txt"} {
		if b, err := readSmall(filepath.Join(dir, f)); err == nil {
			text := strings.ToLower(string(b))
			for _, fw := range pyFrameworks {
				if strings.Contains(text, fw.key) {
					return []string{fw.name}
				}
			}
		}
	}
	return nil
}

func readSmall(p string) ([]byte, error) {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, os.ErrInvalid
	}
	return os.ReadFile(p)
}
