package main

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"

	"github.com/hokid/pins/internal/cli"
)

func main() {
	// Left empty when unknown: the commands that start pins again report it.
	exe, _ := os.Executable()
	os.Exit(cli.Run(os.Args[1:], cli.Env{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Getenv:     os.Getenv,
		IsTerminal: isTerminal(os.Stdin),
		Exec: func(name string, args ...string) ([]byte, error) {
			return exec.Command(name, args...).CombinedOutput()
		},
		Executable: exe,
		Agent:      cli.AgentKey,
	}))
}

// isTerminal asks the kernel for f's terminal attributes, which only a terminal has. Checking for a character
// device is not enough: /dev/null is one too.
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), ioctlGetTermios)
	return err == nil
}
