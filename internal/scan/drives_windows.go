package scan

import "golang.org/x/sys/windows"

// Drives returns the fixed local drives. Pendrives and network shares are left out.
func Drives() (roots, mounts []string) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, nil
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err == nil && windows.GetDriveType(p) == windows.DRIVE_FIXED {
			roots = append(roots, root)
		}
	}
	return roots, nil
}
