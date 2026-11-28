// Package proc looks up processes: which agent process a program started for it belongs to, and whether it still
// runs.
package proc

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Info describes a running process.
type Info struct {
	PID, PPID int
	Name      string
	// Start is the process's start time in the OS's own units. With the PID it names a process for good: PIDs get
	// reused, start times don't repeat for the same PID.
	Start string
	Args  []string
}

// Key identifies the process across PID reuse.
func (i Info) Key() Key { return Key{PID: i.PID, Start: i.Start} }

// Key identifies one process across PID reuse.
type Key struct {
	PID   int
	Start string
}

func (k Key) String() string { return fmt.Sprintf("%d-%s", k.PID, k.Start) }

// ParseKey reads a key written by Key.String.
func ParseKey(s string) (Key, bool) {
	pid, start, ok := strings.Cut(s, "-")
	n, err := strconv.Atoi(pid)
	if !ok || err != nil || start == "" {
		return Key{}, false
	}
	return Key{PID: n, Start: start}, true
}

// Alive reports whether the process k names is still running.
func (k Key) Alive() bool {
	info, err := Lookup(k.PID)
	return err == nil && info.Start == k.Start
}

// KeyAlive reports whether s is a key written by Key.String whose process is still running.
func KeyAlive(s string) bool {
	k, ok := ParseKey(s)
	return ok && k.Alive()
}

// Ancestor returns the nearest ancestor of pid that runs a program called name, judged by the process name or the
// base name of its first two arguments (a script started through its interpreter shows the interpreter's name).
func Ancestor(pid int, name string) (Key, error) {
	info, err := Lookup(pid)
	if err != nil {
		return Key{}, err
	}
	for info.PPID > 1 {
		if info, err = Lookup(info.PPID); err != nil {
			return Key{}, err
		}
		if runs(info, name) {
			return info.Key(), nil
		}
	}
	return Key{}, fmt.Errorf("no %s process above this one", name)
}

func runs(info Info, name string) bool {
	if info.Name == name {
		return true
	}
	for _, arg := range info.Args[:min(2, len(info.Args))] {
		if filepath.Base(arg) == name {
			return true
		}
	}
	return false
}
