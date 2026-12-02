// Package tui is the human's view of a pins session.
package tui

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hokid/pins/internal/store"
)

// effects are the terminal side effects the TUI asks for, kept behind an interface so tests can observe them.
type effects interface {
	Copy(text string) tea.Cmd
	Bell() tea.Cmd
}

// Session is the pins session the TUI shows: a disk session, or a memory session the TUI holds itself.
type Session interface {
	ID() string
	Memory() bool
	List() ([]store.Pin, error)
	EditIf(n int, old, text string) error
	Resolve(n int) (text string, wasOpen bool, err error)
	Restore(p store.Pin) error
	Record(e store.Event) error
}

// model is the Bubble Tea model of the TUI.
type model struct {
	store *store.Store
	sess  Session
	fx    effects

	pins          []store.Pin // in the order of the sort bar, so an index is a position on screen
	order         sortOrder
	edited        map[int]bool // numbers of the pins whose text changed while the TUI was open
	focusN        int          // number of the focused pin; 0 when there are none
	highest       int          // highest pin number seen, to tell new pins from old
	deleted       bool
	notice        string
	idle          []store.SessionSummary // idle sessions awaiting the delete prompt's answer
	selected      map[int]bool           // numbers of the pins selected to act on together
	undoSteps     [][]store.Pin          // pins each resolve action removed, oldest first
	confirmQuit   bool                   // the discard question of a memory session is showing
	dialog        dialog                 // the dialog open over the screen, or nil
	lastClick     click                  // the previous click on a pin, to tell a double click
	sel           *selection             // the text being dragged over, or just copied, while copy on select is on
	now           func() time.Time
	watcherCount  func() int // how many watchers follow the session's events; nil counts none
	watchers      int
	scroll        int // first body line on screen
	settings      store.Settings
	footer        string
	footerSeq     int
	width, height int
	dark          bool
	mdCache       map[string]rendered
}

// Option configures the TUI.
type Option func(*model)

// WithWatchers tells the TUI how to count the watchers following the session's events. Messages are only sent while
// there is at least one, since otherwise they would reach no one.
func WithWatchers(count func() int) Option { return func(m *model) { m.watcherCount = count } }

// WithNotice shows a standing message in the header, such as an outdated agent skill.
func WithNotice(text string) Option { return func(m *model) { m.notice = text } }

// idleAge is the idle time after which the TUI offers to delete a session.
const idleAge = 30 * 24 * time.Hour

// newModel returns a TUI model for an existing session. The store holds the settings and the disk sessions the
// expiry prompt offers to delete.
func newModel(st *store.Store, sess Session, fx effects, opts ...Option) (*model, error) {
	pins, err := sess.List()
	if err != nil {
		return nil, fmt.Errorf("read session %s: %w", sess.ID(), err)
	}
	settings, err := st.LoadSettings()
	if err != nil {
		return nil, err
	}
	m := &model{
		store: st, sess: sess, fx: fx, selected: map[int]bool{}, edited: map[int]bool{},
		pins: pins, settings: settings, dark: true, mdCache: map[string]rendered{}, now: time.Now,
	}
	for _, opt := range opts {
		opt(m)
	}
	m.watchers = m.countWatchers()
	stale, err := st.Stale(idleAge)
	if err != nil {
		return nil, fmt.Errorf("find idle sessions: %w", err)
	}
	m.idle = slices.DeleteFunc(stale, func(s store.SessionSummary) bool { return s.ID == sess.ID() })
	if len(pins) > 0 {
		m.focusN = pins[0].N
		m.highest = pins[len(pins)-1].N
	}
	return m, nil
}

// indexOf is the position of pin n in pins, or -1.
func indexOf(pins []store.Pin, n int) int {
	return slices.IndexFunc(pins, func(p store.Pin) bool { return p.N == n })
}

// focusIndex is the position of the focused pin in m.pins, or -1.
func (m *model) focusIndex() int { return indexOf(m.pins, m.focusN) }

