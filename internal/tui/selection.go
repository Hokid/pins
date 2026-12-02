package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// selection is a stretch of one pin's text chosen by dragging over it while copy on select is on. Its ends are lines of
// the pin's rendered text and cell columns within them.
type selection struct {
	n        int  // the pin
	inView   bool // in the full pin view rather than the list
	from, to textPos
	// done means the drag ended and the text was copied. The stretch stays highlighted until the next key or click.
	done bool
}

type textPos struct{ line, col int }

var selStyle = lipgloss.NewStyle().Reverse(true)

// frame is where a pin's text sits on screen: its rendered lines, the screen cell where the first visible line
// starts, and which lines are visible.
type frame struct {
	lines       []string
	x, y        int
	first, rows int
}

// pos is the text position under screen cell (x, y), held to the visible lines: above them it is the start of the
// first, below them the end of the last.
func (f frame) pos(x, y int) textPos {
	switch r := y - f.y; {
	case f.rows == 0:
		return textPos{}
	case r < 0:
		return textPos{f.first, 0}
	case r >= f.rows:
		last := f.first + f.rows - 1
		return textPos{last, textWidth(f.lines[last])}
	default:
		return textPos{f.first + r, max(x-f.x, 0)}
	}
}

// contains reports whether screen cell (x, y) is on the frame's visible text, a box width cells wide.
func (f frame) contains(x, y, width int) bool {
	return y >= f.y && y < f.y+f.rows && x >= f.x && x < f.x+width
}

// listFrame is where pin n's text is in the list.
func (m *model) listFrame(n int) (frame, bool) {
	i := indexOf(m.pins, n)
	if i < 0 {
		return frame{}, false
	}
	return m.pinFrame(m.layoutBody(), i), true
}

// pinFrame is where the text of the i-th pin is in the list laid out as l. Only the lines on screen count, since the
// list may have scrolled part of the pin away.
func (m *model) pinFrame(l layout, i int) frame {
	span := l.pins[i]
	// The screen line of the pin's first line of text, under its top border; it may be above or below the body.
	top := m.bodyTop()
	y := top + span.top + 1 - m.visibleStart(len(l.lines))
	first := max(top-y, 0)
	end := min(span.height-2, top+m.bodyHeight()-y)
	return frame{
		lines: m.markdown(m.pins[i].N, m.pins[i].Text, m.pinWidth()-4),
		x:     pinTextX,
		y:     y + first,
		first: first,
		rows:  max(end-first, 0),
	}
}

// viewFrame is where the text of the full pin is, while it is on screen.
func (m *model) viewFrame() (*pinView, frame, bool) {
	var v *pinView
	switch d := m.dialog.(type) {
	case *pinView:
		v = d
	case *messageDialog:
		// In a pane too short for both dialogs the pin isn't drawn.
		if d.back == nil || len(d.back.box(m))+len(d.box(m)) > m.height-2 {
			return nil, frame{}, false
		}
		v = d.back
	}
	if v == nil {
		return nil, frame{}, false
	}
	lines := v.lines(m)
	_, rows := v.layout(m, len(lines))
	// The pin's box always starts on the line under the header; its text is inside the border and a space.
	return v, frame{
		lines: lines,
		x:     max((m.width-m.pinViewWidth())/2, 0) + 2,
		y:     2,
		first: min(v.scroll, max(len(lines)-rows, 0)),
		rows:  min(rows, len(lines)),
	}, true
}

// frameOf is where the text of the selection's pin is on screen.
func (m *model) frameOf(s *selection) (frame, bool) {
	if s.inView {
		v, f, ok := m.viewFrame()
		return f, ok && v.n == s.n
	}
	return m.listFrame(s.n)
}

