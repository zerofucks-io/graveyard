package scan

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var dataFS = map[string]bool{"ext2": true, "ext3": true, "ext4": true, "btrfs": true, "xfs": true, "f2fs": true,
	"zfs": true, "jfs": true, "bcachefs": true, "ntfs": true, "ntfs3": true, "fuseblk": true, "vfat": true,
	"exfat": true, "overlay": true}

// unescape decodes the octal escapes used in mountinfo, such as \040.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func removable(devno string) bool {
	p, err := filepath.EvalSymlinks("/sys/dev/block/" + devno)
	if err != nil {
		return false
	}
	for _, f := range []string{filepath.Join(p, "removable"), filepath.Join(filepath.Dir(p), "removable")} {
		if b, err := os.ReadFile(f); err == nil {
			return strings.TrimSpace(string(b)) == "1"
		}
	}
	return false
}

// Drives returns the local drives worth scanning and every mount point.
func Drives() (roots, mounts []string) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		home, _ := os.UserHomeDir()
		return []string{home}, nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		left, right, ok := strings.Cut(sc.Text(), " - ")
		a, b := strings.Fields(left), strings.Fields(right)
		if !ok || len(a) < 6 || len(b) < 1 {
			continue
		}
		point := unescape(a[4])
		mounts = append(mounts, point)
		readonly := strings.HasPrefix(a[5]+",", "ro,")
		system := point != "/" && (within(point, "/boot") || within(point, "/var") || within(point, "/snap") ||
			within(point, "/run") && !within(point, "/run/media") || within(point, "/tmp"))
		// overlay is only a real drive when it is the root, as on live systems.
		if point == "/" || dataFS[b[0]] && b[0] != "overlay" && !readonly && !system && !removable(a[2]) {
			roots = append(roots, point)
		}
	}
	return roots, mounts
}
