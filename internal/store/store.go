package store

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
)

// Store is the on-disk pins store under a root directory.
type Store struct {
	root string
	pick func(n int) int
}

// Option configures a Store.
type Option func(*Store)

// WithPick sets the random source used to draw session IDs from the word list: it returns an index in [0, n).
func WithPick(pick func(n int) int) Option {
	return func(s *Store) { s.pick = pick }
}

// New returns a Store rooted at root. Nothing is created on disk until it is needed.
func New(root string, opts ...Option) *Store {
	s := &Store{root: root, pick: rand.IntN}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// NewSession creates a session with a random ID from the word list and returns the ID.
func (s *Store) NewSession() (string, error) {
	if err := os.MkdirAll(s.sessionsDir(), 0o700); err != nil {
		return "", err
	}
	return s.drawID(func(id string) (bool, error) {
		if s.SocketAlive(id) {
			return false, nil
		}
		// Mkdir fails on an existing directory, so a taken ID is detected atomically, even against concurrent
		// callers.
		err := os.Mkdir(s.sessionDir(id), 0o700)
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return err == nil, err
	})
}

// drawID draws session IDs from the word list until claim takes one, and returns it. claim reports false for an ID
// that is already taken.
func (s *Store) drawID(claim func(id string) (bool, error)) (string, error) {
	for range maxDraws {
		id := words[s.pick(len(words))]
		claimed, err := claim(id)
		if err != nil {
			return "", err
		}
		if claimed {
			return id, nil
		}
	}
	return "", errNoFreeSessionID
}

// maxDraws bounds the redraws of taken IDs; with 1,296 words and few live sessions, a miss this long means the
// store is close to full.
const maxDraws = 100

var errNoFreeSessionID = errors.New("no free session ID left; delete old sessions with 'pins purge'")

// ErrUnknownSession means no session has the given ID.
var ErrUnknownSession = errors.New("unknown session")

// UnknownSession returns ErrUnknownSession for session id.
func UnknownSession(id string) error { return fmt.Errorf("%w %q", ErrUnknownSession, id) }

// sessionPath returns the directory of an existing session, or ErrUnknownSession.
func (s *Store) sessionPath(id string) (string, error) {
	if !IsSessionID(id) {
		return "", UnknownSession(id)
	}
	dir := s.sessionDir(id)
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", UnknownSession(id)
		}
		return "", err
	}
	return dir, nil
}

func (s *Store) sessionsDir() string { return filepath.Join(s.root, "sessions") }

func (s *Store) sessionDir(id string) string { return filepath.Join(s.sessionsDir(), id) }
