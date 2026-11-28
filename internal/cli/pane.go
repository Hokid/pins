package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/hokid/pins/internal/shell"
	"github.com/hokid/pins/internal/store"
)

// runPane opens the TUI in a tmux split next to the agent, or prints the command for the user when it can't.
func runPane(c *ctx, args []string) int {
	flags := flag.NewFlagSet("pane", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("s", "", "session")
	inMemory := flags.Bool("memory", false, "memory session")
	if err := flags.Parse(args); err != nil {
		return c.usageError("pane: %v", err)
	}
	if flags.NArg() > 0 {
		return c.usageError("pane takes no arguments besides -s and --memory")
	}
	sessionID, err := c.paneSession(*id, *inMemory)
	if err != nil {
		return c.fail(err)
	}
	tuiArgs := " -s " + sessionID
	if *inMemory {
		tuiArgs += " --memory"
	}
	fmt.Fprintln(c.env.Stdout, sessionID)
	// tmux hands the command to a shell, so the binary's path is quoted.
	if c.env.Executable != "" && c.splitTmux(shell.Quote(c.env.Executable)+tuiArgs) {
		fmt.Fprintln(c.env.Stdout, "Opened the pins TUI in a new tmux pane.")
		return 0
	}
	fmt.Fprintf(c.env.Stdout, "Couldn't open a tmux pane; ask the user to run this in another terminal:\npins%s\n", tuiArgs)
	return 0
}

// paneSession returns the session the pane will show. A new disk session is created here; a memory session is
// only chosen, since the TUI that holds it creates it.
func (c *ctx) paneSession(id string, inMemory bool) (string, error) {
	switch {
	case inMemory && id == "":
		return c.store.FreeSessionID()
	case inMemory:
		return id, c.store.CheckFreeID(id)
	case id == "":
		return c.store.NewSession()
	case !c.store.Exists(id):
		return "", store.UnknownSession(id)
	}
	return id, nil
}

// splitTmux runs command in a new tmux pane beside the caller's, and reports whether that worked.
func (c *ctx) splitTmux(command string) bool {
	if c.env.Getenv("TMUX") == "" || c.env.Exec == nil {
		return false
	}
	args := []string{"split-window", "-h"}
	// A process without a terminal, like an MCP server, has no current pane of its own: name the agent's.
	if pane := c.env.Getenv("TMUX_PANE"); pane != "" {
		args = append(args, "-t", pane)
	}
	_, err := c.env.Exec("tmux", append(args, command)...)
	return err == nil
}
