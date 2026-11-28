package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func mustEvents(t *testing.T, s *Store, id string, since int64) ([]Event, int64) {
	t.Helper()
	events, next, err := s.Events(id, since)
	if err != nil {
		t.Fatal(err)
	}
	return events, next
}

func TestEvents_ReturnOnlyWhatWasAppendedSinceTheGivenPoint(t *testing.T) {
	s, id := newSession(t)
	if err := s.AppendEvent(id, Event{Kind: EventResolved, Nums: []int{1}}); err != nil {
		t.Fatal(err)
	}
	_, start := mustEvents(t, s, id, -1)

	for _, e := range []Event{{Kind: EventResolved, Nums: []int{2, 3}}, {Kind: EventRestored, Nums: []int{3}}} {
		if err := s.AppendEvent(id, e); err != nil {
			t.Fatal(err)
		}
	}
	got, next := mustEvents(t, s, id, start)
	again, _ := mustEvents(t, s, id, next)

	want := []Event{{Kind: EventResolved, Nums: []int{2, 3}}, {Kind: EventRestored, Nums: []int{3}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events since the start point = %v, want %v", got, want)
	}
	if len(again) != 0 {
		t.Errorf("events since the end = %v, want none", again)
	}
}

func TestEvents_AreEmptyForASessionWithoutAny(t *testing.T) {
	s, id := newSession(t)

	got, next := mustEvents(t, s, id, 0)

	if len(got) != 0 || next != 0 {
		t.Errorf("Events = %v, %d; want none at 0", got, next)
	}
}

func TestEvents_SkipAHalfWrittenLastLine(t *testing.T) {
	s, id := newSession(t)
	if err := s.AppendEvent(id, Event{Kind: EventResolved, Nums: []int{1}}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(s.sessionDir(id), "events"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"kind":"resolved","nums":[2`); err != nil {
		t.Fatal(err)
	}

	got, next := mustEvents(t, s, id, 0)
	if _, err := f.WriteString(",3]}\n"); err != nil {
		t.Fatal(err)
	}
	must(t, f.Close())
	rest, _ := mustEvents(t, s, id, next)

	if want := []Event{{Kind: EventResolved, Nums: []int{1}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("events with a partial line = %v, want %v", got, want)
	}
	if want := []Event{{Kind: EventResolved, Nums: []int{2, 3}}}; !reflect.DeepEqual(rest, want) {
		t.Errorf("events once the line is complete = %v, want %v", rest, want)
	}
}

func TestEvents_OfAnUnknownSessionFail(t *testing.T) {
	s, _ := newSession(t)

	_, _, err := s.Events("aardvark", 0)

	if !errors.Is(err, ErrUnknownSession) {
		t.Errorf("Events error = %v, want ErrUnknownSession", err)
	}
}

func TestEvents_KeepTheUsersMessageWhateverItContains(t *testing.T) {
	s, id := newSession(t)
	text := "Use \"Postgres\",\nnot SQLite: it's `simpler` for us\n\n- really"

	must(t, s.AppendEvent(id, Event{Kind: EventMessage, Nums: []int{2, 3}, Text: text}))
	must(t, s.AppendEvent(id, Event{Kind: EventResolved, Nums: []int{4}, Text: "done, thanks"}))
	got, _ := mustEvents(t, s, id, 0)

	want := []Event{{Kind: EventMessage, Nums: []int{2, 3}, Text: text}, {Kind: EventResolved, Nums: []int{4}, Text: "done, thanks"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %#v, want %#v", got, want)
	}
}
