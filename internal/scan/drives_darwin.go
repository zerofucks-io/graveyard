package scan

import (
	"os/exec"
	"strings"
)

// Drives returns the local drives worth scanning and every mount point.
func Drives() (roots, mounts []string) {
	roots = []string{"/"}
	out, err := exec.Command("mount").Output()
	if err != nil {
		return roots, nil
	}
	for _, line := range strings.Split(string(out), "\n") {
		_, rest, ok := strings.Cut(line, " on ")
		i := strings.LastIndex(rest, " (")
		if !ok || i < 0 {
			continue
		}
		point, opts := rest[:i], rest[i:]
		mounts = append(mounts, point)
		if !strings.HasPrefix(point, "/Volumes/") || !strings.Contains(opts, "local") || strings.Contains(opts, "read-only") {
			continue
		}
		info, err := exec.Command("diskutil", "info", point).Output()
		text := strings.Join(strings.Fields(string(info)), " ")
		if err == nil && !strings.Contains(text, "Removable Media: Removable") && !strings.Contains(text, "Protocol: Disk Image") {
			roots = append(roots, point)
		}
	}
	return roots, mounts
}
