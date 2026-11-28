package store

import (
	"fmt"
	"net"
	"path/filepath"
	"time"
)

// SocketPath is where the TUI holding memory session id listens. It sits in the store root rather than a temp dir:
// sandboxed agents can get their own $TMPDIR and would not find it there.
func (s *Store) SocketPath(id string) string { return filepath.Join(s.root, "run", id+".sock") }

// SocketAlive reports whether a TUI is listening for memory session id.
func (s *Store) SocketAlive(id string) bool {
	conn, err := net.DialTimeout("unix", s.SocketPath(id), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// Taken reports whether id names a disk session or a running memory session.
func (s *Store) Taken(id string) bool { return s.Exists(id) || s.SocketAlive(id) }

// CheckFreeID returns why id can't name a new memory session, or nil when it can.
func (s *Store) CheckFreeID(id string) error {
	if !IsSessionID(id) {
		return fmt.Errorf("%q isn't a valid session ID: session IDs are words from the EFF short word list", id)
	}
	if s.Taken(id) {
		return fmt.Errorf("session %q already exists", id)
	}
	return nil
}

// FreeSessionID draws an ID no session uses, for a new memory session.
func (s *Store) FreeSessionID() (string, error) {
	return s.drawID(func(id string) (bool, error) { return !s.Taken(id), nil })
}

// Exists reports whether id names a disk session.
func (s *Store) Exists(id string) bool {
	_, err := s.sessionPath(id)
	return err == nil
}
