package session

import (
	"errors"
	"testing"

	"github.com/hokid/pins/internal/memory"
	"github.com/hokid/pins/internal/store"
)

func TestOpen_FindsDiskAndMemorySessionsByIDAlone(t *testing.T) {
	st := store.New(t.TempDir())
	disk, err := st.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Start(st, "")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()

	d, err1 := Open(st, disk)
	m, err2 := Open(st, mem.ID())
	_, err3 := Open(st, "aardvark")

	if _, ok := d.(*store.DiskSession); err1 != nil || !ok {
		t.Errorf("Open(disk) = %T, err %v; want a disk session", d, err1)
	}
	if _, ok := m.(*memory.Client); err2 != nil || !ok {
		t.Errorf("Open(memory) = %T, err %v; want a memory session", m, err2)
	}
	if !errors.Is(err3, store.ErrUnknownSession) {
		t.Errorf("Open(unknown) error = %v, want ErrUnknownSession", err3)
	}
}
