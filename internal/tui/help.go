package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hokid/pins/internal/store"
)

// helpButton opens the help dialog; the footer always starts with it.
const helpButton = "[ ? Help ]"

var (
	headingStyle = lipgloss.NewStyle().Bold(true)
	// markerStyle sets the guide's reference numbers apart from the sample screen they point into.
	markerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3"))
)

// helpDialog is the open help: the page shown when the pane is too narrow for both columns, and how far the dialog
// is scrolled when the pane is too short for it.
type helpDialog struct{ page, scroll int }

// helpPage is what the help dialog shows at the pane's size, before scrolling.
type helpPage struct {
	title string
	lines []string
	width int  // the box's outer width
	paged bool // the two columns are shown one at a time
}

// current is the page the help dialog shows at the pane's size.
func (h *helpDialog) current(m *model) helpPage {
	left, right := shortcutsColumn(), guideColumn(m.dark)
	lw, rw := widest(left), widest(right)
	if both := 4 + lw + 3 + rw; both <= m.width {
		var lines []string
		for i := range max(len(left), len(right)) {
			lines = append(lines, padTo(lineAt(left, i), lw)+"   "+lineAt(right, i))
		}
		return helpPage{title: "Help", lines: lines, width: both}
	}
	// A page's title names it, so its heading is left out.
	if h.page == 0 {
		return helpPage{title: "Help: Keyboard shortcuts", lines: left[1:], width: 4 + lw, paged: true}
	}
	if 4+rw > m.width {
		// A cut sample screen would only mislead, so the page says what it needs instead.
		note := []string{fmt.Sprintf("The screen guide needs %d columns;", 4+rw), "widen the pane to see it."}
		return helpPage{title: "Help: Screen guide", lines: note, width: 4 + widest(note), paged: true}
	}
	return helpPage{title: "Help: Screen guide", lines: right[1:], width: 4 + rw, paged: true}
}

// layout fits page p in the pane: the hint lines under the box, and how many of the page's lines fit beside the
// box's borders, those hints, and the header and footer it leaves visible.
func (h *helpDialog) layout(m *model, p helpPage) (hints []string, rows int) {
	keys := []string{"{Esc} or {?} to close"}
	if p.paged {
		keys = []string{"{Tab} next page", "{Esc} or {?} to close"}
	}
	return fitDialog(keys, len(p.lines), m.width-4, m.height)
}

// fitDialog wraps a dialog's hint keys to the box's inner width, adding the scroll hint when its n lines of content
// don't fit in a pane height lines high, and returns them with how many lines of content fit. The box leaves the
// header and the footer visible, and its borders and the divider above the hints take a line each.
func fitDialog(keys []string, n, width, height int) (hints []string, rows int) {
	return fitHints(func(keys []string) []string { return hintLines(keys, width) }, keys, n, height)
}

// fitHints is fitDialog with the keys laid out into hint lines by linesOf.
func fitHints(linesOf func(keys []string) []string, keys []string, n, height int) (hints []string, rows int) {
	hints = linesOf(keys)
	if rows = max(height-5-len(hints), 1); n > rows {
		hints = linesOf(append([]string{"{↑↓} scroll"}, keys...))
		rows = max(height-5-len(hints), 1)
	}
	return hints, rows
}

func (h *helpDialog) box(m *model) []string {
	p := h.current(m)
	hints, rows := h.layout(m, p)
	lines := p.lines
	if len(lines) > rows {
		s := min(h.scroll, len(lines)-rows)
		lines = lines[s : s+rows]
	}
	return drawBox(p.title, lines, min(max(p.width, widest(hints)+4), m.width), hints)
}

func (h *helpDialog) scrollBy(m *model, delta int) {
	p := h.current(m)
	_, rows := h.layout(m, p)
	h.scroll = min(max(h.scroll+delta, 0), max(len(p.lines)-rows, 0))
}

func (h *helpDialog) onKey(m *model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "?", "q", "ctrl+c":
		m.dialog = nil
	case "tab", "shift+tab":
		if h.current(m).paged {
			h.page, h.scroll = 1-h.page, 0
		}
	case "down", "j":
		h.scrollBy(m, 1)
	case "up", "k":
		h.scrollBy(m, -1)
	}
	return nil
}

func shortcutsColumn() []string {
	keys := [][2]string{
		{"↑↓ j k", "move between pins"},
		{"PgUp PgDn", "scroll a page"},
		{"g G Home End", "first pin, last pin"},
		{"O", "show newest/oldest pin first"},
		{"space", "select"},
		{"esc", "clear the selection"},
		{"r enter", "resolve"},
		{"o", "open the pin in full"},
		{"a", "write a message"},
		{"u", "undo"},
		{"c", "copy the session ID"},
		{"y", "copy the pin number"},
		{"b", "turn the bell on/off"},
		{"s", "turn copy on select on/off"},
		{"?", "this help"},
		{"q", "quit"},
	}
	mouse := [][2]string{
		{"click a pin", "focus it"},
		{"click Resolve", "resolve that pin"},
		{"click #N", "copy the pin number"},
		{"click the ID", "copy the session ID"},
		{"click Pin number", "show newest/oldest pin first"},
		{"click pins above", "go to the first pin"},
		{"click Help", "this help"},
		{"double-click", "open the pin in full"},
		{"drag on text", "copy it (copy on select)"},
		{"wheel", "scroll"},
	}
	controls := [][2]string{
		{"c", "turn controls on/off"},
		{"tab shift+tab", "move between controls"},
		{"space", "toggle the focused checkbox"},
		{"click a checkbox", "toggle it while controls on"},
	}
	// One second column for all the tables, so they read as one list.
	col := 0
	for _, r := range slices.Concat(keys, mouse, controls) {
		col = max(col, ansi.StringWidth(r[0])+2)
	}
	lines := []string{headingStyle.Render("Keyboard shortcuts")}
	for _, r := range keys {
		lines = append(lines, padTo(r[0], col)+r[1])
	}
	lines = append(lines, "", headingStyle.Render("Mouse"))
	for _, r := range mouse {
		lines = append(lines, padTo(r[0], col)+r[1])
	}
	lines = append(lines, "", headingStyle.Render("Full pin controls (checkboxes)"))
	for _, r := range controls {
		lines = append(lines, padTo(r[0], col)+r[1])
	}
	return lines
}

