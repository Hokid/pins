package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// pinView is a pin open in full, in a dialog that scrolls when the text is longer than the pane.
type pinView struct{ n, scroll int }

// pinViewWidth is the dialog's outer width: a pin's width, but never wider than the pane.
func (m *model) pinViewWidth() int { return min(m.pinWidth(), m.width) }

// message is the message dialog written about the pin while it is open, if any.
func (v *pinView) message(m *model) *messageDialog {
	if d, ok := m.dialog.(*messageDialog); ok && d.back == v {
		return d
	}
	return nil
}

// layout fits the pin's lines of text in the pane: the hint lines inside the box, and how many lines of text fit.
// A message dialog under the pin takes the lower part of the pane and the keys, so the pin then shows no hints.
func (v *pinView) layout(m *model, lines int) (hints []string, rows int) {
	if d := v.message(m); d != nil {
		return nil, max(m.height-len(d.box(m))-4, 1)
	}
	return fitDialog([]string{"{r} resolve", "{a} message", "{Esc} close"}, lines, m.pinViewWidth()-4, m.height)
}

// rows is how many lines of the pin's text fit at once.
func (v *pinView) rows(m *model) int {
	_, rows := v.layout(m, len(v.lines(m)))
	return rows
}

// lines is the pin's full text, rendered at the dialog's width.
func (v *pinView) lines(m *model) []string {
	if i := indexOf(m.pins, v.n); i >= 0 {
		return m.markdown(v.n, m.pins[i].Text, m.pinViewWidth()-4)
	}
	return nil
}

func (v *pinView) scrollBy(m *model, delta int) {
	v.scroll = min(max(v.scroll+delta, 0), max(len(v.lines(m))-v.rows(m), 0))
}

func (v *pinView) box(m *model) []string {
	lines := v.lines(m)
	hints, rows := v.layout(m, len(lines))
	if s := m.sel; s != nil && s.inView && s.n == v.n {
		lines = s.highlight(lines)
	}
	label := ""
	if len(lines) > rows {
		s := min(v.scroll, len(lines)-rows)
		label = fmt.Sprintf("lines %d–%d of %d", s+1, s+rows, len(lines))
		lines = lines[s : s+rows]
	}
	// The dialog keeps the pane's height whatever the pin's length, so it reads as a view, not a popup.
	for len(lines) < rows {
		lines = append(lines, "")
	}
	style := focusStyle
	if v.message(m) != nil {
		// The keys go to the message dialog under the pin, so its border is the accent-coloured one.
		style = dimStyle
	}
	title := fmt.Sprintf("#%d", v.n)
	if m.edited[v.n] {
		title += " edited"
	}
	return drawLabelledBox(style, title, label, lines, m.pinViewWidth(), hints)
}

func (v *pinView) onKey(m *model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "o", "ctrl+c":
		m.dialog = nil
	case "down", "j":
		v.scrollBy(m, 1)
	case "up", "k":
		v.scrollBy(m, -1)
	case "pgdown":
		v.scrollBy(m, v.rows(m))
	case "pgup":
		v.scrollBy(m, -v.rows(m))
	case "G", "end":
		v.scrollBy(m, len(v.lines(m)))
	case "g", "home":
		v.scroll = 0
	case "r":
		m.dialog = nil
		return m.resolve("", v.n)
	case "a":
		if m.watchers == 0 {
			return m.flash(noWatchers)
		}
		return m.openMessageDialog([]int{v.n}, v)
	}
	return nil
}