// Init implements tea.Model. The terminal's background decides between Glamour's dark and light styles.
func (m *model) Init() tea.Cmd { return tea.Batch(scheduleRefresh(), tea.RequestBackgroundColor) }

// wheelStep is how many lines one mouse wheel notch scrolls.
const wheelStep = 3

// wheelDelta is how many lines a wheel event scrolls: down when positive, up when negative.
func wheelDelta(b tea.MouseButton) int {
	switch b {
	case tea.MouseWheelDown:
		return wheelStep
	case tea.MouseWheelUp:
		return -wheelStep
	}
	return 0
}

// refreshInterval is how often the TUI rereads the session, so agents' changes show up within a blink.
const refreshInterval = 250 * time.Millisecond

// refresh asks the model to reread the session from the store.
type refresh struct{}

func scheduleRefresh() tea.Cmd {
	return tea.Tick(refreshInterval, func(time.Time) tea.Msg { return refresh{} })
}

// reload rereads the session: new pins appear without moving focus, and pins resolved elsewhere disappear.
func (m *model) reload() tea.Cmd {
	m.watchers = m.countWatchers()
	pins, err := m.sess.List()
	if errors.Is(err, store.ErrUnknownSession) {
		m.deleted, m.pins, m.focusN = true, nil, 0
		return nil
	}
	if err != nil {
		return m.flashErr(err)
	}
	var cmd tea.Cmd
	newest := m.highest
	for _, p := range pins {
		newest = max(newest, p.N)
	}
	if newest > m.highest {
		m.highest = newest
		if m.settings.Bell {
			cmd = m.fx.Bell()
		}
	}
	m.inScreenOrder(pins)
	for _, p := range pins {
		if i := indexOf(m.pins, p.N); i >= 0 && m.pins[i].Text != p.Text {
			m.edited[p.N] = true
			// A selection's ends are lines and columns of the old text.
			if m.sel != nil && m.sel.n == p.N {
				m.sel = nil
			}
		}
	}
	if old := m.focusN; indexOf(pins, old) < 0 {
		// The focused pin is gone (or there was none): focus the one that took its place on screen, or the last if it
		// was at the end.
		m.focusN = 0
		i := slices.IndexFunc(pins, func(p store.Pin) bool { return old == 0 || m.screenCmp(p.N, old) > 0 })
		if i >= 0 {
			m.focusN = pins[i].N
		} else if len(pins) > 0 {
			m.focusN = pins[len(pins)-1].N
		}
	}
	for n := range m.selected {
		if indexOf(pins, n) < 0 {
			delete(m.selected, n)
		}
	}
	m.setPins(pins)
	if m.sel != nil && indexOf(pins, m.sel.n) < 0 {
		m.sel = nil
	}
	switch d := m.dialog.(type) {
	case *pinView:
		if indexOf(pins, d.n) < 0 {
			m.dialog = nil
			return tea.Batch(cmd, m.flash(fmt.Sprintf("#%d is no longer open", d.n)))
		}
	case *messageDialog:
		// The message can still be sent about a resolved pin, so only the full pin above it goes.
		if d.back != nil && indexOf(pins, d.back.n) < 0 {
			n := d.back.n
			d.back = nil
			return tea.Batch(cmd, m.flash(fmt.Sprintf("#%d is no longer open", n)))
		}
	}
	return cmd
}

// Update implements tea.Model.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case footerExpired:
		if msg.seq == m.footerSeq {
			m.footer = ""
		}
	case refresh:
		return m, tea.Batch(m.reload(), scheduleRefresh())
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case tea.PasteMsg:
		if d, ok := m.dialog.(*messageDialog); ok {
			return m, d.update(msg)
		}
	case tea.MouseClickMsg:
		if msg.Mouse().Button == tea.MouseLeft {
			return m, m.onPress(msg.Mouse().X, msg.Mouse().Y)
		}
	case tea.MouseMotionMsg:
		m.dragTo(msg.Mouse().X, msg.Mouse().Y)
	case tea.MouseReleaseMsg:
		return m, m.endDrag(msg.Mouse().X, msg.Mouse().Y)
	case tea.MouseWheelMsg:
		switch delta := wheelDelta(msg.Mouse().Button); {
		case m.dialog != nil:
			m.dialog.scrollBy(m, delta)
		case !m.prompting():
			m.scrollBy(delta)
		}
	default:
		// The text area's own messages, such as its cursor blinking.
		if d, ok := m.dialog.(*messageDialog); ok {
			return m, d.update(msg)
		}
	}
	return m, nil
}

