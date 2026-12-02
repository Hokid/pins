// Package watch is pins watch: it prints what the human does in the TUI, one line per action, for an agent or anyone
// else following a session.
package watch

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/hokid/pins/internal/session"
	"github.com/hokid/pins/internal/store"
)

// Watcher follows the events of a set of sessions and records itself on each, so the TUI knows a message would
// reach someone.
type Watcher struct {
	st       *store.Store
	follow   func() []string  // the sessions to follow right now
	self     string           // this process's key, recorded on each followed session
	offsets  map[string]int64 // where each followed session's events were read up to
	recorded map[string]bool  // followed sessions this watcher is recorded on
	gone     map[string]bool  // sessions reported deleted, never followed again
}

// ForAgent returns a watcher for the sessions linked to agent, an agent process.
func ForAgent(st *store.Store, agent, self string) *Watcher {
	var linked []string
	return newWatcher(st, self, func() []string {
		// A failed read keeps the last list: an empty one would leave every session and miss its events until the
		// next read.
		if now, err := st.Linked(agent); err == nil {
			linked = now
		}
		return linked
	})
}

// ForSessions returns a watcher for the given sessions, for anyone who runs pins watch -s.
func ForSessions(st *store.Store, sessions []string, self string) *Watcher {
	return newWatcher(st, self, func() []string { return sessions })
}

func newWatcher(st *store.Store, self string, follow func() []string) *Watcher {
	return &Watcher{
		st: st, follow: follow, self: self,
		offsets: map[string]int64{}, recorded: map[string]bool{}, gone: map[string]bool{},
	}
}

// Step checks once for new events and returns one line per human action.
func (w *Watcher) Step() []string {
	wanted := w.follow()
	for id := range w.offsets {
		if !slices.Contains(wanted, id) {
			w.leave(id)
		}
	}
	var lines []string
	for _, id := range wanted {
		if w.gone[id] {
			continue
		}
		sess, err := session.Open(w.st, id)
		if errors.Is(err, store.ErrUnknownSession) {
			if _, followed := w.offsets[id]; followed {
				lines = append(lines, fmt.Sprintf("%s: session deleted by the user", id))
				w.gone[id] = true
				w.leave(id)
			}
			continue
		}
		if err != nil {
			continue
		}
		since, followed := w.offsets[id]
		if !followed {
			// Only what happens from now on is news: earlier actions were before anyone could have cared.
			since = -1
		}
		events, next, err := sess.Events(since)
		if err != nil {
			continue
		}
		// Retried on every check until it works: without the record, the TUI counts no watcher and sends no messages.
		if !w.recorded[id] {
			w.recorded[id] = w.st.AddWatcher(id, w.self) == nil
		}
		w.offsets[id] = next
		for _, e := range events {
			lines = append(lines, describe(id, e))
		}
	}
	return lines
}

func (w *Watcher) leave(id string) {
	delete(w.offsets, id)
	delete(w.recorded, id)
	w.st.RemoveWatcher(id, w.self)
}

// describe words an event for the agent. The further lines of a message, and an edit's diff, are indented so they
// read as part of it.
func describe(id string, e store.Event) string {
	text := strings.ReplaceAll(e.Text, "\n", "\n  ")
	switch {
	case e.Kind == store.EventMessage:
		return fmt.Sprintf("%s: message from the user about %s: %s", id, pinList(e.Nums), text)
	case e.Kind == store.EventEdited:
		return fmt.Sprintf("%s: %s edited by the user:\n  %s", id, pinList(e.Nums), text)
	case e.Text != "":
		return fmt.Sprintf("%s: %s %s by the user, with a message: %s", id, pinList(e.Nums), e.Kind, text)
	}
	return fmt.Sprintf("%s: %s %s by the user", id, pinList(e.Nums), e.Kind)
}

func pinList(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(parts, ", ")
}

// interval is how often the watcher checks, matching the TUI's refresh.
const interval = 250 * time.Millisecond

// Run checks every interval and prints what Step finds. It returns only when out can't be written to, which means
// its reader has ended: an agent may never restart a watcher that exits, so errors elsewhere are left for the next
// check.
func (w *Watcher) Run(out io.Writer) error {
	for {
		for _, line := range w.Step() {
			if _, err := fmt.Fprintln(out, line); err != nil {
				return err
			}
		}
		time.Sleep(interval)
	}
}
