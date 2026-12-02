package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/hokid/pins/internal/diff"
	"github.com/hokid/pins/internal/store"
)

// The markers Glamour draws for a task list's checkboxes. Checkboxes are found on the rendered lines by them.
const (
	untickedMark = "[ ] "
	tickedMark   = "[✓] "
)

// boxWidth is the width of a checkbox's marker without the space after it: the cells a click ticks it on.
const boxWidth = 3

// checkbox is a task list checkbox where a pin's rendered text draws it.
type checkbox struct {
	line, col int
	ticked    bool
}

// renderedBoxes finds the checkboxes on a pin's rendered lines: the lines whose text starts with a checkbox marker,
// after any indent and quote bars.
func renderedBoxes(lines []string) []checkbox {
	var boxes []checkbox
	for i, l := range lines {
		rest, col := afterIndent(ansi.Strip(l))
		switch {
		case strings.HasPrefix(rest, untickedMark):
			boxes = append(boxes, checkbox{line: i, col: col})
		case strings.HasPrefix(rest, tickedMark):
			boxes = append(boxes, checkbox{line: i, col: col, ticked: true})
		}
	}
	return boxes
}

// afterIndent is a plain line without its leading spaces and quote bars, and the column where the rest starts.
func afterIndent(plain string) (rest string, col int) {
	rest = plain
	for {
		switch {
		case strings.HasPrefix(rest, " "):
			rest = rest[1:]
		case strings.HasPrefix(rest, "│"):
			rest = rest[len("│"):]
		default:
			return rest, ansi.StringWidth(plain) - ansi.StringWidth(rest)
		}
	}
}

// sourceBoxes is where each task checkbox's "[" is in a pin's Markdown text, in the order they are drawn.
func sourceBoxes(src string) []int {
	b := []byte(src)
	doc := goldmark.New(goldmark.WithExtensions(extension.TaskList)).Parser().Parse(text.NewReader(b))
	var offsets []int
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		// A checkbox opens its item's first line of text, so that line starts at its "[".
		if _, ok := n.(*east.TaskCheckBox); ok && entering && n.Parent().Lines().Len() > 0 {
			offsets = append(offsets, n.Parent().Lines().At(0).Start)
		}
		return ast.WalkContinue, nil
	})
	return offsets
}

// toggleBox ticks the k-th checkbox in a pin's Markdown text, or unticks it, and reports whether there was one.
func toggleBox(src string, k int) (string, bool) {
	offsets := sourceBoxes(src)
	if k < 0 || k >= len(offsets) {
		return src, false
	}
	at := offsets[k] + 1
	mark := "x"
	if src[at] != ' ' {
		mark = " "
	}
	return src[:at] + mark + src[at+1:], true
}

// dimTicked dims the text of ticked items, wrapped lines included, so what is left to do stands out.
func dimTicked(lines []string) []string {
	boxes := renderedBoxes(lines)
	boxAt := map[int]bool{}
	for _, b := range boxes {
		boxAt[b.line] = true
	}
	out := slices.Clone(lines)
	for _, b := range boxes {
		if !b.ticked {
			continue
		}
		out[b.line] = dimFrom(lines[b.line], b.col+ansi.StringWidth(tickedMark))
		// Glamour starts an item's wrapped lines at its checkbox's column.
		for i := b.line + 1; i < len(lines) && !boxAt[i]; i++ {
			plain := ansi.Strip(lines[i])
			rest, col := afterIndent(plain)
			if strings.TrimSpace(rest) == "" || col != b.col || startsItem(rest) {
				break
			}
			out[i] = dimFrom(lines[i], col)
		}
	}
	return out
}

// dimFrom redraws a rendered line in dimStyle from column col on.
func dimFrom(line string, col int) string {
	return ansi.Truncate(line, col, "") + dimStyle.Render(strings.TrimRight(ansi.Strip(ansi.TruncateLeft(line, col, "")), " "))
}

// startsItem reports whether a rendered line's text starts a list item of its own: a bullet or a number.
func startsItem(rest string) bool {
	if strings.HasPrefix(rest, "• ") {
		return true
	}
	digits := len(rest) - len(strings.TrimLeft(rest, "0123456789"))
	return digits > 0 && strings.HasPrefix(rest[digits:], ". ")
}

// focusedBoxStyle marks the checkbox that Space ticks while controls are on.
var focusedBoxStyle = lipgloss.NewStyle().Reverse(true)

