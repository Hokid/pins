package memory

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hokid/pins/internal/store"
)

// picks returns a random source that yields the given indexes in order.
func picks(idx ...int) func(int) int {
	return func(int) int {
		i := idx[0]
		idx = idx[1:]
		return i
	}
}

func start(t *testing.T, st *store.Store, id string) *Session {
	t.Helper()
	s, err := Start(st, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMemory_AgentsPinAndResolveThroughTheSocket(t *testing.T) {
	st := store.New(t.TempDir())
	s := start(t, st, "")
	c := Dial(st, s.ID())

	first, err1 := c.Add("Which database?")
	pins, err2 := c.List()
	text, wasOpen, err3 := c.Resolve(first)
	_, again, err4 := c.Resolve(first)
	_, _, never := c.Resolve(9)
	second, err5 := c.Add("Approve the schema")

	for _, err := range []error{err1, err2, err3, err4, err5} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if want := []store.Pin{{N: 1, Text: "Which database?"}}; !reflect.DeepEqual(pins, want) {
		t.Errorf("List = %v, want %v", pins, want)
	}
	if !wasOpen || again || text != "Which database?" {
		t.Errorf("Resolve(1) = %q %v, then %v; want its text and true, then false", text, wasOpen, again)
	}
	if !errors.Is(never, store.ErrNoSuchPin) {
		t.Errorf("Resolve(9) error = %v, want ErrNoSuchPin", never)
	}
	if second != 2 {
		t.Errorf("pin after resolving #1 got #%d, want #2", second)
	}
	if held, _ := s.List(); !reflect.DeepEqual(held, []store.Pin{{N: 2, Text: "Approve the schema"}}) {
		t.Errorf("the TUI's session holds %v, want only #2", held)
	}
}

func TestSession_EditIfReplacesTheTextOnlyWhileItIsUnchanged(t *testing.T) {
	s := start(t, store.New(t.TempDir()), "")
	if _, err := s.Add("- [ ] one"); err != nil {
		t.Fatal(err)
	}

	first := s.EditIf(1, "- [ ] one", "- [x] one")
	stale := s.EditIf(1, "- [ ] one", "- [ ] one, revised")

	if first != nil {
		t.Fatalf("EditIf on the unchanged text: %v", first)
	}
	if !errors.Is(stale, store.ErrChanged) {
		t.Errorf("EditIf on text that changed since: %v, want ErrChanged", stale)
	}
	if pins, _ := s.List(); !reflect.DeepEqual(pins, []store.Pin{{N: 1, Text: "- [x] one"}}) {
		t.Errorf("List = %v, want only the first edit", pins)
	}
}

func TestMemory_StoresNothingOnDisk(t *testing.T) {
	root := t.TempDir()
	st := store.New(root)
	s := start(t, st, "")
	if _, err := Dial(st, s.ID()).Add("secret"); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(store.Event{Kind: store.EventResolved, Nums: []int{1}}); err != nil {
		t.Fatal(err)
	}

	sessions, err := st.Sessions()

	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 0 {
		t.Errorf("disk sessions = %v, want none", sessions)
	}
}

func TestMemory_EventsReachWatchersThroughTheSocket(t *testing.T) {
	st := store.New(t.TempDir())
	s := start(t, st, "")
	c := Dial(st, s.ID())
	if err := s.Record(store.Event{Kind: store.EventResolved, Nums: []int{1}}); err != nil {
		t.Fatal(err)
	}
	_, end, err := c.Events(-1)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Record(store.Event{Kind: store.EventResolved, Nums: []int{2, 3}}); err != nil {
		t.Fatal(err)
	}
	got, next, err := c.Events(end)
	if err != nil {
		t.Fatal(err)
	}
	rest, _, err := c.Events(next)
	if err != nil {
		t.Fatal(err)
	}

	if want := []store.Event{{Kind: store.EventResolved, Nums: []int{2, 3}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if len(rest) != 0 {
		t.Errorf("events after the end = %v, want none", rest)
	}
}

func TestMemory_SessionIsGoneOnceTheTUICloses(t *testing.T) {
	st := store.New(t.TempDir())
	s, err := Start(st, "")
	if err != nil {
		t.Fatal(err)
	}
	id := s.ID()

	s.Close()
	_, err = Dial(st, id).List()

	if !errors.Is(err, store.ErrUnknownSession) {
		t.Errorf("List after close error = %v, want ErrUnknownSession", err)
	}
	if _, err := os.Stat(st.SocketPath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket still there after close: %v", err)
	}
}

func TestMemory_ReplacesTheSocketACrashedTUILeftBehind(t *testing.T) {
	st := store.New(t.TempDir())
	path := st.SocketPath("aardvark")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()

	s := start(t, st, "aardvark")

	if _, err := Dial(st, s.ID()).Add("hello"); err != nil {
		t.Errorf("pinning into the restarted session failed: %v", err)
	}
}

func TestMemory_RefusesAnIDAlreadyInUse(t *testing.T) {
	st := store.New(t.TempDir(), store.WithPick(picks(0)))
	disk, _ := st.NewSession()
	live := start(t, st, "abandoned")

	_, onDisk := Start(st, disk)
	_, running := Start(st, live.ID())
	_, invalidID := Start(st, "xyzzy")

	for name, err := range map[string]error{"disk session": onDisk, "running memory session": running, "invalid session ID": invalidID} {
		if err == nil {
			t.Errorf("Start on a %s succeeded", name)
		}
	}
}

func TestNewSession_SkipsTheIDOfARunningMemorySession(t *testing.T) {
	st := store.New(t.TempDir(), store.WithPick(picks(0, 0, 1)))
	live := start(t, st, "")

	id, err := st.NewSession()

	if err != nil {
		t.Fatal(err)
	}
	if id == live.ID() {
		t.Errorf("NewSession took %q, the ID of a running memory session", id)
	}
}

func TestClient_GivesUpOnATUIThatDoesNotAnswer(t *testing.T) {
	st := store.New(t.TempDir())
	path := st.SocketPath("aardvark")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// Accepts and then never answers, like a TUI that has stopped running.
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			defer conn.Close()
			io.Copy(io.Discard, conn)
		}
	}()
	c := &Client{st: st, id: "aardvark", timeout: 50 * time.Millisecond}

	_, err = c.List()

	if err == nil || errors.Is(err, store.ErrUnknownSession) || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("List error = %v, want a session that didn't answer", err)
	}
}

func TestSession_DropsAClientThatNeverSendsItsRequest(t *testing.T) {
	st := store.New(t.TempDir())
	s, err := listen(st, "", 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	conn, err := net.Dial("unix", st.SocketPath(s.ID()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))

	_, err = conn.Read(make([]byte, 1))

	if !errors.Is(err, io.EOF) {
		t.Errorf("read from an idle connection = %v, want the TUI to close it", err)
	}
}
