package store

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

const month = 30 * 24 * time.Hour

// age backdates a session's last change by d.
func age(t *testing.T, s *Store, id string, d time.Duration) {
	t.Helper()
	then := time.Now().Add(-d)
	if err := os.Chtimes(s.sessionDir(id), then, then); err != nil {
		t.Fatal(err)
	}
}

func mustStale(t *testing.T, s *Store) []SessionSummary {
	t.Helper()
	stale, err := s.Stale(month)
	if err != nil {
		t.Fatal(err)
	}
	return stale
}

func TestStale_ListsSessionsIdleLongerThanMaxAgeWithOpenCounts(t *testing.T) {
	s, old := newSession(t)
	mustAdd(t, s, old, "one")
	mustAdd(t, s, old, "two")
	age(t, s, old, month+time.Hour)
	fresh, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, fresh, "new")

	want := []SessionSummary{{ID: old, OpenPins: 2}}
	if got := mustStale(t, s); !slices.Equal(got, want) {
		t.Errorf("Stale() = %v, want %v", got, want)
	}
}

func TestPostpone_RestartsTheIdleClock(t *testing.T) {
	s, id := newSession(t)
	age(t, s, id, month+time.Hour)

	if err := s.Postpone(id); err != nil {
		t.Fatal(err)
	}

	if got := mustStale(t, s); len(got) != 0 {
		t.Errorf("Stale() after Postpone = %v, want none", got)
	}
}

func TestDelete_RemovesOnlyTheGivenSessions(t *testing.T) {
	s, gone := newSession(t)
	kept, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Delete(gone); err != nil {
		t.Fatal(err)
	}

	if _, err := s.List(gone); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("List(deleted) error = %v, want ErrUnknownSession", err)
	}
	if _, err := s.List(kept); err != nil {
		t.Errorf("List(kept) error = %v, want nil", err)
	}
}

func TestPurge_RemovesEverySession(t *testing.T) {
	s, a := newSession(t)
	b, err := s.NewSession()
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Purge(); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{a, b} {
		if _, err := s.List(id); !errors.Is(err, ErrUnknownSession) {
			t.Errorf("List(%q) after Purge error = %v, want ErrUnknownSession", id, err)
		}
	}
}

func TestPurge_SucceedsOnAnEmptyStore(t *testing.T) {
	if err := New(t.TempDir()).Purge(); err != nil {
		t.Errorf("Purge() error = %v, want nil", err)
	}
}

func TestSessions_ListsEverySessionWithOpenCounts(t *testing.T) {
	s := New(t.TempDir(), WithPick(picks(0, 1)))
	a, err := s.NewSession()
	must(t, err)
	b, err := s.NewSession()
	must(t, err)
	mustAdd(t, s, b, "one")
	mustAdd(t, s, b, "two")
	age(t, s, b, month+time.Hour)

	got, err := s.Sessions()

	if err != nil {
		t.Fatal(err)
	}
	want := []SessionSummary{{ID: a, OpenPins: 0}, {ID: b, OpenPins: 2}}
	if !slices.Equal(got, want) {
		t.Errorf("Sessions() = %v, want %v", got, want)
	}
}

func TestStale_IsEmptyWithoutAnySessions(t *testing.T) {
	s := New(t.TempDir())

	if got := mustStale(t, s); len(got) != 0 {
		t.Errorf("Stale() = %v, want none", got)
	}
}
