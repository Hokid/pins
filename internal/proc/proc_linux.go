package proc

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Lookup reads a process's details from /proc.
func Lookup(pid int) (Info, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return Info{}, err
	}
	// The name sits in parentheses and may itself contain spaces or parentheses, so fields count from the last ')'.
	s := string(stat)
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return Info{}, fmt.Errorf("unexpected /proc/%d/stat", pid)
	}
	fields := strings.Fields(s[end+1:])
	// Fields after the name start at field 3 (state); field 4 is the parent, field 22 the start time.
	if len(fields) < 20 {
		return Info{}, fmt.Errorf("unexpected /proc/%d/stat", pid)
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return Info{}, err
	}
	info := Info{PID: pid, PPID: ppid, Name: s[open+1 : end], Start: fields[19]}
	if cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		info.Args = strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	}
	return info, nil
}
