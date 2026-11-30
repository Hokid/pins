package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Settings are the human's TUI preferences, shared by every session.
type Settings struct {
	Bell         bool `json:"bell"`
	CopyOnSelect bool `json:"copy_on_select"`
}

const settingsFile = "settings.json"

// LoadSettings returns the saved settings, or the defaults when none were saved.
func (s *Store) LoadSettings() (Settings, error) {
	var out Settings
	path := filepath.Join(s.root, settingsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Settings{}, fmt.Errorf("read %s: %w", path, err)
	}
	return out, nil
}

// SaveSettings stores the settings for later TUI runs.
func (s *Store) SaveSettings(set Settings) error {
	data, err := json.Marshal(set)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(s.root, settingsFile, data)
}