// drawFocus marks the checkbox b among the visible lines, the first of which is the pin's line first.
func drawFocus(lines []string, first int, b checkbox) []string {
	r := b.line - first
	if r < 0 || r >= len(lines) {
		return lines
	}
	l := lines[r]
	marker := ansi.Strip(ansi.Cut(l, b.col, b.col+boxWidth))
	lines[r] = ansi.Truncate(l, b.col, "") + focusedBoxStyle.Render(marker) + ansi.TruncateLeft(l, b.col+boxWidth, "")
	return lines
}

// checkboxes are the open pin's checkboxes, the controls of its text. A pin whose drawn checkboxes don't pair one for
// one with those in its Markdown, as when a code block shows a checkbox, has none: a tick could land on the wrong one.
func (v *pinView) checkboxes(m *model) []checkbox {
	text, ok := v.text(m)
	if !ok {
		return nil
	}
	boxes := renderedBoxes(v.lines(m))
	if len(boxes) != len(sourceBoxes(text)) {
		return nil
	}
	return boxes
}

// focused is the checkbox Space ticks: the focused one while controls are on.
func (v *pinView) focused(m *model) (int, checkbox, bool) {
	boxes := v.checkboxes(m)
	if !v.controls || len(boxes) == 0 {
		return 0, checkbox{}, false
	}
	// An edit from the agent may have taken checkboxes away since the focus moved.
	k := min(v.focus, len(boxes)-1)
	return k, boxes[k], true
}

// toggleControls turns the pin's controls on, focusing the first checkbox on screen, or off.
func (v *pinView) toggleControls(m *model) {
	boxes := v.checkboxes(m)
	if len(boxes) == 0 {
		return
	}
	v.controls = !v.controls
	if !v.controls {
		return
	}
	v.focus = 0
	for k, b := range boxes {
		if b.line >= v.scroll {
			v.focus = k
			break
		}
	}
	v.scrollTo(m, boxes[v.focus].line)
}

// moveFocus moves the focus delta checkboxes on, round to the other end after the last, and scrolls it into view.
func (v *pinView) moveFocus(m *model, delta int) {
	k, _, ok := v.focused(m)
	if !ok {
		return
	}
	boxes := v.checkboxes(m)
	v.focus = (k + delta + len(boxes)) % len(boxes)
	v.scrollTo(m, boxes[v.focus].line)
}

// scrollTo scrolls the pin just enough to show its line.
func (v *pinView) scrollTo(m *model, line int) {
	rows := v.rows(m)
	switch {
	case line < v.scroll:
		v.scroll = line
	case line >= v.scroll+rows:
		v.scroll = line - rows + 1
	}
}

// activate ticks or unticks the focused checkbox.
func (v *pinView) activate(m *model) tea.Cmd {
	k, _, ok := v.focused(m)
	if !ok {
		return nil
	}
	text, _ := v.text(m)
	if text, ok = toggleBox(text, k); !ok {
		return nil
	}
	return m.editPin(v.n, text)
}

// clickBox ticks or unticks the checkbox at text position p, if there is one and controls are on.
func (v *pinView) clickBox(m *model, p textPos) (tea.Cmd, bool) {
	if !v.controls {
		return nil, false
	}
	for k, b := range v.checkboxes(m) {
		if b.line == p.line && p.col >= b.col && p.col < b.col+boxWidth {
			v.focus = k
			return v.activate(m), true
		}
	}
	return nil, false
}

// editPin replaces pin n's text as the user's own edit. It is saved only if no one changed the pin since the TUI read
// it, and watchers get the change as a diff.
func (m *model) editPin(n int, text string) tea.Cmd {
	i := indexOf(m.pins, n)
	if i < 0 {
		return nil
	}
	old := m.pins[i].Text
	if err := m.sess.EditIf(n, old, text); errors.Is(err, store.ErrChanged) {
		return m.flash(fmt.Sprintf("#%d changed in the meantime; try again", n))
	} else if err != nil {
		return m.flashErr(err)
	}
	// The TUI's copy follows, so its own edit doesn't mark the pin edited.
	m.pins[i].Text = text
	if err := m.sess.Record(store.Event{Kind: store.EventEdited, Nums: []int{n}, Text: diff.Unified(old, text)}); err != nil {
		return m.flashErr(err)
	}
	return nil
}
