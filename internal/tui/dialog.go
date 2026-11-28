package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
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
}

func (m *model) openMessageDialog(nums []int) tea.Cmd {
	width := min(max(m.width-4, 30), 72, m.width)
	area := textarea.New()
	area.ShowLineNumbers = false
	area.Prompt = ""
	// Enter sends, so a new line takes alt+enter, which also gets through a tmux without extended keys.
	area.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter"))
	area.DynamicHeight = true
	area.MinHeight = 3
	area.MaxHeight = 10
	area.SetWidth(width - 4)
	d := &messageDialog{nums: nums, area: area, width: width}
	m.dialog = d
	return d.area.Focus()
}

func (d *messageDialog) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	d.area, cmd = d.area.Update(msg)
	return cmd
}

func (d *messageDialog) onKey(m *model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.dialog = nil
		return nil
	case "enter":
		return m.sendMessage(d, false)
	case "ctrl+r":
		return m.sendMessage(d, true)
	}
	return d.update(msg)
}

// scrollBy does nothing: the text area grows with the message instead.
func (d *messageDialog) scrollBy(*model, int) {}

func (d *messageDialog) box(*model) []string {
	// Each group stays on one line; the two share a line when the dialog is wide enough.
	hints := hintLines([]string{"Enter send  ctrl+r send and resolve", "alt+enter new line  Esc cancel"}, d.width)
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
	m.dialog = nil
	clear(m.selected)
	if resolve {
		return m.resolve(text, d.nums...)
	}
	if err := m.recordMessage(d.nums, text); err != nil {
		return m.flashErr(err)
	}
	return m.flash("Message sent about " + pinList(d.nums))
}

// recordMessage records the user's message about pins nums for the session's watchers.
func (m *model) recordMessage(nums []int, text string) error {
	return m.sess.Record(store.Event{Kind: store.EventMessage, Nums: nums, Text: text})
}

// drawBox draws content in an accent-coloured rounded border width columns wide, with dim hint lines centred under it.
func drawBox(title string, content []string, width int, hints []string) []string {
	return drawLabelledBox(title, "", content, width, hints)
}

// hintLines joins hints, two spaces apart, into as few lines as fit in width.
func hintLines(hints []string, width int) []string {
	var lines []string
	for _, h := range hints {
		if n := len(lines); n > 0 && ansi.StringWidth(lines[n-1]+"  "+h) <= width {
			lines[n-1] += "  " + h
		} else {
			lines = append(lines, h)
		}
	}
	return lines
}

// drawLabelledBox is drawBox with label at the right of the bottom border.
func drawLabelledBox(title, label string, content []string, width int, hints []string) []string {
	inner := width - 2
	// The title and the label sit between a corner and a border segment, so they get what is left in a narrow pane.
	title = ansi.Truncate(" "+title+" ", max(inner-1, 0), "…")
	box := []string{focusStyle.Render("╭─" + title + strings.Repeat("─", max(inner-1-ansi.StringWidth(title), 0)) + "╮")}
	for _, l := range content {
		l = ansi.Truncate(l, max(width-4, 0), "")
		pad := max(width-4-ansi.StringWidth(l), 0)
		box = append(box, focusStyle.Render("│")+" "+l+strings.Repeat(" ", pad)+" "+focusStyle.Render("│"))
	}
	if label != "" {
		label = ansi.Truncate(" "+label+" ", max(inner-1, 0), "…")
	}
	box = append(box, focusStyle.Render("╰"+strings.Repeat("─", max(inner-1-ansi.StringWidth(label), 0))+label+"─╯"))
	for _, h := range hints {
		box = append(box, strings.Repeat(" ", max((width-ansi.StringWidth(h))/2, 0))+dimStyle.Render(h))
	}
	return box
}

// overlay draws box over the middle of the screen lines, keeping the header and the footer. Lines it covers are
// replaced whole, which keeps the drawing simple and the box readable.
func overlay(lines []string, width int, box []string) []string {
	left := strings.Repeat(" ", max((width-ansi.StringWidth(box[0]))/2, 0))
	start := max((len(lines)-len(box))/2, 1)
	out := slices.Clone(lines)
	for i, l := range box {
		if start+i < len(out)-1 {
			out[start+i] = left + l
		}
	}
	return out
}
