package scan

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Folder names that are never entered, wherever they are.
var skipNames = map[string]string{
	"node_modules": "dependencies", "site-packages": "installed packages", "__pycache__": "cache",
	"venv": "virtualenv", "snap": "snap packages", "flatpak": "flatpak packages",
	"anaconda3": "installed tool", "miniconda3": "installed tool", "miniforge3": "installed tool",
	"linuxbrew": "installed tool", "homebrew": "installed tool", "steamapps": "game library",
	"lost+found": "system", "$recycle.bin": "trash", "system volume information": "system",
	"android-sdk": "installed SDK", "toolchains": "installed SDK",
	"dropbox": "cloud sync", "onedrive": "cloud sync", "google drive": "cloud sync",
}

// System folders, relative to the root of a drive that holds an OS.
var unixSystem = []string{"bin", "boot", "dev", "etc", "lib", "lib32", "lib64", "libx32", "opt", "proc",
	"root", "run", "sbin", "snap", "sys", "tmp", "usr", "var"}
var macSystem = []string{"Applications", "Library", "System", "private", "cores", "usr", "bin", "sbin", "opt", "etc", "tmp", "var", "Volumes"}
var winSystem = []string{"Windows", "Program Files", "Program Files (x86)", "ProgramData", "Recovery", "PerfLogs", "MSOCache"}

// systemDirs lists the OS folders under one drive root. It also recognises
// another operating system installed on a second drive.
func systemDirs(root string) []string {
	has := func(names ...string) bool {
		for _, n := range names {
			if _, err := os.Lstat(filepath.Join(root, n)); err != nil {
				return false
			}
		}
		return true
	}
	var names []string
	switch {
	case runtime.GOOS == "darwin" && root == "/":
		names = macSystem
	case runtime.GOOS == "linux" && root == "/", has("etc", "usr"):
		names = unixSystem
	}
	if runtime.GOOS == "windows" || has("Windows", "Program Files") {
		names = append(names, winSystem...)
	}
	if has("System", "Library", "Applications") {
		names = append(names, macSystem...)
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, filepath.Join(root, n))
	}
	return out
}

// installedByContent recognises applications and SDKs by what is inside them.
func installedByContent(dir string, names map[string]bool) string {
	for n := range names {
		if strings.HasSuffix(n, ".asar") || n == "resources.pak" || n == "chrome_100_percent.pak" || n == "unins000.exe" {
			return "installed application"
		}
	}
	for _, n := range []string{"conda-meta", "emsdk_env.sh", ".vcpkg-root", "pyvenv.cfg"} {
		if names[n] {
			return "installed tool"
		}
	}
	if names["resources"] {
		if m, _ := filepath.Glob(filepath.Join(dir, "resources", "*.asar")); len(m) > 0 {
			return "installed application"
		}
		if _, err := os.Stat(filepath.Join(dir, "resources", "app", "package.json")); err == nil {
			return "installed application"
		}
	}
	if names["platform-tools"] || names["cmdline-tools"] || names["build-tools"] && names["platforms"] {
		return "installed SDK"
	}
	if names["source.properties"] && names["package.xml"] {
		return "installed SDK"
	}
	if names["bin"] {
		for _, sdk := range []string{"flutter", "flutter.bat"} {
			if _, err := os.Stat(filepath.Join(dir, "bin", sdk)); err == nil {
				return "installed SDK"
			}
		}
	}
	if strings.HasSuffix(strings.ToLower(dir), ".app") {
		return "application bundle"
	}
	return ""
}

// toolDirs finds folders that tools announce through variables such as
// ANDROID_HOME, JAVA_HOME or VCPKG_ROOT.
func toolDirs(home string) map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		k = strings.ToUpper(k)
		if !strings.HasSuffix(k, "_HOME") && !strings.HasSuffix(k, "_ROOT") && !strings.HasSuffix(k, "_SDK") {
			continue
		}
		if v = filepath.Clean(v); filepath.IsAbs(v) && !within(home, v) {
			out[v] = "installed tool ($" + k + ")"
		}
	}
	return out
}

// skipDir says why a folder must not be entered, or "" if it may be.
func skipDir(path, name, home string) string {
	lower := strings.ToLower(name)
	if why := skipNames[lower]; why != "" {
		return why
	}
	if strings.HasSuffix(name, ".graveyard-doomed") {
		return "interrupted burial"
	}
	if strings.HasPrefix(name, ".") {
		return "hidden folder"
	}
	if strings.HasSuffix(lower, ".app") {
		return "application bundle"
	}
	if strings.HasSuffix(filepath.ToSlash(path), "/go/pkg") {
		return "package cache"
	}
	if home != "" && filepath.Dir(path) == home {
		if runtime.GOOS == "darwin" && name == "Library" || runtime.GOOS == "windows" && name == "AppData" {
			return "application data"
		}
	}
	return ""
}
