package cli

import (
	"strings"
	"testing"

	"github.com/hokid/pins/internal/store"
)

func TestWatch_NeedsASessionOutsideAnAgentIntegrationAndRefusesUnknownOnes(t *testing.T) {
	h := newHarness(t)

	bare := h.run("watch")
	unknown := h.run("watch", "-s", "aardvark")

	if bare.code != 2 || !strings.Contains(bare.stderr, "-s <session ID>") {
		t.Errorf("pins watch outside an agent integration: exit %d, stderr %q", bare.code, bare.stderr)
	}
	if unknown.code != 1 || !strings.Contains(unknown.stderr, "unknown session") {
		t.Errorf("pins watch -s aardvark: exit %d, stderr %q", unknown.code, unknown.stderr)
	}
}

func TestCountWatchers_CountsOnlyLiveOnesAndForgetsDeadOnes(t *testing.T) {
	h := newHarness(t)
	id := h.session()
	st := store.New(h.pinsHome)
	must(t, st.AddWatcher(id, selfKey(t)))
	must(t, st.AddWatcher(id, "1-0"))

	n := countWatchers(st, id)

	if n != 1 {
		t.Errorf("countWatchers = %d, want 1: only this live process", n)
	}
	if left, err := st.Watchers(id); err != nil || len(left) != 1 {
		t.Errorf("watchers after counting = %q, want the dead one forgotten", left)
	}
}
