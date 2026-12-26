package inuse

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Processes of other users can't be read without root and are not checked.
func processes(s *Snapshot) {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		s.Failed = append(s.Failed, "could not list processes")
		return
	}
	for _, e := range procs {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		base := filepath.Join("/proc", e.Name())
		cmd, _ := os.ReadFile(base + "/cmdline")
		args := strings.Split(strings.TrimRight(string(cmd), "\x00"), "\x00")
		name := filepath.Base(args[0])
		why := "a running program uses it (" + name + ", pid " + e.Name() + ")"
		for _, a := range args {
			if _, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(v, "/") {
				a = v
			}
			s.ref(a, why)
		}
		for _, link := range []string{"/cwd", "/exe"} {
			if t, err := os.Readlink(base + link); err == nil {
				s.ref(t, why)
			}
		}
		fds, _ := os.ReadDir(base + "/fd")
		for _, fd := range fds {
			if t, err := os.Readlink(base + "/fd/" + fd.Name()); err == nil {
				s.ref(t, why)
			}
		}
		maps, _ := os.ReadFile(base + "/maps")
		for _, line := range strings.Split(string(maps), "\n") {
			if i := strings.IndexByte(line, '/'); i >= 0 {
				s.ref(line[i:], why)
			}
		}
	}
}

func startup(s *Snapshot, home string) {
	for _, d := range []string{"/etc/systemd/system", "/etc/systemd/user", filepath.Join(home, ".config/systemd/user")} {
		for _, p := range []string{"*.service", "*.timer", "*.mount", "*.service.d/*.conf"} {
			s.files(filepath.Join(d, p), "the service")
		}
	}
	s.files("/etc/cron.d/*", "the cron file")
	s.files(filepath.Join(home, ".config/autostart/*.desktop"), "the login item")
	s.files(filepath.Join(home, ".local/share/applications/*.desktop"), "the app shortcut")
	s.files(filepath.Join(home, "Desktop/*.desktop"), "the desktop shortcut")
	if _, err := exec.LookPath("crontab"); err == nil {
		out, _ := exec.Command("crontab", "-l").Output() // fails when there is none
		s.texts = append(s.texts, text{"your crontab mentions it", string(out)})
	}
}
