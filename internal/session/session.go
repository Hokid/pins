// Package session finds a pins session by its ID, whether it lives on disk or in a running memory TUI.
package session

import (
	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/store"
)

// Session is one pins session as agents use it.
type Session interface {
	Add(text string) (int, error)
	List() ([]store.Pin, error)
	Edit(n int, text string) error
	Resolve(n int) (text string, wasOpen bool, err error)
	Events(since int64) ([]store.Event, int64, error)
}

// Open finds session id on disk or in a running memory TUI, so agent commands need no mode flag.
func Open(st *store.Store, id string) (Session, error) {
	if st.Exists(id) {
		return st.Session(id), nil
	}
	if store.IsSessionID(id) && st.SocketAlive(id) {
		return memory.Dial(st, id), nil
	}
	return nil, store.UnknownSession(id)
}
