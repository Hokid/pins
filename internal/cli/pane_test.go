package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hokid/pins/internal/store"
)

func inTmux(h *harness) {
	h.vars = map[string]string{"TMUX": "/tmp/tmux-1000/default,1,0", "TMUX_PANE": "%3"}
}

func TestPane_InTmuxOpensASplitOnANewSessionAndPrintsItsID(t *testing.T) {
	h := newHarness(t)
	inTmux(h)

	out := h.ok("pane")

	id := strings.SplitN(out, "\n", 2)[0]
	if !store.New(h.pinsHome).Exists(id) {
		t.Fatalf("pane printed %q, which is no session", out)
	}
	want := []string{"tmux", "split-window", "-h", "-t", "%3", "'/opt/pins/bin/pins' -s " + id}
	if len(h.execs) != 1 || !slices.Equal(h.execs[0], want) {
		t.Errorf("ran %q, want %q", h.execs, want)
	}
	if !strings.Contains(out, "Opened") {
		t.Errorf("output = %q, want it to say the pane opened", out)
	}
}

func TestPane_OpensAnExistingSessionOrAMemorySession(t *testing.T) {
	h := newHarness(t)
	inTmux(h)
	id := h.session()

	existing := h.ok("pane", "-s", id)
	mem := h.ok("pane", "--memory")

	memID := strings.SplitN(mem, "\n", 2)[0]
	if !strings.HasPrefix(existing, id+"\n") || !strings.HasSuffix(h.execs[0][5], "-s "+id) {
		t.Errorf("pane -s %s printed %q and ran %q", id, existing, h.execs[0])
	}
	if !strings.HasSuffix(h.execs[1][5], "-s "+memID+" --memory") {
		t.Errorf("pane --memory ran %q, want the TUI started with -s %s --memory", h.execs[1], memID)
	}
	if store.New(h.pinsHome).Exists(memID) {
		t.Errorf("pane --memory created disk session %q", memID)
	}
}

func TestPane_OutsideTmuxOrWhenTmuxFailsPrintsTheCommandForTheUser(t *testing.T) {
	outside := newHarness(t)
	failing := newHarness(t)
	inTmux(failing)
	failing.execErr = errors.New("no server running")

	a := outside.ok("pane")
	b := failing.ok("pane", "--memory")

	idA := strings.SplitN(a, "\n", 2)[0]
	idB := strings.SplitN(b, "\n", 2)[0]
	if len(outside.execs) != 0 || !strings.Contains(a, "pins -s "+idA+"\n") {
		t.Errorf("outside tmux: ran %q, printed %q; want no tmux and the command to run", outside.execs, a)
	}
	if !strings.Contains(b, "pins -s "+idB+" --memory\n") {
		t.Errorf("tmux failing: printed %q, want the memory command to run", b)
	}
}

func TestPane_RefusesAnUnknownOrTakenSessionWithoutRunningTmux(t *testing.T) {
	h := newHarness(t)
	inTmux(h)
	disk := h.session()

	unknown := h.run("pane", "-s", "aardvark")
	taken := h.run("pane", "-s", disk, "--memory")

	if unknown.code != 1 || !strings.Contains(unknown.stderr, "unknown session") {
		t.Errorf("pane -s aardvark: exit %d, stderr %q", unknown.code, unknown.stderr)
	}
	if taken.code != 1 || !strings.Contains(taken.stderr, "already exists") {
		t.Errorf("pane -s <disk> --memory: exit %d, stderr %q", taken.code, taken.stderr)
	}
	if len(h.execs) != 0 {
		t.Errorf("ran %q for refused sessions", h.execs)
	}
}
