package scan

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// packaged returns which of the folders belong to the OS package manager.
// (Homebrew, snap, flatpak and macOS apps are already excluded by location.)
func packaged(dirs []string) map[string]bool {
	want := map[string]bool{}
	for _, d := range dirs {
		want[d] = true
	}
	found := map[string]bool{}
	if runtime.GOOS != "linux" || len(dirs) == 0 {
		return found
	}
	lists, _ := filepath.Glob("/var/lib/dpkg/info/*.list")
	for _, list := range lists {
		f, err := os.Open(list)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if want[sc.Text()] {
				found[sc.Text()] = true
			}
		}
		f.Close()
	}
	if _, err := exec.LookPath("rpm"); err == nil && len(lists) == 0 {
		for _, d := range dirs {
			out, err := exec.Command("rpm", "-qf", d).Output()
			if err == nil && !strings.Contains(string(out), "not owned") {
				found[d] = true
			}
		}
	}
	return found
}
