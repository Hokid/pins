package store

// DiskSession is one disk session bound to its store, for code that works on a single session whatever its kind.
type DiskSession struct {
	s  *Store
	id string
}

// Session returns a handle on the disk session id. It doesn't check that the session exists; its methods do.
func (s *Store) Session(id string) *DiskSession { return &DiskSession{s: s, id: id} }

func (d *DiskSession) ID() string                                 { return d.id }
func (d *DiskSession) Memory() bool                               { return false }
func (d *DiskSession) Add(text string) (int, error)               { return d.s.Add(d.id, text) }
func (d *DiskSession) List() ([]Pin, error)                       { return d.s.List(d.id) }
func (d *DiskSession) Edit(n int, text string) error              { return d.s.Edit(d.id, n, text) }
func (d *DiskSession) EditIf(n int, old, text string) error       { return d.s.EditIf(d.id, n, old, text) }
func (d *DiskSession) Resolve(n int) (string, bool, error)        { return d.s.Resolve(d.id, n) }
func (d *DiskSession) Restore(p Pin) error                        { return d.s.Restore(d.id, p) }
func (d *DiskSession) Record(e Event) error                       { return d.s.AppendEvent(d.id, e) }
func (d *DiskSession) Events(since int64) ([]Event, int64, error) { return d.s.Events(d.id, since) }