// guideWidth is the width of the sample screen in the guide, just wide enough for its header.
const guideWidth = 45

// The parts of the screen the guide points at, numbered in the order it describes them.
const (
	partID = iota + 1
	partSelected
	partOpen
	partWatchers
	partSort
	partPinsAbove
	partFocused
	partChecked
	partResolve
	partBoxes
	partFooter
	partLines
)

// guideColumn draws a sample screen scrolled past its first pin, with the TUI's own header, sort bar, pins-above line
// and pin drawing, numbered markers pointing at its parts, and what each number is.
func guideColumn(dark bool) []string {
	const id = "cymbal"
	counts := "3 open" + headerSep + "1 watcher"
	headerMarks := markerRow(partID,
		1,
		1+ansi.StringWidth(idBadge(id)+headerSep),
		guideWidth-1-ansi.StringWidth(counts),
		guideWidth-1-ansi.StringWidth("1 watcher"),
	)
	lines := []string{headingStyle.Render("Screen guide"), headerMarks, headerLine(guideWidth, id, []string{"1 selected"}, 3, 1), ""}
	lines = append(lines,
		padTo(sortBar(guideWidth-2, oldestFirst, dark), guideWidth)+marker(partSort),
		padTo(pinsAboveLine(guideWidth-2, 1), guideWidth)+marker(partPinsAbove),
	)

	focused, _ := drawPin(2, []string{"Which database?"}, 14, guideWidth-2, pinState{focused: true})
	focused[0] = padTo(focused[0], guideWidth) + marker(partFocused)
	focused[len(focused)-1] = padTo(focused[len(focused)-1], guideWidth) + marker(partLines)
	lines = append(lines, focused...)

	body := dimTicked([]string{"Approve the schema", tickedMark + "add users.email", untickedMark + "drop legacy_id"})
	selected, regions := drawPin(3, body, 0, guideWidth-2, pinState{selected: true, edited: true})
	selected[2] = padTo(selected[2], guideWidth) + marker(partBoxes)
	// The ✓ follows the corner, the border and a space; Resolve is the pin's second clickable region.
	lines = append(lines, markerRow(partChecked, 1+ansi.StringWidth("╭─ "), regions[1].x0))
	lines = append(lines, selected...)
	lines = append(lines, footerLine(guideWidth, "", store.Settings{})+marker(partFooter), "")

	for _, d := range []struct {
		part int
		text []string
	}{
		{partID, []string{"Session ID: click it or press c to copy"}},
		{partSelected, []string{"Selected pins: space selects, r resolves", "all of them at once"}},
		{partOpen, []string{"Open pins in this session"}},
		{partWatchers, []string{"Watchers: programs following this session,", "usually your agent. A message needs one"}},
		{partSort, []string{"Sort: click Pin number or press O to show", "the newest or the oldest pin first"}},
		{partPinsAbove, []string{"Pins above the view, once you scroll down:", "click it or press g to go to the first pin"}},
		{partFocused, []string{"Focused pin: heavy border, ↑↓ moves focus"}},
		{partChecked, []string{
			"✓ marks a selected pin; #3 is its number,", "click it to copy; edited: your agent", "changed its text",
		}},
		{partResolve, []string{"Resolve this pin only"}},
		{partBoxes, []string{"Checkboxes: a ticked one is dimmed. In the", "full pin, press c, then space ticks one"}},
		{partFooter, []string{
			"Footer: this help, whether copy on select", "and the bell are on, and for a moment what", "your last action did",
		}},
		{partLines, []string{
			fmt.Sprintf("A pin shows up to %d lines: o or a", pinLines), "double-click opens the whole pin",
		}},
	} {
		// The numbers are right-aligned in two columns, so the text after them lines up.
		n := marker(d.part)
		lines = append(lines, strings.Repeat(" ", 2-ansi.StringWidth(n))+n+" "+d.text[0])
		for _, t := range d.text[1:] {
			lines = append(lines, "   "+t)
		}
	}
	return lines
}

// marker is reference number n, set apart from the sample screen.
func marker(n int) string { return markerStyle.Render(strconv.Itoa(n)) }

// markerRow puts consecutive reference numbers, starting at first, at the given columns.
func markerRow(first int, xs ...int) string {
	var b strings.Builder
	at := 0
	for i, x := range xs {
		b.WriteString(strings.Repeat(" ", max(x-at, 0)))
		n := marker(first + i)
		b.WriteString(n)
		at = x + ansi.StringWidth(n)
	}
	return b.String()
}

func widest(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

func padTo(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}
