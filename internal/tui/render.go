package tui

import (
	"fmt"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const resolveLabel = "[ Resolve ]"

// border is the set of box characters for one pin style.
type border struct{ h, v, tl, tr, bl, br string }

var (
	lightBorder = border{"─", "│", "╭", "╮", "╰", "╯"}
	heavyBorder = border{"━", "┃", "┏", "┓", "┗", "┛"}

	focusStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	noticeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	idStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("5"))
)

// region is a clickable span of one body line. Clicks are matched against regions, not Lip Gloss's compositor
// hit-testing, because the body scrolls.
type region struct {
	line, x0, x1 int // x1 is exclusive
	action       action
}

type action struct {
	kind actionKind
	n    int
}

type actionKind int

const (
	resolvePin actionKind = iota + 1
	copyPin
)

// pinSpan locates a pin within the body lines.
type pinSpan struct{ top, height int }

// layout is the rendered body: every pin's lines, where each pin sits, and what can be clicked.
type layout struct {
	lines   []string
	pins    []pinSpan
	regions []region
}

// marginLine puts s after a column of margin, cut with … to width columns.
func marginLine(s string, width int) string { return " " + ansi.Truncate(s, max(width, 0), "…") }

// pinWidth leaves one column of margin on each side of a pin.
func (m *model) pinWidth() int { return max(m.width-2, 24) }

func (m *model) layoutBody() layout {
	var l layout
	focus := m.focusIndex()
	for i, p := range m.pins {
		state := pinState{focused: i == focus, selected: m.selected[p.N], edited: m.edited[p.N]}
		lines, regs := m.renderPin(p.N, p.Text, state)
		top := len(l.lines)
		for _, r := range regs {
			r.line += top
			l.regions = append(l.regions, r)
		}
		l.pins = append(l.pins, pinSpan{top: top, height: len(lines)})
		l.lines = append(l.lines, lines...)
	}
	return l
}

// pinLines is the most lines of text a pin shows in the list; o or a double-click opens the rest.
const pinLines = 10

// pinState is what sets a pin's look apart: the focused pin has a heavy border, a selected one a ✓, and one whose
// text changed says so after its number.
type pinState struct{ focused, selected, edited bool }

// renderPin draws one of the session's pins, its text rendered as Markdown and cut to pinLines.
func (m *model) renderPin(n int, text string, state pinState) ([]string, []region) {
	width := m.pinWidth()
	body := m.markdown(n, text, width-4)
	hidden := max(len(body)-pinLines, 0)
	body = body[:len(body)-hidden]
	if m.sel != nil && !m.sel.inView && m.sel.n == n {
		body = m.sel.highlight(body)
	}
	return drawPin(n, body, hidden, width, state)
}

// pinTextX is the screen column where a pin's text starts in the list: after the margin, the border and a space.
const pinTextX = 3

// drawPin draws pin n with the given body lines in a bordered box width columns wide, with its number and the
// Resolve button in the top border, and the count of hidden lines in the bottom one. Each line starts with a column
// of margin.
func drawPin(n int, body []string, hidden, width int, state pinState) ([]string, []region) {
	b, style := lightBorder, dimStyle
	if state.focused {
		b, style = heavyBorder, focusStyle
	}
	inner := width - 4

	mark, edited := "", ""
	if state.selected {
		mark = "✓ "
	}
	if state.edited {
		edited = " edited"
	}
	left := fmt.Sprintf(" %s%s %s#%d%s ", b.tl, b.h, mark, n, edited)
	right := fmt.Sprintf(" %s %s%s", resolveLabel, b.h, b.tr)
	fill := max(width-ansi.StringWidth(left)+1-ansi.StringWidth(right), 1)
	top := style.Render(left) + style.Render(strings.Repeat(b.h, fill)) + style.Render(right)

	numX0 := 1 + ansi.StringWidth(b.tl+b.h+" "+mark)
	numX1 := numX0 + len(fmt.Sprintf("#%d", n))
	resolveX0 := ansi.StringWidth(left) + fill + 1
	regs := []region{
		{line: 0, x0: numX0, x1: numX1, action: action{copyPin, n}},
		{line: 0, x0: resolveX0, x1: resolveX0 + len(resolveLabel), action: action{resolvePin, n}},
	}

	lines := []string{top}
	for _, l := range body {
		pad := max(inner-ansi.StringWidth(l), 0)
		lines = append(lines, " "+style.Render(b.v)+" "+ansi.Truncate(l, inner, "")+strings.Repeat(" ", pad)+" "+style.Render(b.v))
	}
	label := ""
	if hidden > 0 {
		label = " " + plural(hidden, "more line") + " "
		if state.focused {
			label = " " + plural(hidden, "more line") + ": o to open "
		}
	}
	fillBottom := max(width-3-ansi.StringWidth(label), 0)
	lines = append(lines, " "+style.Render(b.bl+strings.Repeat(b.h, fillBottom)+label+b.h+b.br))
	return lines, regs
}

// rendered is a pin's text as markdown rendered it, kept with the text it was rendered from.
type rendered struct {
	text  string
	lines []string
}

// markdown renders a pin's text to lines of the given width, caching the result until the text changes.
func (m *model) markdown(n int, text string, width int) []string {
	key := fmt.Sprintf("%d/%d/%t", n, width, m.dark)
	if r, ok := m.mdCache[key]; ok && r.text == text {
		return r.lines
	}
	cfg := styles.DarkStyleConfig
	if !m.dark {
		cfg = styles.LightStyleConfig
	}
	// Pins supply their own padding, so drop Glamour's document margin.
	cfg.Document.Margin = new(uint(0))
	cfg.Task.Unticked, cfg.Task.Ticked = untickedMark, tickedMark
	out := text
	if r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(width)); err == nil {
		if rendered, err := r.Render(text); err == nil {
			out = rendered
		}
	}
	lines := dimTicked(trimBlankLines(strings.Split(out, "\n")))
	m.mdCache[key] = rendered{text, lines}
	return lines
}

// trimBlankLines drops the empty lines Glamour puts around a document.
func trimBlankLines(lines []string) []string {
	blank := func(s string) bool { return strings.TrimSpace(ansi.Strip(s)) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}
