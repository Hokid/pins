package tui

import (
	"cmp"
	"slices"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hokid/pins/internal/store"
)

// sortOrder is the order the screen shows the pins in, by pin number.
type sortOrder bool

const (
	oldestFirst sortOrder = false
	newestFirst sortOrder = true
)

// showsSortBar reports whether the sort bar is drawn: always over the pins, but not over what takes their place.
func (m *model) showsSortBar() bool { return !m.prompting() && !m.deleted }

// sortBarY is the screen line of the sort bar, under the header and a blank line.
const sortBarY = 2

// sortLabel is the start of the sort bar, before its button.
const sortLabel = " Sort  "

// sortButton shows the order of the pins and switches it: ↑ for ascending pin numbers, the oldest first.
func sortButton(order sortOrder) string {
	if order == newestFirst {
		return "[ Pin number ↓ ]"
	}
	return "[ Pin number ↑ ]"
}

// sortBar lays out the sort bar: a tinted strip width columns wide, after a column of margin, cut with … when that is
// too narrow for its label and button.
func sortBar(width int, order sortOrder, dark bool) string {
	bg, fg := lipgloss.Color("236"), lipgloss.Color("245")
	if !dark {
		bg, fg = lipgloss.Color("254"), lipgloss.Color("243")
	}
	strip := lipgloss.NewStyle().Background(bg)
	button := padTo(sortButton(order), width-ansi.StringWidth(sortLabel))
	return " " + ansi.Truncate(strip.Foreground(fg).Render(sortLabel)+strip.Render(button), max(width, 0), "…")
}

// screenCmp compares pin numbers a and b by where the screen shows them: negative when a is above b.
func (m *model) screenCmp(a, b int) int {
	if m.order == newestFirst {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// inScreenOrder sorts pins the way the screen shows them.
func (m *model) inScreenOrder(pins []store.Pin) {
	slices.SortFunc(pins, func(p, q store.Pin) int { return m.screenCmp(p.N, q.N) })
}

// flipOrder switches between showing the oldest and the newest pin first. Focus and the selection stay on their pins.
func (m *model) flipOrder() {
	m.order = !m.order
	slices.Reverse(m.pins)
	m.scrollToFocus()
}

// setPins replaces the pins with a reread list in screen order. Newest first, a view scrolled down from the top stays
// still while pins above it come and go; at the top, new pins push the rest down.
func (m *model) setPins(pins []store.Pin) {
	l := m.layoutBody()
	start := m.visibleStart(len(l.lines))
	if m.order == oldestFirst || start == 0 {
		m.pins = pins
		return
	}
	// The view starts cut lines into pin first, so only the lines before that pin move it.
	i := slices.IndexFunc(l.pins, func(s pinSpan) bool { return s.top+s.height > start })
	first, cut := m.pins[i].N, start-l.pins[i].top
	m.pins = pins
	l = m.layoutBody()
	top := len(l.lines)
	if j := slices.IndexFunc(pins, func(p store.Pin) bool { return m.screenCmp(p.N, first) >= 0 }); j >= 0 {
		top = l.pins[j].top
	}
	m.scroll = top + cut
	m.scrollBy(0)
}
