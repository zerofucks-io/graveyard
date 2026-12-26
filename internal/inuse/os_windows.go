package inuse

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows/registry"
)

// Open files can't be listed here. Windows itself refuses to rename a folder
// that has one, and burial renames before it deletes.
func processes(s *Snapshot) {
	procs, err := process.Processes()
	if err != nil {
		s.Failed = append(s.Failed, "could not list processes: "+err.Error())
		return
	}
	for _, p := range procs {
		if int(p.Pid) == os.Getpid() {
			continue
		}
		name, _ := p.Name()
		why := "a running program uses it (" + name + ", pid " + strconv.Itoa(int(p.Pid)) + ")"
		if exe, err := p.Exe(); err == nil {
			s.ref(exe, why)
		}
		if cwd, err := p.Cwd(); err == nil {
			s.ref(cwd, why)
		}
		if args, err := p.CmdlineSlice(); err == nil {
			for _, a := range args {
				s.ref(a, why)
			}
		}
	}
}

func startup(s *Snapshot, home string) {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			v, _, _ := k.GetStringValue(n)
			s.texts = append(s.texts, text{"the startup entry " + n + " mentions it", fold(v)})
		}
		k.Close()
	}
	s.files(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup\*`), "the startup item")
	out, err := exec.Command("schtasks", "/query", "/xml").Output()
	if err != nil {
		s.Failed = append(s.Failed, "could not list scheduled tasks")
		return
	}
	s.texts = append(s.texts, text{"a scheduled task mentions it", string(out)})
}
