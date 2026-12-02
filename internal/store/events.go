package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Event is one action the human took in the TUI: resolving pins, restoring them, editing one, or sending the agent a
// message about them. Resolving can carry a message too; an edit's text is the change as a unified diff.
type Event struct {
	Kind EventKind `json:"kind"`
	Nums []int     `json:"nums"`
	Text string    `json:"text,omitempty"`
}

// EventKind says what the human did; its value is the past-tense verb or noun that describes it.
type EventKind string

const (
	EventResolved EventKind = "resolved"
	EventRestored EventKind = "restored"
	EventMessage  EventKind = "message"
	EventEdited   EventKind = "edited"
)

func (e Event) String() string {
	parts := []string{string(e.Kind)}
	for _, n := range e.Nums {
		parts = append(parts, strconv.Itoa(n))
	}
	s := strings.Join(parts, " ")
	if e.Text != "" {
		s += ": " + e.Text
	}
	return s
}

const eventsFile = "events"

// AppendEvent records a human action in the session's events file.
func (s *Store) AppendEvent(id string, e Event) error {
	dir, err := s.sessionPath(id)
	if err != nil {
		return err
	}
	unlock, err := lockSession(dir)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(filepath.Join(dir, eventsFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// One JSON object per line: a message may hold newlines and any other character.
	line, err := json.Marshal(e)
	if err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Events returns the events recorded after byte offset since, and the offset to continue from. A negative since
// returns no events, only the current end, for a reader that wants what comes next.
func (s *Store) Events(id string, since int64) ([]Event, int64, error) {
	dir, err := s.sessionPath(id)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(filepath.Join(dir, eventsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if since < 0 || since > info.Size() {
		return nil, info.Size(), nil
	}
	data, err := io.ReadAll(io.NewSectionReader(f, since, info.Size()-since))
	if err != nil {
		return nil, 0, err
	}
	// A line without its newline is still being written; it is read next time.
	complete := data[:bytes.LastIndexByte(data, '\n')+1]
	var events []Event
	for line := range bytes.Lines(complete) {
		var e Event
		if json.Unmarshal(line, &e) == nil && e.Kind != "" {
			events = append(events, e)
		}
	}
	return events, since + int64(len(complete)), nil
}
