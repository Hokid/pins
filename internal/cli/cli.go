// Package cli implements the pins command line.
package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"

	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/session"
	"github.com/hokid/pins/internal/store"
	"github.com/hokid/pins/internal/tui"
)

// Env is the outside world a pins invocation talks to.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	// IsTerminal reports whether stdin is an interactive terminal, i.e. a person can answer a prompt.
	IsTerminal bool
	// Exec runs an external program, such as tmux or an agent's command, and returns its combined output.
	Exec func(name string, args ...string) ([]byte, error)
	// Executable is the path of the running pins binary, for commands that start pins again.
	Executable string
	// Agent names the agent process this one runs under (see AgentKey); ok is false outside an agent integration.
	Agent func() (key string, ok bool)
}

const usage = `pins - don't lose track of what matters while you work with a coding agent

Your agent pins its questions, approvals and notes to a TUI in a separate
terminal window or pane. There you resolve each pin once it's dealt with, or
send the agent a message back.

Getting started:
  1. Run 'pins install --agent <agent>' once. It gives your agent the pins
     skill: instructions that tell it when to pin and how.
  2. In a conversation, ask your agent to use pins. It creates a session and
     tells you its session ID.
  3. Open that session in another pane: pins -s <id>. In tmux, you can ask
     the agent to open the pane for you instead.

  From then on, the agent pins each question, approval and note as its own
  pin and cites its number in the chat, like #3. Resolve each pin in the TUI
  once it's dealt with, or tell the agent "#3 is done". To keep working in a
  session you already have open, give the agent its session ID.

  Only the claude setup is tested. The codex and gemini setups are untested
  and more limited: no watcher follows the session for them, so the agent
  isn't told what you do in the TUI. Messages and ticked checkboxes can't
  reach it, and it learns which pins you resolved only when it lists them.

Usage:
  pins [-s <id>] [--memory]    Open the TUI
  pins <command> [arguments]

Commands:
  new                          Create a session and print its ID
  add -s <id> [text]           Pin text; reads stdin when no text is given
  edit -s <id> <n> [text]      Replace the text of pin n; reads stdin when no text is given
  ls -s <id>                   List open pins
  resolve -s <id> <n>...       Resolve pins by number (3 or #3)
  pane [-s <id>] [--memory]    Open the TUI in a new tmux pane
  watch -s <id>...             Print what you do in the TUI, one line per action
  check --skill <version>      Check that an agent's skill matches this version of pins
  purge [--yes]                Delete all sessions
  install --agent <agent>      Set up pins for an agent: claude, codex or gemini
  uninstall --agent <agent>    Remove pins from an agent
  update [--yes]               Update agent setups after upgrading pins
  version                      Print the pins version and the skill version
  help                         Show this help

Flags:
  -s <id>       Use an existing session
  --memory      Keep the session in memory only; it's deleted when the TUI closes
  --yes         Skip the confirmation question (purge, install, uninstall, update)
  -h, --help    Show this help

Examples:
  # Set up pins for your agent, then ask the agent to use pins
  pins install --agent claude

  # Open the TUI on the session your agent created
  pins -s viewfinder

  # Open the TUI in a new tmux pane, on a session kept in memory only
  pins pane --memory

  # Pin a note, list the open pins, then resolve #2 and #3
  pins add -s viewfinder 'Check the migration before merging'
  pins ls -s viewfinder
  pins resolve -s viewfinder 2 3

  # Follow what you do in the TUI from another terminal
  pins watch -s viewfinder

Agent integrations also run 'pins mcp' and 'pins session-start'; they aren't meant
to be run by hand.
`

// usageHint follows every usage error, instead of the whole help.
const usageHint = "Run 'pins help' for usage.\n"

// command runs one subcommand with its arguments and returns the exit code.
type command func(c *ctx, args []string) int

var commands = map[string]command{
	"new":           runNew,
	"add":           runAdd,
	"edit":          runEdit,
	"ls":            runLs,
	"resolve":       runResolve,
	"purge":         runPurge,
	"install":       runInstall,
	"uninstall":     runUninstall,
	"update":        runUpdate,
	"check":         runCheck,
	"pane":          runPane,
	"watch":         runWatch,
	"session-start": runSessionStart,
	"version":       runVersion,
}

// ctx is what every subcommand works with.
type ctx struct {
	env   Env
	root  string
	store *store.Store
}

