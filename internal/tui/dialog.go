package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hokid/pins/internal/store"
)

// dialog is a box drawn over the screen. While one is open it gets every key, and the screen behind it doesn't
// react.
type dialog interface {
	onKey(m *model, msg tea.KeyPressMsg) tea.Cmd
	scrollBy(m *model, delta int)
	box(m *model) []string
}

// messageDialog is the box where the user writes the agent a message about one or more pins.
type messageDialog struct {
	nums  []int
	area  textarea.Model
	width int
	// back is the full pin the dialog was opened from: it stays on screen above the dialog and returns when the
	// dialog closes.
	back *pinView
}

// openMessageDialog opens the message dialog about pins nums, over the full pin back when it was opened from there.
func (m *model) openMessageDialog(nums []int, back *pinView) tea.Cmd {
	width := min(max(m.width-4, 30), 72, m.width)
	if back != nil {
		// Under the pin, the dialog takes the pin's width, so the two line up.
		width = m.pinViewWidth()
	}
	area := textarea.New()
	area.ShowLineNumbers = false
	area.Prompt = ""
	// Enter sends, so a new line takes alt+enter, which also gets through a tmux without extended keys.
	area.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter"))
	area.DynamicHeight = true
	area.MinHeight = 3
	area.MaxHeight = 10
	area.SetWidth(width - 4)
	d := &messageDialog{nums: nums, area: area, width: width, back: back}
	m.dialog = d
	return d.area.Focus()
}

// close closes the dialog, going back to the full pin it was opened from, if any.
func (d *messageDialog) close(m *model) {
	m.dialog = nil
	if d.back != nil {
		m.dialog = d.back
	}
}

func (d *messageDialog) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	d.area, cmd = d.area.Update(msg)
	return cmd
}

func (d *messageDialog) onKey(m *model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		d.close(m)
		return nil
	case "enter":
		return m.sendMessage(d, false)
	case "ctrl+r":
		return m.sendMessage(d, true)
	}
	return d.update(msg)
}

// scrollBy scrolls the full pin above the dialog, if any: the text area itself grows with the message instead.
func (d *messageDialog) scrollBy(m *model, delta int) {
	if d.back != nil {
		d.back.scrollBy(m, delta)
	}
}

func (d *messageDialog) box(*model) []string {
	// Each group stays on one line; the two share a line when the dialog is wide enough.
	hints := hintLines([]string{"{Enter} send  {ctrl+r} send and resolve", "{alt+enter} new line  {Esc} cancel"}, d.width-4)
	return drawBox(fmt.Sprintf("Message about %s", pinList(d.nums)), strings.Split(d.area.View(), "\n"), d.width, hints)
}

// sendMessage sends the dialog's text to the agent, resolving the pins in the same action when asked. An empty
// message sends nothing and leaves the dialog open.
func (m *model) sendMessage(d *messageDialog, resolve bool) tea.Cmd {
	text := strings.TrimSpace(d.area.Value())
	if text == "" {
		return nil
	}
	// Checked again at sending: the last watcher may have gone while the user was typing. The text stays.
	if m.watchers = m.countWatchers(); m.watchers == 0 {
		return m.flash(noWatchers)
	}
	clear(m.selected)
	if resolve {
		// The pins are resolved, so the full pin the dialog came from closes with it.
		m.dialog = nil
		return m.resolve(text, d.nums...)
	}
	d.close(m)
	if err := m.recordMessage(d.nums, text); err != nil {
		return m.flashErr(err)
	}
	return m.flash("Message sent about " + pinList(d.nums))
}

// recordMessage records the user's message about pins nums for the session's watchers.
func (m *model) recordMessage(nums []int, text string) error {
	return m.sess.Record(store.Event{Kind: store.EventMessage, Nums: nums, Text: text})
}

// keyStyle sets the keys in a dialog's hints apart from what they do.
var keyStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))

// drawBox draws content in an accent-coloured rounded border width columns wide, with the hint lines at its foot.
func drawBox(title string, content []string, width int, hints []string) []string {
	return drawLabelledBox(focusStyle, title, "", content, width, hints)
}

// hintLines joins hints, two spaces apart, into as few lines as fit in width. A hint names its keys in braces,
// "{Esc} close", and they are drawn in keyStyle.
func hintLines(hints []string, width int) []string {
	var lines []string
	for _, h := range hints {
		h = styleKeys(h)
		if n := len(lines); n > 0 && ansi.StringWidth(lines[n-1]+"  "+h) <= width {
			lines[n-1] += "  " + h
		} else {
			lines = append(lines, h)
		}
	}
	return lines
}

// styleKeys draws the braced keys of a hint in keyStyle, dropping the braces.
func styleKeys(hint string) string {
	var b strings.Builder
	for {
		open := strings.IndexByte(hint, '{')
		end := strings.IndexByte(hint, '}')
		if open < 0 || end < open {
			b.WriteString(hint)
			return b.String()
		}
		b.WriteString(hint[:open] + keyStyle.Render(hint[open+1:end]))
		hint = hint[end+1:]
	}
}

// drawLabelledBox draws content in a rounded border of the given style, width columns wide, with label at the right
// of the bottom border. The hint lines sit inside the box under a divider, so they read as part of it whatever is
// drawn behind.
func drawLabelledBox(style lipgloss.Style, title, label string, content []string, width int, hints []string) []string {
	inner := width - 2
	// The title and the label sit between a corner and a border segment, so they get what is left in a narrow pane.
	title = ansi.Truncate(" "+title+" ", max(inner-1, 0), "…")
	box := []string{style.Render("╭─" + title + strings.Repeat("─", max(inner-1-ansi.StringWidth(title), 0)) + "╮")}
	row := func(l string) string {
		l = ansi.Truncate(l, max(width-4, 0), "")
		pad := max(width-4-ansi.StringWidth(l), 0)
		return style.Render("│") + " " + l + strings.Repeat(" ", pad) + " " + style.Render("│")
	}
	for _, l := range content {
		box = append(box, row(l))
	}
	if len(hints) > 0 {
		box = append(box, style.Render("├"+strings.Repeat("─", max(inner, 0))+"┤"))
		for _, h := range hints {
			box = append(box, row(h))
		}
	}
	if label != "" {
		label = ansi.Truncate(" "+label+" ", max(inner-1, 0), "…")
	}
	return append(box, style.Render("╰"+strings.Repeat("─", max(inner-1-ansi.StringWidth(label), 0))+label+"─╯"))
}

// overlay draws box over the middle of the screen lines, keeping the header and the footer. Lines it covers are
// replaced whole, which keeps the drawing simple and the box readable.
func overlay(lines []string, width int, box []string) []string {
	return place(lines, width, max((len(lines)-len(box))/2, 1), box)
}

// stack draws the boxes one under another from the line under the header, filling the space above the footer.
func stack(lines []string, width int, boxes ...[]string) []string {
	at := 1
	for _, box := range boxes {
		lines = place(lines, width, at, box)
		at += len(box)
	}
	return lines
}

// place draws box centred across the screen from line start, replacing the lines it covers but never the footer.
func place(lines []string, width, start int, box []string) []string {
	left := strings.Repeat(" ", max((width-ansi.StringWidth(box[0]))/2, 0))
	out := slices.Clone(lines)
	for i, l := range box {
		if start+i < len(out)-1 {
			out[start+i] = left + l
		}
	}
	return out
}
