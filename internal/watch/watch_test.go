package watch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/store"
)

const (
	agent = "4242-17"
	self  = "4243-18" // the watcher's own process key
)

// must stops the test when a setup step fails.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newSession(t *testing.T, st *store.Store) string {
	t.Helper()
	id, err := st.NewSession()
	must(t, err)
	return id
}

func watchers(t *testing.T, st *store.Store, id string) []string {
	t.Helper()
	keys, err := st.Watchers(id)
	must(t, err)
	return keys
}

func TestStep_ReportsOnlyTheUsersActionsAfterItFirstSeesASession(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventResolved, Nums: []int{1}}))
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)

	first := w.Step()
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventResolved, Nums: []int{2, 3}}))
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventRestored, Nums: []int{3}}))
	second := w.Step()
	third := w.Step()

	if len(first) != 0 {
		t.Errorf("first step reported %q, want nothing from before it started", first)
	}
	want := []string{
		id + ": #2, #3 resolved by the user",
		id + ": #3 restored by the user",
	}
	if !slices.Equal(second, want) {
		t.Errorf("second step = %q, want %q", second, want)
	}
	if len(third) != 0 {
		t.Errorf("third step repeated %q", third)
	}
}

func TestStep_PicksUpSessionsLinkedLaterAndIgnoresOtherAgents(t *testing.T) {
	st := store.New(t.TempDir())
	mine := newSession(t, st)
	theirs := newSession(t, st)
	must(t, st.Link("9999-1", theirs))
	w := ForAgent(st, agent, self)
	w.Step()

	must(t, st.Link(agent, mine))
	w.Step()
	must(t, st.AppendEvent(mine, store.Event{Kind: store.EventResolved, Nums: []int{1}}))
	must(t, st.AppendEvent(theirs, store.Event{Kind: store.EventResolved, Nums: []int{1}}))
	got := w.Step()

	if want := []string{mine + ": #1 resolved by the user"}; !slices.Equal(got, want) {
		t.Errorf("Step = %q, want %q", got, want)
	}
}

func TestStep_ReportsADeletedSessionOnceThenDropsIt(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)
	w.Step()

	must(t, st.Delete(id))
	got := w.Step()
	again := w.Step()

	if want := []string{id + ": session deleted by the user"}; !slices.Equal(got, want) {
		t.Errorf("Step after delete = %q, want %q", got, want)
	}
	if len(again) != 0 {
		t.Errorf("deleted session reported again: %q", again)
	}
}

func TestStep_WatchesMemorySessionsThroughTheirTUI(t *testing.T) {
	st := store.New(t.TempDir())
	m, err := memory.Start(st, "")
	if err != nil {
		t.Fatal(err)
	}
	must(t, st.Link(agent, m.ID()))
	w := ForAgent(st, agent, self)
	w.Step()

	must(t, m.Record(store.Event{Kind: store.EventResolved, Nums: []int{4}}))
	got := w.Step()
	m.Close()
	closed := w.Step()

	if want := []string{m.ID() + ": #4 resolved by the user"}; !slices.Equal(got, want) {
		t.Errorf("Step = %q, want %q", got, want)
	}
	if want := []string{m.ID() + ": session deleted by the user"}; !slices.Equal(closed, want) {
		t.Errorf("Step after the TUI quit = %q, want %q", closed, want)
	}
}

func TestStep_PassesOnTheUsersMessageWithEachLineIndented(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)
	w.Step()

	must(t, st.AppendEvent(id, store.Event{Kind: store.EventMessage, Nums: []int{2, 3}, Text: "Postgres.\nWe already run it."}))
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventResolved, Nums: []int{4}, Text: "Approved"}))
	got := w.Step()

	want := []string{
		id + ": message from the user about #2, #3: Postgres.\n  We already run it.",
		id + ": #4 resolved by the user, with a message: Approved",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Step = %q, want %q", got, want)
	}
}

