package store

import (
	"errors"
	"slices"
	"sync"
	"testing"
)

// newSession returns a store in a temp dir and a fresh session in it.
func newSession(t *testing.T) (*Store, string) {
	t.Helper()
	s := New(t.TempDir())
	id, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	return s, id
}

// must stops the test when a setup step fails.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// mustAdd pins text and returns its number.
func mustAdd(t *testing.T, s *Store, id, text string) int {
	t.Helper()
	n, err := s.Add(id, text)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// mustList returns the session's open pins.
func mustList(t *testing.T, s *Store, id string) []Pin {
	t.Helper()
	pins, err := s.List(id)
	if err != nil {
		t.Fatal(err)
	}
	return pins
}

func TestAdd_NumbersPinsFromOneAndListsThemOldestFirst(t *testing.T) {
	s, id := newSession(t)

	n1 := mustAdd(t, s, id, "first")
	n2 := mustAdd(t, s, id, "second\n\n- with a list")

	if n1 != 1 || n2 != 2 {
		t.Errorf("Add numbers = %d, %d, want 1, 2", n1, n2)
	}
	want := []Pin{{N: 1, Text: "first"}, {N: 2, Text: "second\n\n- with a list"}}
	if got := mustList(t, s, id); !slices.Equal(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
}

func TestResolve_RemovesThePinReturningItsTextAndNeverReusesItsNumber(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	mustAdd(t, s, id, "two")

	text, wasOpen, err := s.Resolve(id, 2)
	if err != nil {
		t.Fatal(err)
	}
	n := mustAdd(t, s, id, "three")

	if !wasOpen || text != "two" {
		t.Errorf("Resolve(2) = %q, %v; want its text and the pin reported as open", text, wasOpen)
	}
	if n != 3 {
		t.Errorf("Add after resolving #2 = %d, want 3", n)
	}
	want := []Pin{{N: 1, Text: "one"}, {N: 3, Text: "three"}}
	if got := mustList(t, s, id); !slices.Equal(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
}

func TestResolve_SucceedsOnAnAlreadyResolvedPin(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	if _, _, err := s.Resolve(id, 1); err != nil {
		t.Fatal(err)
	}

	_, wasOpen, err := s.Resolve(id, 1)

	if err != nil {
		t.Fatalf("second Resolve(1) error = %v, want nil", err)
	}
	if wasOpen {
		t.Error("second Resolve(1) reported the pin as open")
	}
}

func TestResolve_RejectsANumberNeverHandedOut(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")

	for _, n := range []int{2, 0, -1} {
		if _, _, err := s.Resolve(id, n); !errors.Is(err, ErrNoSuchPin) {
			t.Errorf("Resolve(%d) error = %v, want ErrNoSuchPin", n, err)
		}
	}
}

func TestAdd_ConcurrentWritersGetDistinctNumbers(t *testing.T) {
	root := t.TempDir()
	id, err := New(root).NewSession()
	if err != nil {
		t.Fatal(err)
	}
	const writers = 50

	// Each writer gets its own Store, as separate `pins add` processes would.
	var wg sync.WaitGroup
	numbers := make([]int, writers)
	for i := range writers {
		wg.Go(func() {
			n, err := New(root).Add(id, "x")
			if err != nil {
				t.Error(err)
			}
			numbers[i] = n
		})
	}
	wg.Wait()

	slices.Sort(numbers)
	for i, n := range numbers {
		if n != i+1 {
			t.Fatalf("numbers = %v, want 1..%d each once", numbers, writers)
		}
	}
}

func TestRestore_BringsBackAResolvedPinUnderItsNumber(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	mustAdd(t, s, id, "two")
	if _, _, err := s.Resolve(id, 1); err != nil {
		t.Fatal(err)
	}

	if err := s.Restore(id, Pin{N: 1, Text: "one"}); err != nil {
		t.Fatal(err)
	}

	want := []Pin{{N: 1, Text: "one"}, {N: 2, Text: "two"}}
	if got := mustList(t, s, id); !slices.Equal(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
}

func TestRestore_RejectsANumberNeverHandedOut(t *testing.T) {
	s, id := newSession(t)

	if err := s.Restore(id, Pin{N: 1, Text: "x"}); !errors.Is(err, ErrNoSuchPin) {
		t.Errorf("Restore(#1) error = %v, want ErrNoSuchPin", err)
	}
}

func TestSettings_AreRememberedAcrossStoreHandles(t *testing.T) {
	root := t.TempDir()
	before, err := New(root).LoadSettings()
	if err != nil {
		t.Fatal(err)
	}

	if err := New(root).SaveSettings(Settings{Bell: true}); err != nil {
		t.Fatal(err)
	}
	after, err := New(root).LoadSettings()
	if err != nil {
		t.Fatal(err)
	}

	if before.Bell {
		t.Error("bell is on before anything was saved, want off")
	}
	if !after.Bell {
		t.Error("bell is off after saving it on")
	}
}

func TestUnknownSession_IsRejected(t *testing.T) {
	s, _ := newSession(t)
	ops := map[string]func(id string) error{
		"Add":     func(id string) error { _, err := s.Add(id, "x"); return err },
		"List":    func(id string) error { _, err := s.List(id); return err },
		"Resolve": func(id string) error { _, _, err := s.Resolve(id, 1); return err },
	}
	// "zucchini" is a valid session ID with no session; the others are not session IDs at all.
	for _, id := range []string{"zucchini", "../escape", ""} {
		for name, op := range ops {
			if err := op(id); !errors.Is(err, ErrUnknownSession) {
				t.Errorf("%s(%q) error = %v, want ErrUnknownSession", name, id, err)
			}
		}
	}
}

// picks returns a random source that yields the given indexes in order.
func picks(idx ...int) func(int) int {
	return func(int) int {
		i := idx[0]
		idx = idx[1:]
		return i
	}
}

func TestNewSession_DrawsItsIDFromTheWordList(t *testing.T) {
	s := New(t.TempDir(), WithPick(picks(0)))

	id, err := s.NewSession()

	if err != nil {
		t.Fatal(err)
	}
	if id != "aardvark" {
		t.Errorf("NewSession() = %q, want %q", id, "aardvark")
	}
}

func TestNewSession_RedrawsAnIDAlreadyTaken(t *testing.T) {
	s := New(t.TempDir(), WithPick(picks(0, 0, 1)))
	if _, err := s.NewSession(); err != nil {
		t.Fatal(err)
	}

	id, err := s.NewSession()

	if err != nil {
		t.Fatal(err)
	}
	if id != "abandoned" {
		t.Errorf("NewSession() = %q, want %q", id, "abandoned")
	}
}

func TestEdit_ReplacesTheTextOfAnOpenPinUnderItsNumber(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	mustAdd(t, s, id, "two")

	must(t, s.Edit(id, 1, "one, revised"))

	want := []Pin{{N: 1, Text: "one, revised"}, {N: 2, Text: "two"}}
	if got := mustList(t, s, id); !slices.Equal(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
}

func TestEdit_RefusesAResolvedPinAndLeavesItResolved(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	if _, _, err := s.Resolve(id, 1); err != nil {
		t.Fatal(err)
	}

	err := s.Edit(id, 1, "back again?")

	if !errors.Is(err, ErrResolved) || err.Error() != "#1 is already resolved" {
		t.Errorf("Edit(1) error = %v, want %q", err, "#1 is already resolved")
	}
	if got := mustList(t, s, id); len(got) != 0 {
		t.Errorf("List() = %v, want the pin still resolved", got)
	}
}

func TestEditIf_ReplacesTheTextWhileThePinStillHoldsWhatTheCallerRead(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "- [ ] one")

	must(t, s.EditIf(id, 1, "- [ ] one", "- [x] one"))

	if got := mustList(t, s, id); !slices.Equal(got, []Pin{{N: 1, Text: "- [x] one"}}) {
		t.Errorf("List() = %v, want the new text", got)
	}
}

func TestEditIf_RefusesAndKeepsAChangeMadeSinceTheCallerRead(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "- [ ] one")
	must(t, s.Edit(id, 1, "- [ ] one\n- [ ] two"))

	err := s.EditIf(id, 1, "- [ ] one", "- [x] one")

	if !errors.Is(err, ErrChanged) || err.Error() != "#1 changed in the meantime" {
		t.Errorf("EditIf(1) error = %v, want %q", err, "#1 changed in the meantime")
	}
	if got := mustList(t, s, id); !slices.Equal(got, []Pin{{N: 1, Text: "- [ ] one\n- [ ] two"}}) {
		t.Errorf("List() = %v, want the other edit kept", got)
	}
}

func TestEditIf_RefusesAResolvedPin(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")
	if _, _, err := s.Resolve(id, 1); err != nil {
		t.Fatal(err)
	}

	if err := s.EditIf(id, 1, "one", "two"); !errors.Is(err, ErrResolved) {
		t.Errorf("EditIf(1) error = %v, want ErrResolved", err)
	}
}

func TestEdit_RejectsANumberNeverHandedOut(t *testing.T) {
	s, id := newSession(t)
	mustAdd(t, s, id, "one")

	if err := s.Edit(id, 2, "two"); !errors.Is(err, ErrNoSuchPin) {
		t.Errorf("Edit(2) error = %v, want ErrNoSuchPin", err)
	}
}
