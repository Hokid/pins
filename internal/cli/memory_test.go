package cli

import (
	"strings"
	"testing"

	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/store"
)

// memorySession starts a memory session the way a TUI holds one, in this process.
func (h *harness) memorySession() *memory.Session {
	h.t.Helper()
	s, err := memory.Start(store.New(h.pinsHome), "")
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { s.Close() })
	return s
}

func TestSessionCommands_ReachAMemorySessionByIDAlone(t *testing.T) {
	h := newHarness(t)
	s := h.memorySession()

	added := h.ok("add", "-s", s.ID(), "Which database?")
	edited := h.ok("edit", "-s", s.ID(), "1", "Which database: Postgres?")
	listed := h.ok("ls", "-s", s.ID())
	resolved := h.ok("resolve", "-s", s.ID(), "1")
	editResolved := h.run("edit", "-s", s.ID(), "1", "again")

	if added != "#1\n" || edited != "#1 edited\n" || listed != "#1 Which database: Postgres?\n" ||
		resolved != "#1 resolved\n" {
		t.Errorf("add, edit, ls, resolve printed %q, %q, %q, %q", added, edited, listed, resolved)
	}
	if editResolved.code != 1 || editResolved.stderr != "pins: #1 is already resolved\n" {
		t.Errorf("edit of a resolved pin: exit %d, stderr %q", editResolved.code, editResolved.stderr)
	}
	if held, _ := s.List(); len(held) != 0 {
		t.Errorf("the TUI still holds %v after resolve", held)
	}
}

func TestSessionCommands_FailOnAMemorySessionWhoseTUIQuit(t *testing.T) {
	h := newHarness(t)
	s := h.memorySession()
	id := s.ID()
	s.Close()

	r := h.run("add", "-s", id, "hello")

	if r.code != 1 || !strings.Contains(r.stderr, "unknown session") {
		t.Errorf("add to a closed memory session: exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestResolve_ByAnAgentIsNotRecordedAsTheUsers(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	h.ok("add", "-s", id, "one")

	h.ok("resolve", "-s", id, "1")

	events, _, err := store.New(h.pinsHome).Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Errorf("events after an agent's resolve = %v, want none", events)
	}
}

func TestTUI_MemoryRefusesAnIDInUseBeforeOpening(t *testing.T) {
	h := newHarness(t)
	h.tty = true
	disk := h.session()

	taken := h.run("--memory", "-s", disk)
	invalid := h.run("--memory", "-s", "xyzzy")

	if taken.code != 1 || !strings.Contains(taken.stderr, "already exists") {
		t.Errorf("pins --memory -s <disk session>: exit %d, stderr %q", taken.code, taken.stderr)
	}
	if invalid.code != 1 || !strings.Contains(invalid.stderr, "isn't a valid session ID") {
		t.Errorf("pins --memory -s xyzzy: exit %d, stderr %q", invalid.code, invalid.stderr)
	}
}

func TestTUI_MemoryWithoutTerminalRefusesAndHoldsNoSession(t *testing.T) {
	h := newHarness(t)

	r := h.run("--memory")

	if r.code != 1 || !strings.Contains(r.stderr, "needs a terminal") {
		t.Errorf("pins --memory without a terminal: exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestTUI_OnAMemorySessionHeldElsewhereSaysWhereItsPinsAre(t *testing.T) {
	h := newHarness(t)
	h.tty = true
	s := h.memorySession()

	r := h.run("-s", s.ID())

	if r.code != 1 || !strings.Contains(r.stderr, "is a memory session") {
		t.Errorf("pins -s <memory session>: exit %d, stderr %q", r.code, r.stderr)
	}
}
