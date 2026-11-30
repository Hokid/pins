package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/hokid/pins/internal/proc"
)

// result is what one pins invocation produced.
type result struct {
	stdout, stderr string
	code           int
}

// harness runs pins against a throwaway store.
type harness struct {
	t        *testing.T
	pinsHome string // the pins data directory (PINS_HOME)
	userHome string // HOME, where agents keep their settings
	stdin    string
	tty      bool
	vars     map[string]string // extra environment variables
	execs    [][]string        // external commands pins ran
	execErr  error             // what every external command returns
	agent    string            // key of the agent process pins runs under, if any
}

func newHarness(t *testing.T) *harness {
	return &harness{t: t, pinsHome: t.TempDir(), userHome: t.TempDir()}
}

// must stops the test when a setup step fails.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// selfKey is this test process's key: a live process, for code that forgets the records of ended ones.
func selfKey(t *testing.T) string {
	t.Helper()
	info, err := proc.Lookup(os.Getpid())
	must(t, err)
	return info.Key().String()
}

func (h *harness) run(args ...string) result {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	env := Env{
		Stdin:  strings.NewReader(h.stdin),
		Stdout: &stdout,
		Stderr: &stderr,
		Getenv: func(k string) string {
			if v, ok := h.vars[k]; ok {
				return v
			}
			return map[string]string{"PINS_HOME": h.pinsHome, "HOME": h.userHome}[k]
		},
		IsTerminal: h.tty,
		Exec: func(name string, args ...string) ([]byte, error) {
			h.execs = append(h.execs, append([]string{name}, args...))
			return nil, h.execErr
		},
		Executable: "/opt/pins/bin/pins",
		Agent:      func() (string, bool) { return h.agent, h.agent != "" },
	}
	code := Run(args, env)
	return result{stdout.String(), stderr.String(), code}
}

// ok fails the test unless r succeeded, and returns its stdout.
func (h *harness) ok(args ...string) string {
	h.t.Helper()
	r := h.run(args...)
	if r.code != 0 {
		h.t.Fatalf("pins %s: exit %d, stderr %q", strings.Join(args, " "), r.code, r.stderr)
	}
	return r.stdout
}

// session creates a session and returns its ID.
func (h *harness) session() string {
	h.t.Helper()
	return strings.TrimSpace(h.ok("new"))
}

func TestNew_CreatesASessionThatListsNoPins(t *testing.T) {
	h := newHarness(t)

	id := h.session()

	if id == "" || strings.ContainsAny(id, " \n") {
		t.Fatalf("new printed %q, want one session ID", id)
	}
	if got := h.ok("ls", "-s", id); got != "No open pins.\n" {
		t.Errorf("ls = %q, want %q", got, "No open pins.\n")
	}
}

func TestAdd_PrintsThePinNumberAndLsShowsFirstLines(t *testing.T) {
	h := newHarness(t)
	id := h.session()

	first := h.ok("add", "-s", id, "Which database?")
	second := h.ok("add", "-s", id, "Approve the schema\n\n- users\n- orders")

	if first != "#1\n" || second != "#2\n" {
		t.Errorf("add printed %q, %q, want %q, %q", first, second, "#1\n", "#2\n")
	}
	want := "#1 Which database?\n#2 Approve the schema\n"
	if got := h.ok("ls", "-s", id); got != want {
		t.Errorf("ls = %q, want %q", got, want)
	}
}

func TestAdd_TakesTextFromArgsOrStdinTrimmed(t *testing.T) {
	h := newHarness(t)
	id := h.session()

	h.ok("add", "-s", id, "  joined", "from args  ")
	h.stdin = "\n  From stdin\nsecond line\n\n"
	h.ok("add", "-s", id)

	want := "#1 joined from args\n#2 From stdin\n"
	if got := h.ok("ls", "-s", id); got != want {
		t.Errorf("ls = %q, want %q", got, want)
	}
}

func TestAdd_RejectsEmptyText(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.stdin = " \n\t\n"

	for _, args := range [][]string{{"add", "-s", id, "  "}, {"add", "-s", id}} {
		if r := h.run(args...); r.code != 1 || !strings.Contains(r.stderr, "empty") {
			t.Errorf("pins %v: exit %d, stderr %q, want exit 1 about empty text", args, r.code, r.stderr)
		}
	}
	if got := h.ok("ls", "-s", id); got != "No open pins.\n" {
		t.Errorf("ls = %q, want no pins", got)
	}
}

func TestLs_CutsFirstLinesLongerThan80Characters(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.ok("add", "-s", id, strings.Repeat("a", 80))
	h.ok("add", "-s", id, strings.Repeat("é", 81))

	want := "#1 " + strings.Repeat("a", 80) + "\n#2 " + strings.Repeat("é", 80) + "…\n"
	if got := h.ok("ls", "-s", id); got != want {
		t.Errorf("ls = %q, want %q", got, want)
	}
}

