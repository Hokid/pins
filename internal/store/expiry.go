package store

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// SessionSummary describes a disk session by its ID and its number of open pins.
type SessionSummary struct {
	ID       string
	OpenPins int
}

// Stale returns the sessions with no change for longer than maxAge. A session's last change is its directory's
// mtime: adding or resolving a pin renames or removes a file in it, which updates the mtime.
func (s *Store) Stale(maxAge time.Duration) ([]SessionSummary, error) {
	return s.sessions(func(info fs.FileInfo) bool { return time.Since(info.ModTime()) > maxAge })
}

// Sessions returns every disk session.
func (s *Store) Sessions() ([]SessionSummary, error) {
	return s.sessions(func(fs.FileInfo) bool { return true })
}

// sessions returns the sessions whose directory info passes keep, ordered by ID.
func (s *Store) sessions(keep func(fs.FileInfo) bool) ([]SessionSummary, error) {
	entries, err := os.ReadDir(s.sessionsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []SessionSummary
	for _, e := range entries {
		if !e.IsDir() || !IsSessionID(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		if !keep(info) {
			continue
		}
		pins, err := listPins(s.sessionDir(e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, SessionSummary{ID: e.Name(), OpenPins: len(pins)})
	}
	return out, nil
}

// Delete removes the given sessions with their pins.
func (s *Store) Delete(ids ...string) error {
	for _, id := range ids {
		dir, err := s.sessionPath(id)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return nil
}

// Purge removes every disk session.
func (s *Store) Purge() error {
	return os.RemoveAll(s.sessionsDir())
}

// Postpone restarts the idle clock of the given sessions, so Stale skips them for another maxAge.
func (s *Store) Postpone(ids ...string) error {
	now := time.Now()
	for _, id := range ids {
		dir, err := s.sessionPath(id)
		if err != nil {
			return err
		}
		if err := os.Chtimes(dir, now, now); err != nil {
			return err
		}
	}
	return nil
}
