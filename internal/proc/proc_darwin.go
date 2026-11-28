package proc

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// Lookup asks the kernel for a process's details.
func Lookup(pid int) (Info, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return Info{}, err
	}
	if k.Proc.P_pid != int32(pid) {
		return Info{}, fmt.Errorf("no process %d", pid)
	}
	name := make([]byte, 0, len(k.Proc.P_comm))
	for _, c := range k.Proc.P_comm {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	start := k.Proc.P_starttime
	info := Info{
		PID:   pid,
		PPID:  int(k.Eproc.Ppid),
		Name:  string(name),
		Start: fmt.Sprintf("%d.%06d", start.Sec, start.Usec),
	}
	// The kernel's short name needn't be the name the program was started as (a link, an interpreter), so the
	// arguments are read too, as on Linux.
	if buf, err := unix.SysctlRaw("kern.procargs2", pid); err == nil {
		info.Args = parseProcArgs(buf)
	}
	return info, nil
}