func TestResolve_ReportsEachPinAndAcceptsHashNumbers(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	for _, text := range []string{"one", "two", "three"} {
		h.ok("add", "-s", id, text)
	}

	first := h.ok("resolve", "-s", id, "1", "#2")
	again := h.ok("resolve", "-s", id, "#1")

	if first != "#1 resolved\n#2 resolved\n" {
		t.Errorf("resolve 1 #2 = %q", first)
	}
	if again != "#1 already resolved\n" {
		t.Errorf("resolve #1 again = %q", again)
	}
	if got := h.ok("ls", "-s", id); got != "#3 three\n" {
		t.Errorf("ls = %q, want only #3", got)
	}
}

func TestResolve_ResolvesTheValidNumbersAndFailsOnTheRest(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.ok("add", "-s", id, "one")

	r := h.run("resolve", "-s", id, "9", "1", "abc")

	if r.code != 1 {
		t.Errorf("exit code = %d, want 1", r.code)
	}
	if r.stdout != "#1 resolved\n" {
		t.Errorf("stdout = %q, want %q", r.stdout, "#1 resolved\n")
	}
	if !strings.Contains(r.stderr, "#9") || !strings.Contains(r.stderr, `"abc"`) {
		t.Errorf("stderr = %q, want errors for #9 and \"abc\"", r.stderr)
	}
}

func TestResolve_WithoutNumbersIsAUsageError(t *testing.T) {
	h := newHarness(t)

	if r := h.run("resolve", "-s", h.session()); r.code != 2 {
		t.Errorf("exit code = %d, want 2", r.code)
	}
}

func TestSessionCommands_RejectUnknownSessionAndMissingFlag(t *testing.T) {
	h := newHarness(t)
	for _, cmd := range [][]string{{"add", "x"}, {"ls"}, {"resolve", "1"}} {
		withUnknown := append([]string{cmd[0], "-s", "zucchini"}, cmd[1:]...)
		if r := h.run(withUnknown...); r.code != 1 || !strings.Contains(r.stderr, "unknown session") {
			t.Errorf("pins %v: exit %d, stderr %q, want exit 1 about unknown session", withUnknown, r.code, r.stderr)
		}
		if r := h.run(cmd...); r.code != 2 || !strings.Contains(r.stderr, "-s <session ID> is required") {
			t.Errorf("pins %v: exit %d, stderr %q, want exit 2 about missing -s", cmd, r.code, r.stderr)
		}
	}
}

// twoSessions creates two sessions holding three open pins in total.
func (h *harness) twoSessions() (string, string) {
	a, b := h.session(), h.session()
	h.ok("add", "-s", a, "one")
	h.ok("add", "-s", b, "two")
	h.ok("add", "-s", b, "three")
	return a, b
}

// gone reports whether the session no longer exists.
func (h *harness) gone(id string) bool {
	return strings.Contains(h.run("ls", "-s", id).stderr, "unknown session")
}

func TestPurge_WithoutTerminalOrYesRefusesAndKeepsSessions(t *testing.T) {
	h := newHarness(t)
	a, _ := h.twoSessions()

	r := h.run("purge")

	if r.code != 1 || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("exit %d, stderr %q, want exit 1 pointing to --yes", r.code, r.stderr)
	}
	if h.gone(a) {
		t.Error("purge deleted sessions without confirmation")
	}
}

func TestPurge_WithYesDeletesEverySession(t *testing.T) {
	h := newHarness(t)
	a, b := h.twoSessions()

	out := h.ok("purge", "--yes")

	if out != "Deleted 2 sessions.\n" {
		t.Errorf("stdout = %q", out)
	}
	if !h.gone(a) || !h.gone(b) {
		t.Error("purge --yes left sessions behind")
	}
}

func TestPurge_InTerminalAsksWithCountsAndDeletesOnlyOnYes(t *testing.T) {
	h := newHarness(t)
	h.tty = true
	a, _ := h.twoSessions()

	h.stdin = "n\n"
	declined := h.run("purge")
	if h.gone(a) {
		t.Fatal("purge deleted sessions after the answer n")
	}
	h.stdin = "y\n"
	accepted := h.run("purge")

	if !strings.Contains(declined.stderr, "Delete all 2 sessions (3 open pins)? [y/N]") {
		t.Errorf("prompt = %q", declined.stderr)
	}
	if declined.code != 0 || declined.stdout != "Nothing deleted.\n" {
		t.Errorf("after n: exit %d, stdout %q", declined.code, declined.stdout)
	}
	if accepted.code != 0 || !h.gone(a) {
		t.Errorf("after y: exit %d, session still there: %v", accepted.code, !h.gone(a))
	}
}

