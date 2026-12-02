package store

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Pin is an open pin of a session: its number and its Markdown text.
type Pin struct {
	N    int
	Text string
}

// Add pins text to the session and returns the pin's number.
func (s *Store) Add(id, text string) (int, error) {
	dir, err := s.sessionPath(id)
	if err != nil {
		return 0, err
	}
	unlock, err := lockSession(dir)
	if err != nil {
		return 0, err
	}
	defer unlock()
	last, err := readCounter(dir)
	if err != nil {
		return 0, err
	}
	n := last + 1
	// The counter is saved before the pin: a crash in between skips a number rather than reusing one.
	if err := writeFileAtomic(dir, counterFile, []byte(strconv.Itoa(n))); err != nil {
		return 0, err
	}
	if err := writeFileAtomic(dir, pinFile(n), []byte(text)); err != nil {
		return 0, err
	}
	return n, nil
}

// Edit replaces the text of open pin n.
func (s *Store) Edit(id string, n int, text string) error { return s.edit(id, n, nil, text) }

// EditIf replaces the text of open pin n only while it still holds old, and returns ErrChanged otherwise, so an
// edit based on what the pin held can't undo a change made since.
func (s *Store) EditIf(id string, n int, old, text string) error { return s.edit(id, n, &old, text) }

func (s *Store) edit(id string, n int, old *string, text string) error {
	dir, err := s.sessionPath(id)
	if err != nil {
		return err
	}
	// Resolve takes the lock too, so the pin can't be resolved between the check and the write, which would bring it
	// back.
	unlock, err := lockSession(dir)
	if err != nil {
		return err
	}
	defer unlock()
	last, err := readCounter(dir)
	if err != nil {
		return err
	}
	if err := CheckPinNumber(n, last); err != nil {
		return err
	}
	current, err := os.ReadFile(filepath.Join(dir, pinFile(n)))
	if errors.Is(err, fs.ErrNotExist) {
		return PinResolved(n)
	} else if err != nil {
		return err
	}
	if old != nil && string(current) != *old {
		return PinChanged(n)
	}
	return writeFileAtomic(dir, pinFile(n), []byte(text))
}

// Resolve removes pin n from the session and returns the text it held then, which an edit may have changed since
// the caller last read it. wasOpen is false when the pin had already been resolved.
func (s *Store) Resolve(id string, n int) (text string, wasOpen bool, err error) {
	dir, err := s.sessionPath(id)
	if err != nil {
		return "", false, err
	}
	unlock, err := lockSession(dir)
	if err != nil {
		return "", false, err
	}
	defer unlock()
	last, err := readCounter(dir)
	if err != nil {
		return "", false, err
	}
	if err := CheckPinNumber(n, last); err != nil {
		return "", false, err
	}
	path := filepath.Join(dir, pinFile(n))
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if err := os.Remove(path); err != nil {
		return "", false, err
	}
	return string(data), true, nil
}

// Restore puts a resolved pin back under its own number, for undo.
func (s *Store) Restore(id string, p Pin) error {
	dir, err := s.sessionPath(id)
	if err != nil {
		return err
	}
	last, err := readCounter(dir)
	if err != nil {
		return err
	}
	if err := CheckPinNumber(p.N, last); err != nil {
		return err
	}
	return writeFileAtomic(dir, pinFile(p.N), []byte(p.Text))
}

// lockSession takes the session's exclusive lock, which serialises pin numbering across processes.
func lockSession(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	// Closing the file releases the lock.
	return func() { f.Close() }, nil
}

const lockFile = ".lock"

// ErrNoSuchPin means the session never handed out that pin number.
var ErrNoSuchPin = errors.New("no such pin")

// NoSuchPin returns ErrNoSuchPin for pin n.
func NoSuchPin(n int) error { return fmt.Errorf("%w #%d", ErrNoSuchPin, n) }

// ErrResolved means the pin was resolved, so it can't be changed.
var ErrResolved = errors.New("already resolved")

// PinResolved returns ErrResolved for pin n.
func PinResolved(n int) error { return fmt.Errorf("#%d is %w", n, ErrResolved) }

// ErrChanged means the pin's text changed since the caller read it.
var ErrChanged = errors.New("changed in the meantime")

// PinChanged returns ErrChanged for pin n.
func PinChanged(n int) error { return fmt.Errorf("#%d %w", n, ErrChanged) }

// CheckPinNumber returns ErrNoSuchPin unless the session handed out pin n, last being the last number it handed out.
func CheckPinNumber(n, last int) error {
	if n < 1 || n > last {
		return NoSuchPin(n)
	}
	return nil
}

// counterFile holds the last pin number handed out in a session.
const counterFile = "counter"

func readCounter(dir string) (int, error) {
	path := filepath.Join(dir, counterFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(string(data))
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", path, err)
	}
	return n, nil
}

// List returns the session's open pins, oldest first.
func (s *Store) List(id string) ([]Pin, error) {
	dir, err := s.sessionPath(id)
	if err != nil {
		return nil, err
	}
	return listPins(dir)
}

func listPins(dir string) ([]Pin, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var pins []Pin
	for _, e := range entries {
		n, ok := pinNumber(e.Name())
		if !ok {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		pins = append(pins, Pin{N: n, Text: string(text)})
	}
	SortPins(pins)
	return pins, nil
}

// SortPins orders pins by number, oldest first.
func SortPins(pins []Pin) { slices.SortFunc(pins, func(a, b Pin) int { return cmp.Compare(a.N, b.N) }) }

func pinFile(n int) string { return strconv.Itoa(n) + ".md" }

func pinNumber(name string) (int, bool) {
	num, ok := strings.CutSuffix(name, ".md")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(num)
	return n, err == nil && n > 0
}

// writeFileAtomic writes data to dir/name via a temp file and a rename, so readers never see a partial file.
func writeFileAtomic(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}