// prompting reports whether a question takes the pins' place on screen, so they can't be clicked or scrolled.
func (m *model) prompting() bool { return m.confirmQuit || len(m.idle) > 0 }

func (m *model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	m.sel = nil
	if m.dialog != nil {
		return m.dialog.onKey(m, msg)
	}
	if m.confirmQuit {
		m.confirmQuit = false
		if k := msg.String(); k == "y" || k == "Y" || k == "ctrl+c" {
			return tea.Quit
		}
		return nil
	}
	if k := msg.String(); k == "q" || k == "ctrl+c" {
		// Quitting discards a memory session, so open pins there are only dropped after a yes.
		if m.sess.Memory() && len(m.pins) > 0 {
			m.confirmQuit = true
			return nil
		}
		return tea.Quit
	}
	if len(m.idle) > 0 {
		return m.answerIdlePrompt(msg.String())
	}
	switch msg.String() {
	case "j", "down":
		m.moveFocus(+1)
	case "k", "up":
		m.moveFocus(-1)
	case "pgdown":
		m.scrollBy(m.bodyHeight())
	case "pgup":
		m.scrollBy(-m.bodyHeight())
	case "g", "home":
		m.jumpToFirst()
	case "G", "end":
		m.jumpToLast()
	case "O":
		m.flipOrder()
	case "space":
		if m.focusN > 0 {
			if m.selected[m.focusN] {
				delete(m.selected, m.focusN)
			} else {
				m.selected[m.focusN] = true
			}
		}
	case "esc":
		clear(m.selected)
	case "a":
		if m.watchers == 0 {
			return m.flash(noWatchers)
		}
		if nums := m.targets(); len(nums) > 0 {
			return m.openMessageDialog(nums, nil)
		}
	case "r", "enter":
		return m.resolve("", m.targets()...)
	case "u":
		return m.undo()
	case "c":
		return m.copy(m.sess.ID())
	case "y":
		if m.focusN > 0 {
			return m.copy(fmt.Sprintf("#%d", m.focusN))
		}
	case "b":
		return m.toggleBell()
	case "s":
		return m.toggleCopyOnSelect()
	case "?":
		m.dialog = &helpDialog{}
	case "o":
		if m.focusN > 0 {
			m.dialog = &pinView{n: m.focusN}
		}
	}
	return nil
}

func (m *model) copy(text string) tea.Cmd {
	return tea.Batch(m.fx.Copy(text), m.flash("Copied "+text))
}

// toggleBell turns the new-pin bell on or off and saves the choice for later runs.
func (m *model) toggleBell() tea.Cmd {
	m.settings.Bell = !m.settings.Bell
	return m.saveSettings("Bell", m.settings.Bell)
}

// toggleCopyOnSelect turns copy on select on or off and saves the choice for later runs.
func (m *model) toggleCopyOnSelect() tea.Cmd {
	m.settings.CopyOnSelect = !m.settings.CopyOnSelect
	return m.saveSettings("Copy on select", m.settings.CopyOnSelect)
}

// saveSettings stores the settings after the toggle called name changed, and confirms its new state.
func (m *model) saveSettings(name string, on bool) tea.Cmd {
	if err := m.store.SaveSettings(m.settings); err != nil {
		return m.flashErr(err)
	}
	if on {
		return m.flash(name + " on")
	}
	return m.flash(name + " off")
}