func TestStep_PassesOnTheUsersEditAsAnIndentedDiff(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)
	w.Step()

	diff := "@@ -3,2 +3,2 @@\n - [ ] add email\n-- [ ] drop legacy\n+- [x] drop legacy"
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventEdited, Nums: []int{3}, Text: diff}))
	got := w.Step()

	want := []string{id + ": #3 edited by the user:\n  @@ -3,2 +3,2 @@\n   - [ ] add email\n  -- [ ] drop legacy\n  +- [x] drop legacy"}
	if !slices.Equal(got, want) {
		t.Errorf("Step = %q, want %q", got, want)
	}
}

func TestStep_RecordsItselfOnEachSessionItFollowsAndLeavesWhenUnlinked(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)

	w.Step()
	recorded := watchers(t, st, id)
	must(t, st.ClearLinks(agent))
	w.Step()
	after := watchers(t, st, id)

	if !slices.Equal(recorded, []string{self}) {
		t.Errorf("watchers while following = %q, want %q", recorded, self)
	}
	if len(after) != 0 {
		t.Errorf("watchers after the session was unlinked = %q, want none", after)
	}
}

func TestStep_LeavesASessionThatWasDeleted(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)
	w.Step()

	must(t, st.Delete(id))
	w.Step()

	if got := watchers(t, st, id); len(got) != 0 {
		t.Errorf("watchers of a deleted session = %q, want none", got)
	}
}

func TestStep_FollowsTheSessionsItWasGivenWithoutAnyAgent(t *testing.T) {
	st := store.New(t.TempDir())
	id := newSession(t, st)
	w := ForSessions(st, []string{id}, self)
	w.Step()

	must(t, st.AppendEvent(id, store.Event{Kind: store.EventResolved, Nums: []int{1}}))
	got := w.Step()

	if want := []string{id + ": #1 resolved by the user"}; !slices.Equal(got, want) {
		t.Errorf("Step = %q, want %q", got, want)
	}
	if recorded := watchers(t, st, id); !slices.Equal(recorded, []string{self}) {
		t.Errorf("watchers = %q, want %q", recorded, self)
	}
}

func TestStep_KeepsFollowingItsSessionsWhenTheirListCantBeRead(t *testing.T) {
	root := t.TempDir()
	st := store.New(root)
	id := newSession(t, st)
	must(t, st.Link(agent, id))
	w := ForAgent(st, agent, self)
	w.Step()

	// A directory where the agent's list of sessions should be makes reading the list fail.
	links := filepath.Join(root, "agents", agent)
	must(t, os.Rename(links, links+".saved"))
	must(t, os.Mkdir(links, 0o700))
	must(t, st.AppendEvent(id, store.Event{Kind: store.EventResolved, Nums: []int{1}}))
	got := w.Step()

	if want := []string{id + ": #1 resolved by the user"}; !slices.Equal(got, want) {
		t.Errorf("Step while the list can't be read = %q, want %q", got, want)
	}
	if recorded := watchers(t, st, id); !slices.Equal(recorded, []string{self}) {
		t.Errorf("watchers while the list can't be read = %q, want %q", recorded, self)
	}
}

func TestStep_RecordsItselfOnceRecordingWorksAgain(t *testing.T) {
	root := t.TempDir()
	st := store.New(root)
	id := newSession(t, st)
	// A file where the session's watcher records go makes recording fail.
	blocker := filepath.Join(root, "watchers", id)
	must(t, os.MkdirAll(filepath.Dir(blocker), 0o700))
	must(t, os.WriteFile(blocker, nil, 0o600))
	w := ForSessions(st, []string{id}, self)
	w.Step()

	must(t, os.Remove(blocker))
	w.Step()

	if recorded := watchers(t, st, id); !slices.Equal(recorded, []string{self}) {
		t.Errorf("watchers after recording works again = %q, want %q", recorded, self)
	}
}
