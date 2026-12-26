package inuse

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func processes(s *Snapshot) {
	// lsof exits non-zero when some files can't be read, so judge by output.
	out, err := exec.Command("lsof", "-w", "-n", "-P", "-Fpcn").Output()
	if len(out) == 0 {
		s.Failed = append(s.Failed, "lsof could not list open files: "+errText(err))
		return
	}
	pid, name, self := "", "", strconv.Itoa(os.Getpid())
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid = line[1:]
		case 'c':
			name = line[1:]
		case 'n':
			if pid != self {
				s.ref(line[1:], "a running program uses it ("+name+", pid "+pid+")")
			}
		}
	}
	ps, _ := exec.Command("ps", "-axo", "args=").Output()
	s.texts = append(s.texts, text{"a running program's command line mentions it", string(ps)})
}

func errText(err error) string {
	if err == nil {
		return "no output"
	}
	return err.Error()
}

func startup(s *Snapshot, home string) {
	for _, d := range []string{filepath.Join(home, "Library/LaunchAgents"), "/Library/LaunchAgents", "/Library/LaunchDaemons"} {
		s.files(filepath.Join(d, "*.plist"), "the launch item")
	}
	out, _ := exec.Command("crontab", "-l").Output()
	s.texts = append(s.texts, text{"your crontab mentions it", string(out)})
}