// answerIdlePrompt handles a key on the idle-sessions prompt: y deletes them, n (the default) keeps them for
// another idle period.
func (m *model) answerIdlePrompt(key string) tea.Cmd {
	ids := make([]string, len(m.idle))
	for i, s := range m.idle {
		ids[i] = s.ID
	}
	var err error
	switch key {
	case "y", "Y":
		err = m.store.Delete(ids...)
	case "n", "N", "enter", "esc":
		err = m.store.Postpone(ids...)
	default:
		return nil
	}
	m.idle = nil
	if err != nil {
		return m.flashErr(err)
	}
	return nil
}

// idlePrompt draws the question about idle sessions.
func (m *model) idlePrompt() []string {
	lines := []string{fmt.Sprintf(" %s been idle for over %d days:", sessionsHave(len(m.idle)), int(idleAge.Hours()/24))}
	for _, s := range m.idle {
		open := "no open pins"
		if s.OpenPins > 0 {
			open = plural(s.OpenPins, "open pin")
		}
		lines = append(lines, fmt.Sprintf("   %-12s %s", s.ID, open))
	}
	return append(lines, " Delete them? [y/N]")
}

func sessionsHave(n int) string {
	if n == 1 {
		return "1 session has"
	}
	return fmt.Sprintf("%d sessions have", n)
}

// plural formats a count with its noun, e.g. "1 open pin", "2 open pins".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// undo restores the pins of the newest resolve action still undoable.
func (m *model) undo() tea.Cmd {
	if len(m.undoSteps) == 0 {
		return nil
	}
	step := m.undoSteps[len(m.undoSteps)-1]
	m.undoSteps = m.undoSteps[:len(m.undoSteps)-1]
	var nums []int
	for _, p := range step {
		if err := m.sess.Restore(p); err != nil {
			return m.flashErr(err)
		}
		m.pins = append(m.pins, p)
		nums = append(nums, p.N)
	}
	m.inScreenOrder(m.pins)
	top := slices.IndexFunc(m.pins, func(p store.Pin) bool { return slices.Contains(nums, p.N) })
	m.focusN = m.pins[top].N
	m.scrollToFocus()
	if err := m.sess.Record(store.Event{Kind: store.EventRestored, Nums: nums}); err != nil {
		return m.flashErr(err)
	}
	return m.flash("Restored " + pinList(nums))
}

func (m *model) countWatchers() int {
	if m.watcherCount == nil {
		return 0
	}
	return m.watcherCount()
}

const noWatchers = "No watchers, so a message would reach no one"

// targets are the pins an action applies to: the selected ones, or else the focused one.
func (m *model) targets() []int {
	if len(m.selected) > 0 {
		return slices.Sorted(maps.Keys(m.selected))
	}
	if m.focusN > 0 {
		return []int{m.focusN}
	}
	return nil
}

// resolve resolves the given pins as one action, with the user's message when text isn't empty, and moves focus to
// the pin that took the place of the topmost.
func (m *model) resolve(text string, nums ...int) tea.Cmd {
	top := -1
	var step []store.Pin
	for _, n := range nums {
		i := indexOf(m.pins, n)
		if i < 0 {
			continue
		}
		resolved, wasOpen, err := m.sess.Resolve(n)
		if err != nil {
			return m.flashErr(err)
		}
		if top < 0 || i < top {
			top = i
		}
		// A pin someone else resolved in the meantime goes from the screen, but it isn't this action's to undo. Undo
		// restores the text the pin held when resolved: an agent may have edited it since the TUI last reread it.
		if wasOpen {
			if resolved != m.pins[i].Text {
				m.edited[n] = true
			}
			step = append(step, store.Pin{N: n, Text: resolved})
		}
		m.pins = slices.Delete(m.pins, i, i+1)
		delete(m.selected, n)
	}
	if top >= 0 {
		switch {
		case len(m.pins) == 0:
			m.focusN = 0
		case top < len(m.pins):
			m.focusN = m.pins[top].N
		default:
			m.focusN = m.pins[len(m.pins)-1].N
		}
		m.scrollToFocus()
	}
	if len(step) == 0 {
		if text == "" {
			return nil
		}
		// Every pin was resolved elsewhere while the user wrote, which leaves the message to send on its own.
		if err := m.recordMessage(nums, text); err != nil {
			return m.flashErr(err)
		}
		return m.flash("Message sent about " + pinList(nums) + " (already resolved)")
	}
	m.undoSteps = append(m.undoSteps, step)
	resolved := make([]int, len(step))
	for i, p := range step {
		resolved[i] = p.N
	}
	if err := m.sess.Record(store.Event{Kind: store.EventResolved, Nums: resolved, Text: text}); err != nil {
		return m.flashErr(err)
	}
	if text != "" {
		return m.flash("Resolved " + pinList(resolved) + " with a message, u to undo")
	}
	return m.flash("Resolved " + pinList(resolved) + ", u to undo")
}

