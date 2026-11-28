// Package store keeps pins sessions on disk.
package store

import (
	"errors"
	"path/filepath"
)

// Root returns the store directory: $PINS_HOME, else $XDG_STATE_HOME/pins, else ~/.local/state/pins.
func Root(getenv func(string) string) (string, error) {
	if dir := getenv("PINS_HOME"); dir != "" {
		return dir, nil
	}
	if dir := getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "pins"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "state", "pins"), nil
	}
	return "", errors.New("can't find the pins data directory: PINS_HOME, XDG_STATE_HOME and HOME are all unset")
}