// onPress handles a press of the left button: a click on what is under it, a tick on a checkbox of the full pin while
// its controls are on, and with copy on select on, the start of a drag over a pin's text.
func (m *model) onPress(x, y int) tea.Cmd {
	m.sel = nil
	if m.dialog != nil {
		v, f, ok := m.viewFrame()
		if !ok || !f.contains(x, y, m.pinViewWidth()-4) {
			return nil
		}
		// The checkboxes answer only while the pin has the keys, not a message dialog under it.
		if m.dialog == v {
			if cmd, hit := v.clickBox(m, f.pos(x, y)); hit {
				return cmd
			}
		}
		if m.settings.CopyOnSelect {
			m.sel = &selection{n: v.n, inView: true, from: f.pos(x, y), to: f.pos(x, y)}
		}
		return nil
	}
	cmd := m.onClick(x, y)
	// A click that opened a dialog, such as a double click, starts no drag.
	top := m.bodyTop()
	if !m.settings.CopyOnSelect || m.dialog != nil || m.prompting() || y < top || y >= top+m.bodyHeight() {
		return cmd
	}
	l := m.layoutBody()
	for i, p := range m.pins {
		if f := m.pinFrame(l, i); f.contains(x, y, m.pinWidth()-4) {
			m.sel = &selection{n: p.N, from: f.pos(x, y), to: f.pos(x, y)}
		}
	}
	return cmd
}

// dragTo moves the free end of the selection being dragged to screen cell (x, y). Dragging past the top or the
// bottom of the full pin scrolls it a line.
func (m *model) dragTo(x, y int) {
	s := m.sel
	if s == nil || s.done {
		return
	}
	f, ok := m.frameOf(s)
	if !ok {
		m.sel = nil
		return
	}
	if s.inView {
		v, _, _ := m.viewFrame()
		switch {
		case y < f.y:
			v.scrollBy(m, -1)
		case y >= f.y+f.rows:
			v.scrollBy(m, 1)
		}
		_, f, _ = m.viewFrame()
	}
	s.to = f.pos(x, y)
}

// endDrag copies the dragged-over text when the button is released. A press and release on one cell is a click,
// which selects nothing.
func (m *model) endDrag(x, y int) tea.Cmd {
	m.dragTo(x, y)
	s := m.sel
	if s == nil || s.done {
		return nil
	}
	f, ok := m.frameOf(s)
	text := ""
	if ok && s.from != s.to {
		text = s.text(f.lines)
	}
	if strings.TrimSpace(text) == "" {
		m.sel = nil
		return nil
	}
	s.done = true
	a, b := s.ordered()
	return tea.Batch(m.fx.Copy(text), m.flash("Copied "+plural(b.line-a.line+1, "line")))
}

// ordered returns the selection's ends, the earlier first.
func (s *selection) ordered() (a, b textPos) {
	a, b = s.from, s.to
	if b.line < a.line || b.line == a.line && b.col < a.col {
		a, b = b, a
	}
	return a, b
}

// cols is the span of columns selected on line i, whose text is width cells wide. The cell under the pointer counts
// as selected, as in a terminal.
func (s *selection) cols(i, width int) (c0, c1 int) {
	a, b := s.ordered()
	c0, c1 = 0, width
	if i == a.line {
		c0 = a.col
	}
	if i == b.line {
		c1 = min(b.col+1, width)
	}
	return min(c0, width), c1
}

// textWidth is the width of a line's text, without the spaces that pad it to the pin's width.
func textWidth(line string) int { return ansi.StringWidth(strings.TrimRight(ansi.Strip(line), " ")) }

// highlight draws the selected stretch of a pin's lines in reverse video.
func (s *selection) highlight(lines []string) []string {
	a, b := s.ordered()
	out := slices.Clone(lines)
	for i := max(a.line, 0); i <= b.line && i < len(out); i++ {
		l := out[i]
		if c0, c1 := s.cols(i, textWidth(l)); c0 < c1 {
			out[i] = ansi.Cut(l, 0, c0) + selStyle.Render(ansi.Strip(ansi.Cut(l, c0, c1))) + ansi.TruncateLeft(l, c1, "")
		}
	}
	return out
}

// text is the selected stretch of a pin's lines as plain text, a line break between lines.
func (s *selection) text(lines []string) string {
	a, b := s.ordered()
	var parts []string
	for i := max(a.line, 0); i <= b.line && i < len(lines); i++ {
		part := ""
		if c0, c1 := s.cols(i, textWidth(lines[i])); c0 < c1 {
			part = strings.TrimRight(ansi.Cut(ansi.Strip(lines[i]), c0, c1), " ")
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "\n")
}