// pinList formats pin numbers as "#2, #3".
func pinList(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(parts, ", ")
}

// footerTimeout is how long a confirmation replaces the key hints.
const footerTimeout = 2 * time.Second

// footerExpired clears the footer message it was scheduled for.
type footerExpired struct{ seq int }

// flash shows msg in the footer until footerTimeout passes or another message replaces it.
func (m *model) flash(msg string) tea.Cmd {
	m.footer = msg
	m.footerSeq++
	seq := m.footerSeq
	return tea.Tick(footerTimeout, func(time.Time) tea.Msg { return footerExpired{seq} })
}

// flashErr shows err in the footer.
func (m *model) flashErr(err error) tea.Cmd { return m.flash("Error: " + err.Error()) }

// moveFocus shifts focus by delta pins, stopping at the first and last pin.
func (m *model) moveFocus(delta int) {
	if len(m.pins) == 0 {
		return
	}
	i := min(max(m.focusIndex()+delta, 0), len(m.pins)-1)
	m.focusN = m.pins[i].N
	m.scrollToFocus()
}

// jumpToFirst focuses the first pin and scrolls to the top.
func (m *model) jumpToFirst() {
	if len(m.pins) > 0 {
		m.focusN = m.pins[0].N
		m.scroll = 0
	}
}

// jumpToLast focuses the last pin and scrolls to the bottom.
func (m *model) jumpToLast() {
	if len(m.pins) > 0 {
		m.focusN = m.pins[len(m.pins)-1].N
		m.scroll = m.maxScroll()
	}
}

// scrollBy moves the view by delta lines, within the body.
func (m *model) scrollBy(delta int) {
	m.scroll = min(max(m.scroll+delta, 0), m.maxScroll())
}

func (m *model) maxScroll() int {
	return max(len(m.layoutBody().lines)-m.bodyHeight(), 0)
}

// scrollToFocus scrolls just enough to show the focused pin, or its top when it is taller than the view.
func (m *model) scrollToFocus() {
	i := m.focusIndex()
	if i < 0 {
		return
	}
	pin := m.layoutBody().pins[i]
	h := m.bodyHeight()
	switch {
	case pin.top < m.scroll || pin.height > h:
		m.scroll = pin.top
	case pin.top+pin.height > m.scroll+h:
		m.scroll = pin.top + pin.height - h
	}
	m.scrollBy(0)
}