// Run executes the pins command line and returns the process exit code.
func Run(args []string, env Env) int {
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "--help":
			fmt.Fprint(env.Stdout, usage)
			return 0
		}
	}
	// No command, or only flags, means the human's TUI.
	cmd, rest := runTUI, args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if cmd = commands[args[0]]; cmd == nil {
			fmt.Fprintf(env.Stderr, "pins: unknown command %q\n%s", args[0], usageHint)
			return 2
		}
		rest = args[1:]
	}
	root, err := store.Root(env.Getenv)
	if err != nil {
		fmt.Fprintf(env.Stderr, "pins: %v\n", err)
		return 1
	}
	c := &ctx{env: env, root: root, store: store.New(root)}
	return cmd(c, rest)
}

func runTUI(c *ctx, args []string) int {
	flags := flag.NewFlagSet("pins", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("s", "", "session")
	inMemory := flags.Bool("memory", false, "memory session")
	if err := flags.Parse(args); err != nil {
		return c.usageError("%v", err)
	}
	if flags.NArg() > 0 {
		return c.usageError("unexpected argument %q", flags.Arg(0))
	}
	// Checked before anything is created: an agent running a bare `pins` must not leave a session behind.
	if !c.env.IsTerminal {
		return c.fail(errors.New("the pins TUI needs a terminal; agents use 'pins new', 'pins add', 'pins ls' and 'pins resolve'"))
	}
	var sess tui.Session
	switch {
	case *inMemory:
		m, err := memory.Start(c.store, *id)
		if err != nil {
			return c.fail(err)
		}
		defer m.Close()
		sess = m
	case *id == "":
		created, err := c.store.NewSession()
		if err != nil {
			return c.fail(err)
		}
		sess = c.store.Session(created)
	case !c.store.Exists(*id) && store.IsSessionID(*id) && c.store.SocketAlive(*id):
		return c.fail(fmt.Errorf("session %q is a memory session: its pins are in the TUI that holds it", *id))
	default:
		if _, err := c.store.List(*id); err != nil {
			return c.fail(err)
		}
		sess = c.store.Session(*id)
	}
	opts := []tui.Option{tui.WithWatchers(func() int { return countWatchers(c.store, sess.ID()) })}
	if notice := c.outdatedNotice(); notice != "" {
		opts = append(opts, tui.WithNotice(notice))
	}
	if err := tui.Run(c.store, sess, c.env.Stdin, c.env.Stdout, opts...); err != nil {
		return c.fail(err)
	}
	return 0
}

// fail reports err and returns the exit code for a failed command.
func (c *ctx) fail(err error) int {
	c.report(err)
	return 1
}

// report prints err without ending the command.
func (c *ctx) report(err error) {
	fmt.Fprintf(c.env.Stderr, "pins: %v\n", err)
	// Sandboxes deny writes outside the project (EACCES/EPERM, or EROFS for a read-only bind mount).
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		fmt.Fprintf(c.env.Stderr, "pins: the data directory %s is not writable; if your agent runs commands in a "+
			"sandbox, run 'pins install --agent <agent>' to allow pins\n", c.root)
	}
}

// usageError reports a misused command and returns the exit code for it.
func (c *ctx) usageError(format string, a ...any) int {
	fmt.Fprintf(c.env.Stderr, "pins: "+format+"\n", a...)
	fmt.Fprint(c.env.Stderr, usageHint)
	return 2
}

// sessionFlags parses the -s flag shared by the session commands and returns the session and remaining arguments.
func (c *ctx) sessionFlags(name string, args []string) (id string, rest []string, code int) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&id, "s", "", "session")
	if err := flags.Parse(args); err != nil {
		return "", nil, c.usageError("%s: %v", name, err)
	}
	if id == "" {
		return "", nil, c.usageError("%s: -s <session ID> is required", name)
	}
	return id, flags.Args(), 0
}

func runNew(c *ctx, args []string) int {
	if len(args) > 0 {
		return c.usageError("new takes no arguments")
	}
	id, err := c.store.NewSession()
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.env.Stdout, id)
	return 0
}

func runLs(c *ctx, args []string) int {
	id, rest, code := c.sessionFlags("ls", args)
	if code != 0 {
		return code
	}
	if len(rest) > 0 {
		return c.usageError("ls takes no arguments besides -s")
	}
	sess, err := session.Open(c.store, id)
	if err != nil {
		return c.fail(err)
	}
	pins, err := sess.List()
	if err != nil {
		return c.fail(err)
	}
	if len(pins) == 0 {
		fmt.Fprintln(c.env.Stdout, "No open pins.")
	}
	for _, p := range pins {
		first, _, _ := strings.Cut(p.Text, "\n")
		fmt.Fprintf(c.env.Stdout, "#%d %s\n", p.N, shorten(first, lsWidth))
	}
	return 0
}

