package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// An agent here is one running agent process, named by its process key, which the programs its integration starts
// find by looking up their ancestors. Its link file lists the sessions it used, so its watcher knows what to report;
// its watcher file holds the key of that watcher.

func (s *Store) agentsDir() string { return filepath.Join(s.root, "agents") }

func (s *Store) linkFile(agent string) string { return filepath.Join(s.agentsDir(), agent) }

const watcherSuffix = ".watch"

func (s *Store) watcherFile(agent string) string { return s.linkFile(agent) + watcherSuffix }

// Link records that agent uses session id.
func (s *Store) Link(agent, id string) error {
	linked, err := s.Linked(agent)
	if err != nil || slices.Contains(linked, id) {
		return err
	}
	if err := os.MkdirAll(s.agentsDir(), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.linkFile(agent), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(id + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Linked returns the sessions agent used, in the order it first used them.
func (s *Store) Linked(agent string) ([]string, error) {
	data, err := os.ReadFile(s.linkFile(agent))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(data)), nil
}

// SetAgentWatcher records the key of agent's watcher process.
func (s *Store) SetAgentWatcher(agent, watcher string) error {
	if err := os.MkdirAll(s.agentsDir(), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(s.agentsDir(), filepath.Base(s.watcherFile(agent)), []byte(watcher))
}

// AgentWatcher returns the key of agent's watcher process, if one ever started.
func (s *Store) AgentWatcher(agent string) (string, bool, error) {
	data, err := os.ReadFile(s.watcherFile(agent))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(data)), true, nil
}

// Agents returns the keys of every agent with a link or watcher file.
func (s *Store) Agents() ([]string, error) {
	entries, err := os.ReadDir(s.agentsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), watcherSuffix)
		if strings.HasPrefix(name, ".") || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// Unlink removes agent's link and watcher files.
func (s *Store) Unlink(agent string) error {
	for _, path := range []string{s.linkFile(agent), s.watcherFile(agent)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ClearLinks forgets the sessions agent used, keeping the record of its watcher.
func (s *Store) ClearLinks(agent string) error {
	if err := os.Remove(s.linkFile(agent)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// A watcher is a pins watch process following a session's events. Each one leaves a file named by its process key in
// <root>/watchers/<session ID>/, so the TUI can tell whether a message would reach anyone. A watcher that dies leaves its
// file behind; readers judge liveness by the key.

func (s *Store) watchersDir(id string) string { return filepath.Join(s.root, "watchers", id) }

// AddWatcher records that the watcher process named key follows session id.
func (s *Store) AddWatcher(id, key string) error {
	if !IsSessionID(id) {
		return UnknownSession(id)
	}
	if err := os.MkdirAll(s.watchersDir(id), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.watchersDir(id), key), nil, 0o600)
}

// RemoveWatcher records that the watcher process named key no longer follows session id.
func (s *Store) RemoveWatcher(id, key string) error {
	if !IsSessionID(id) {
		return nil
	}
	if err := os.Remove(filepath.Join(s.watchersDir(id), key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Watchers returns the keys of the watcher processes recorded as following session id, live or not.
func (s *Store) Watchers(id string) ([]string, error) {
	if !IsSessionID(id) {
		return nil, nil
	}
	entries, err := os.ReadDir(s.watchersDir(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out, nil
}