// View implements tea.Model.
func (m *model) View() tea.View {
	l := m.layoutBody()
	body := l.lines
	switch {
	case m.confirmQuit:
		body = []string{fmt.Sprintf(" Discard %s? y/n", plural(len(m.pins), "open pin"))}
	case len(m.idle) > 0:
		body = m.idlePrompt()
	case m.deleted:
		body = []string{" Session deleted"}
	case len(m.pins) == 0:
		body = []string{" No pins yet"}
	}
	lines := []string{m.header(), ""}
	if m.showsSortBar() {
		// As wide as a pin, which overflows a pane narrower than its smallest width, but cut to the pane.
		w := min(m.pinWidth(), m.width-1)
		lines = append(lines, sortBar(w, m.order, m.dark), pinsAboveLine(w, m.pinsAbove(l)))
	}
	lines = append(lines, m.window(body)...)
	lines = append(lines, footerLine(m.width, m.footer, m.settings))
	if m.dialog != nil {
		// Behind a dialog nothing reacts, so it is drawn without its colours, as disabled.
		for i, line := range lines {
			lines[i] = dimStyle.Render(ansi.Strip(line))
		}
		lines = m.drawDialogs(lines)
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// drawDialogs draws the open dialog over the screen lines. A message dialog written from the full pin goes under
// that pin, so the pin stays readable while the user writes about it; in a pane too short for both, only the
// message dialog shows.
func (m *model) drawDialogs(lines []string) []string {
	box := m.dialog.box(m)
	if d, ok := m.dialog.(*messageDialog); ok && d.back != nil {
		if pin := d.back.box(m); len(pin)+len(box) <= m.height-2 {
			return stack(lines, m.width, pin, box)
		}
	}
	return overlay(lines, m.width, box)
}

// header shows the session ID badge followed by what describes the session, and the counts at the right edge.
func (m *model) header() string {
	var labels []string
	if m.sess.Memory() {
		labels = append(labels, "in memory only")
	}
	if len(m.selected) > 0 {
		labels = append(labels, fmt.Sprintf("%d selected", len(m.selected)))
	}
	if m.notice != "" {
		labels = append(labels, noticeStyle.Render(m.notice))
	}
	return headerLine(m.width, m.sess.ID(), labels, len(m.pins), m.watchers)
}

// headerSep separates the parts of the header.
const headerSep = " · "

// headerLine lays out a header width columns wide: the session ID badge and the labels on the left, the counts at
// the right edge.
func headerLine(width int, id string, labels []string, open, watchers int) string {
	sep := dimStyle.Render(headerSep)
	left := append([]string{idStyle.Render(idBadge(id))}, labels...)
	right := fmt.Sprintf("%d open", open) + sep + plural(watchers, "watcher")
	l := " " + strings.Join(left, sep)
	// A narrow pane cuts the left part, since the counts are what changes.
	room := width - 1 - ansi.StringWidth(right) - 2
	if ansi.StringWidth(l) > room {
		l = ansi.Truncate(l, max(room, 0), "…")
	}
	return l + strings.Repeat(" ", max(room-ansi.StringWidth(l), 0)+2) + right + " "
}

func idBadge(id string) string { return " " + id + " ⧉ " }

// bodyTop is the screen line of the body's first line: under the sort bar and the pins-above line, or, while
// something takes the pins' place, under the header's blank line.
func (m *model) bodyTop() int {
	if m.showsSortBar() {
		return pinsAboveY + 1
	}
	return 2
}

// onClick acts on what is drawn at screen cell (x, y): the session ID badge in the header, the sort button, the
// pins-above line, a pin's number or Resolve, or the Help button in the footer.
func (m *model) onClick(x, y int) tea.Cmd {
	if y == 0 {
		if x >= 1 && x < 1+ansi.StringWidth(idBadge(m.sess.ID())) {
			return m.copy(m.sess.ID())
		}
		return nil
	}
	if y == sortBarY && m.showsSortBar() {
		if x0 := 1 + ansi.StringWidth(sortLabel); x >= x0 && x < x0+ansi.StringWidth(sortButton(m.order)) {
			m.flipOrder()
		}
		return nil
	}
	if y == pinsAboveY && m.showsSortBar() {
		if m.pinsAbove(m.layoutBody()) > 0 {
			m.jumpToFirst()
		}
		return nil
	}
	if y == m.height-1 {
		if x >= 1 && x < 1+len(helpButton) {
			m.dialog = &helpDialog{}
		}
		return nil
	}
	row := y - m.bodyTop()
	if row < 0 || row >= m.bodyHeight() || m.prompting() {
		return nil
	}
	l := m.layoutBody()
	line := m.visibleStart(len(l.lines)) + row
	var hit action
	for _, r := range l.regions {
		if r.line == line && x >= r.x0 && x < r.x1 {
			hit = r.action
		}
	}
	if hit.kind == resolvePin {
		m.lastClick = click{}
		return m.resolve("", hit.n)
	}
	n := 0
	for i, span := range l.pins {
		if line >= span.top && line < span.top+span.height {
			n = m.pins[i].N
		}
	}
	if n > 0 {
		// Not scrolled into view: the pin is under the pointer already, and a drag may be starting on it.
		m.focusN = n
	}
	// The second click of a double click opens the pin instead of acting again.
	now := m.now()
	if n > 0 && m.lastClick.n == n && now.Sub(m.lastClick.at) <= doubleClick {
		m.lastClick = click{}
		m.focusN = n
		m.dialog = &pinView{n: n}
		return nil
	}
	m.lastClick = click{n: n, at: now}
	if hit.kind == copyPin {
		return m.copy(fmt.Sprintf("#%d", hit.n))
	}
	return nil
}

// click is a click on pin n at a moment.
type click struct {
	n  int
	at time.Time
}

// doubleClick is the longest time between the two clicks of a double click.
const doubleClick = 400 * time.Millisecond

// visibleStart is the first body line on screen, for a body of n lines.
func (m *model) visibleStart(n int) int { return min(m.scroll, max(n-m.bodyHeight(), 0)) }

// bodyHeight is the number of lines between the body's top and the footer.
func (m *model) bodyHeight() int { return max(m.height-m.bodyTop()-1, 1) }

// window returns the visible part of the body, padded so the footer sits on the last line.
func (m *model) window(body []string) []string {
	h := m.bodyHeight()
	start := m.visibleStart(len(body))
	visible := body[start:min(start+h, len(body))]
	for len(visible) < h {
		visible = append(visible, "")
	}
	return visible
}

// pinsAboveY is the screen line of the pins-above line, between the sort bar and the pins.
const pinsAboveY = sortBarY + 1

// pinsAbove is how many pins start above the view, so are hidden or cut at the top.
func (m *model) pinsAbove(l layout) int {
	start := m.visibleStart(len(l.lines))
	n := 0
	for _, p := range l.pins {
		if p.top < start {
			n++
		}
	}
	return n
}

// pinsAboveLine lays out the line between the sort bar and the pins, width columns wide after a column of margin:
// blank at the top of the pins, and once they are scrolled, how many are above the view, centred in a dotted rule.
func pinsAboveLine(width, n int) string {
	if n == 0 {
		return ""
	}
	label := " ↑ " + plural(n, "pin") + " above, click to go to top "
	left := max((width-ansi.StringWidth(label))/2, 0)
	right := max(width-left-ansi.StringWidth(label), 0)
	line := dimStyle.Render(strings.Repeat("┄", left)) + focusStyle.Render(label) +
		dimStyle.Render(strings.Repeat("┄", right))
	return marginLine(line, width)
}

// footerLine lays out a footer width columns wide: the Help button and the last action's confirmation on the left,
// the states of copy on select and the bell at the right edge. A narrow pane drops the state of copy on select first,
// as the header cuts its left part, and then the bell's.
func footerLine(width int, message string, settings store.Settings) string {
	l := " " + helpButton
	if message != "" {
		l += "  " + message
	}
	bell := onOff("bell", settings.Bell)
	for _, state := range []string{onOff("copy on select", settings.CopyOnSelect) + headerSep + bell, bell} {
		if room := width - 1 - ansi.StringWidth(state) - 2; ansi.StringWidth(l) <= room {
			return l + strings.Repeat(" ", room-ansi.StringWidth(l)+2) + dimStyle.Render(state) + " "
		}
	}
	// A confirmation lasts seconds, so it takes the states' place rather than being cut.
	return ansi.Truncate(l, max(width-1, 0), "…")
}

// onOff formats a toggle's state, e.g. "bell: off".
func onOff(name string, on bool) string {
	if on {
		return name + ": on"
	}
	return name + ": off"
}