// lsWidth caps each line of ls output: the agent already has the full text, so ls only needs to identify the pin.
const lsWidth = 80

// shorten cuts s to limit characters, marking a cut with "…".
func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}

func runResolve(c *ctx, args []string) int {
	id, rest, code := c.sessionFlags("resolve", args)
	if code != 0 {
		return code
	}
	if len(rest) == 0 {
		return c.usageError("resolve: give at least one pin number")
	}
	sess, err := session.Open(c.store, id)
	if err != nil {
		return c.fail(err)
	}
	failed := false
	for _, arg := range rest {
		n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
		if err != nil {
			c.report(fmt.Errorf("invalid pin number %q", arg))
			failed = true
			continue
		}
		_, wasOpen, err := sess.Resolve(n)
		if errors.Is(err, store.ErrUnknownSession) {
			return c.fail(err)
		}
		if err != nil {
			c.report(err)
			failed = true
			continue
		}
		if wasOpen {
			fmt.Fprintf(c.env.Stdout, "#%d resolved\n", n)
		} else {
			fmt.Fprintf(c.env.Stdout, "#%d already resolved\n", n)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func runPurge(c *ctx, args []string) int {
	flags := flag.NewFlagSet("purge", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	yes := flags.Bool("yes", false, "skip the confirmation")
	if err := flags.Parse(args); err != nil {
		return c.usageError("purge: %v", err)
	}
	if flags.NArg() > 0 {
		return c.usageError("purge takes no arguments besides --yes")
	}
	sessions, err := c.store.Sessions()
	if err != nil {
		return c.fail(err)
	}
	if len(sessions) == 0 {
		fmt.Fprintln(c.env.Stdout, "No sessions to delete.")
		return 0
	}
	open := 0
	for _, s := range sessions {
		open += s.OpenPins
	}
	question := fmt.Sprintf("Delete all %s (%s)?", plural(len(sessions), "session"), plural(open, "open pin"))
	proceed, code := c.confirm("purge", question, *yes)
	if code != 0 {
		return code
	}
	if !proceed {
		fmt.Fprintln(c.env.Stdout, "Nothing deleted.")
		return 0
	}
	if err := c.store.Purge(); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.env.Stdout, "Deleted %s.\n", plural(len(sessions), "session"))
	return 0
}

// confirm asks question unless yes is already given. Without a terminal it refuses instead: nobody could answer,
// and waiting would hang the caller, usually an agent.
func (c *ctx) confirm(name, question string, yes bool) (proceed bool, code int) {
	if yes {
		return true, 0
	}
	if !c.env.IsTerminal {
		return false, c.fail(fmt.Errorf("%s needs confirmation: run it in a terminal, or pass --yes", name))
	}
	fmt.Fprintf(c.env.Stderr, "%s [y/N] ", question)
	answer, _ := bufio.NewReader(c.env.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes", 0
}

// plural formats a count with its noun, e.g. "1 session", "2 sessions".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func runAdd(c *ctx, args []string) int {
	id, rest, code := c.sessionFlags("add", args)
	if code != 0 {
		return code
	}
	text, err := c.pinText(rest)
	if err != nil {
		return c.fail(err)
	}
	sess, err := session.Open(c.store, id)
	if err != nil {
		return c.fail(err)
	}
	n, err := sess.Add(text)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.env.Stdout, "#%d\n", n)
	return 0
}

// pinText is a pin's text from the given arguments, joined with spaces, or from stdin when there are none. Leading
// and trailing whitespace is trimmed, and empty text is an error.
func (c *ctx) pinText(args []string) (string, error) {
	text := strings.Join(args, " ")
	if len(args) == 0 {
		data, err := io.ReadAll(c.env.Stdin)
		if err != nil {
			return "", err
		}
		text = string(data)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("pin text is empty")
	}
	return text, nil
}

func runEdit(c *ctx, args []string) int {
	id, rest, code := c.sessionFlags("edit", args)
	if code != 0 {
		return code
	}
	if len(rest) == 0 {
		return c.usageError("edit: give the pin's number and its new text")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(rest[0], "#"))
	if err != nil {
		return c.usageError("edit: invalid pin number %q", rest[0])
	}
	text, err := c.pinText(rest[1:])
	if err != nil {
		return c.fail(err)
	}
	sess, err := session.Open(c.store, id)
	if err != nil {
		return c.fail(err)
	}
	if err := sess.Edit(n, text); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.env.Stdout, "#%d edited\n", n)
	return 0
}
