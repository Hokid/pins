// Package memory holds memory sessions: pins that live only in the TUI's process, which agents reach over a Unix
// socket in the store root.
package memory

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/hokid/pins/internal/store"
)

// Session is a memory session held by this process and served on its socket.
type Session struct {
	id      string
	path    string
	ln      net.Listener
	timeout time.Duration // how long a client may take to send its request

	mu     sync.Mutex
	last   int
	pins   map[int]string
	events []store.Event
}

// Start opens a memory session with ID id, or a free ID when id is empty, and starts serving it.
func Start(st *store.Store, id string) (*Session, error) { return listen(st, id, answerTimeout) }

func listen(st *store.Store, id string, timeout time.Duration) (*Session, error) {
	if id == "" {
		var err error
		if id, err = st.FreeSessionID(); err != nil {
			return nil, err
		}
	}
	if err := st.CheckFreeID(id); err != nil {
		return nil, err
	}
	path := st.SocketPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Nothing answers on the path (Taken said so), so a file there is a socket a crashed TUI left behind.
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	s := &Session{id: id, path: path, ln: ln, timeout: timeout, pins: map[int]string{}}
	go s.serve()
	return s, nil
}

// Close stops serving and removes the socket; the session's pins are gone.
func (s *Session) Close() error { return s.ln.Close() }

func (s *Session) ID() string   { return s.id }
func (s *Session) Memory() bool { return true }

func (s *Session) Add(text string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last++
	s.pins[s.last] = text
	return s.last, nil
}

func (s *Session) List() ([]store.Pin, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pins := make([]store.Pin, 0, len(s.pins))
	for n, text := range s.pins {
		pins = append(pins, store.Pin{N: n, Text: text})
	}
	store.SortPins(pins)
	return pins, nil
}

func (s *Session) Edit(n int, text string) error { return s.edit(n, nil, text) }

// EditIf replaces the text of open pin n only while it still holds old, and returns store.ErrChanged otherwise.
func (s *Session) EditIf(n int, old, text string) error { return s.edit(n, &old, text) }

func (s *Session) edit(n int, old *string, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := store.CheckPinNumber(n, s.last); err != nil {
		return err
	}
	current, open := s.pins[n]
	if !open {
		return store.PinResolved(n)
	}
	if old != nil && current != *old {
		return store.PinChanged(n)
	}
	s.pins[n] = text
	return nil
}

func (s *Session) Resolve(n int) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := store.CheckPinNumber(n, s.last); err != nil {
		return "", false, err
	}
	text, open := s.pins[n]
	delete(s.pins, n)
	return text, open, nil
}

func (s *Session) Restore(p store.Pin) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := store.CheckPinNumber(p.N, s.last); err != nil {
		return err
	}
	s.pins[p.N] = p.Text
	return nil
}

func (s *Session) Record(e store.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
	return nil
}

// Events returns the events after index since; a negative since returns only the current end.
func (s *Session) Events(since int64) ([]store.Event, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	end := int64(len(s.events))
	if since < 0 || since > end {
		return nil, end, nil
	}
	return slices.Clone(s.events[since:]), end, nil
}

// request and response are the socket protocol: one JSON request and one JSON response per connection.
type request struct {
	Op    op     `json:"op"`
	Text  string `json:"text,omitempty"`
	N     int    `json:"n,omitempty"`
	Since int64  `json:"since,omitempty"`
}

// op names what a request asks for.
type op string

const (
	opAdd     op = "add"
	opList    op = "list"
	opEdit    op = "edit"
	opResolve op = "resolve"
	opEvents  op = "events"
)

// answerTimeout bounds a request on both ends: a client gives up on a TUI that doesn't answer, and the TUI drops a
// client that never finishes its request.
const answerTimeout = 5 * time.Second

type response struct {
	N      int           `json:"n,omitempty"`
	Text   string        `json:"text,omitempty"`
	Open   bool          `json:"open,omitempty"`
	Pins   []store.Pin   `json:"pins,omitempty"`
	Events []store.Event `json:"events,omitempty"`
	Next   int64         `json:"next,omitempty"`
	Error  string        `json:"error,omitempty"`
	NoPin  bool          `json:"no_pin,omitempty"`
}

func (s *Session) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Session) handle(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(s.timeout))
	var req request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	var resp response
	var err error
	switch req.Op {
	case opAdd:
		resp.N, err = s.Add(req.Text)
	case opList:
		resp.Pins, err = s.List()
	case opEdit:
		err = s.Edit(req.N, req.Text)
	case opResolve:
		resp.Text, resp.Open, err = s.Resolve(req.N)
	case opEvents:
		resp.Events, resp.Next, err = s.Events(req.Since)
	default:
		err = fmt.Errorf("unknown request %q", req.Op)
	}
	if err != nil {
		resp.Error = err.Error()
		resp.NoPin = errors.Is(err, store.ErrNoSuchPin)
	}
	json.NewEncoder(conn).Encode(resp)
}

// Client is an agent's handle on a memory session held by another process.
type Client struct {
	st      *store.Store
	id      string
	timeout time.Duration // how long to wait for the TUI's answer
}

// Dial returns a client for memory session id. It connects per call, so a TUI that quit shows up as an unknown
// session.
func Dial(st *store.Store, id string) *Client { return &Client{st: st, id: id, timeout: answerTimeout} }

func (c *Client) call(req request) (response, error) {
	conn, err := net.DialTimeout("unix", c.st.SocketPath(c.id), c.timeout)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		// No socket, or one nothing listens on: the TUI that held the session has quit.
		return response{}, store.UnknownSession(c.id)
	}
	if err != nil {
		return response{}, fmt.Errorf("reach session %q: %w", c.id, err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(c.timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return response{}, fmt.Errorf("send to session %q: %w", c.id, err)
	}
	var resp response
	switch err := json.NewDecoder(conn).Decode(&resp); {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return response{}, fmt.Errorf("session %q didn't answer within %s: its TUI isn't responding", c.id, c.timeout)
	case errors.Is(err, io.EOF):
		// The TUI closed the connection without answering: it quit in the middle of the request.
		return response{}, store.UnknownSession(c.id)
	case err != nil:
		return response{}, fmt.Errorf("read the answer of session %q: %w", c.id, err)
	}
	switch {
	case resp.NoPin:
		return resp, store.NoSuchPin(req.N)
	case resp.Error != "":
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

func (c *Client) Add(text string) (int, error) {
	resp, err := c.call(request{Op: opAdd, Text: text})
	return resp.N, err
}

func (c *Client) List() ([]store.Pin, error) {
	resp, err := c.call(request{Op: opList})
	return resp.Pins, err
}

func (c *Client) Edit(n int, text string) error {
	_, err := c.call(request{Op: opEdit, N: n, Text: text})
	return err
}

func (c *Client) Resolve(n int) (string, bool, error) {
	resp, err := c.call(request{Op: opResolve, N: n})
	return resp.Text, resp.Open, err
}

func (c *Client) Events(since int64) ([]store.Event, int64, error) {
	resp, err := c.call(request{Op: opEvents, Since: since})
	return resp.Events, resp.Next, err
}