func TestPurge_WithNoSessionsSaysSo(t *testing.T) {
	if out := newHarness(t).ok("purge"); out != "No sessions to delete.\n" {
		t.Errorf("stdout = %q", out)
	}
}

func TestUnwritableDataDirectory_PointsToPinsInstall(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	h := newHarness(t)
	if err := os.Chmod(h.pinsHome, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(h.pinsHome, 0o700) })

	r := h.run("new")

	if r.code != 1 {
		t.Errorf("exit code = %d, want 1", r.code)
	}
	for _, want := range []string{"data directory " + h.pinsHome + " is not writable", "pins install --agent"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", r.stderr, want)
		}
	}
}

func TestTUI_WithoutTerminalRefusesAndCreatesNoSession(t *testing.T) {
	h := newHarness(t)

	r := h.run()

	if r.code != 1 || !strings.Contains(r.stderr, "needs a terminal") {
		t.Errorf("exit %d, stderr %q, want exit 1 about needing a terminal", r.code, r.stderr)
	}
	if out := h.ok("purge", "--yes"); out != "No sessions to delete.\n" {
		t.Errorf("a session was created: purge said %q", out)
	}
}

func TestTUI_UnknownSessionFailsBeforeOpening(t *testing.T) {
	h := newHarness(t)
	h.tty = true

	r := h.run("-s", "zucchini")

	if r.code != 1 || !strings.Contains(r.stderr, "unknown session") {
		t.Errorf("exit %d, stderr %q, want exit 1 about unknown session", r.code, r.stderr)
	}
}

func TestRun_UnknownCommandNamesItAndPointsToHelpWithExit2(t *testing.T) {
	r := newHarness(t).run("bogus")

	if r.code != 2 {
		t.Errorf("exit code = %d, want 2", r.code)
	}
	if want := "pins: unknown command \"bogus\"\nRun 'pins help' for usage.\n"; r.stderr != want {
		t.Errorf("stderr = %q, want %q", r.stderr, want)
	}
	if r.stdout != "" {
		t.Errorf("stdout = %q, want empty", r.stdout)
	}
}

func TestRun_HelpPrintsUsageToStdout(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		r := newHarness(t).run(arg)

		if r.code != 0 {
			t.Errorf("%s: exit code = %d, want 0", arg, r.code)
		}
		for _, section := range []string{"Getting started:", "Usage:", "Commands:", "Flags:", "Examples:"} {
			if !strings.Contains(r.stdout, "\n"+section+"\n") {
				t.Errorf("%s: stdout lacks the %s section:\n%s", arg, section, r.stdout)
			}
		}
	}
}

func TestEdit_ReplacesThePinsTextFromArgsOrStdin(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.ok("add", "-s", id, "Which database?")
	h.ok("add", "-s", id, "Approve the schema")

	fromArgs := h.ok("edit", "-s", id, "1", "Which database:", "Postgres or SQLite?")
	h.stdin = "\n  Approve the new schema\n- users\n"
	fromStdin := h.ok("edit", "-s", id, "#2")

	if fromArgs != "#1 edited\n" || fromStdin != "#2 edited\n" {
		t.Errorf("edit printed %q, %q, want %q, %q", fromArgs, fromStdin, "#1 edited\n", "#2 edited\n")
	}
	want := "#1 Which database: Postgres or SQLite?\n#2 Approve the new schema\n"
	if got := h.ok("ls", "-s", id); got != want {
		t.Errorf("ls = %q, want %q", got, want)
	}
}

func TestEdit_FailsOnAResolvedPinOrEmptyText(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.ok("add", "-s", id, "one")
	h.ok("add", "-s", id, "two")
	h.ok("resolve", "-s", id, "1")

	resolved := h.run("edit", "-s", id, "1", "one again")
	empty := h.run("edit", "-s", id, "2", "  ")

	if resolved.code != 1 || resolved.stderr != "pins: #1 is already resolved\n" {
		t.Errorf("edit of a resolved pin: exit %d, stderr %q", resolved.code, resolved.stderr)
	}
	if empty.code != 1 || !strings.Contains(empty.stderr, "empty") {
		t.Errorf("edit with empty text: exit %d, stderr %q", empty.code, empty.stderr)
	}
	if got := h.ok("ls", "-s", id); got != "#2 two\n" {
		t.Errorf("ls = %q, want #2 unchanged and #1 still resolved", got)
	}
}

func TestEdit_WithoutAValidPinNumberIsAUsageError(t *testing.T) {
	h := newHarness(t)
	id := h.session()

	for _, args := range [][]string{{"edit", "-s", id}, {"edit", "-s", id, "abc", "text"}} {
		if r := h.run(args...); r.code != 2 || !strings.Contains(r.stderr, "Run 'pins help'") {
			t.Errorf("pins %v: exit %d, stderr %q, want a usage error", args, r.code, r.stderr)
		}
	}
}
