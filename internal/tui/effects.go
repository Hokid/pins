package tui

import (
	"io"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/hokid/pins/internal/store"
)

// terminal is the real effects.
type terminal struct{}

// Copy sends OSC 52, which works over SSH, and also runs the system clipboard tool, which works in a local tmux
// whose set-clipboard option swallows OSC 52.
func (terminal) Copy(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		copyWithTool(text)
		return nil
	})
}

// Bell rings the terminal bell; a string, since tea.Raw prints ansi.BEL (an int) as "7".
func (terminal) Bell() tea.Cmd { return tea.Raw("\a") }

// clipboardTools are tried in order; the first that runs successfully wins.
var clipboardTools = [][]string{
	{"pbcopy"},
	{"wl-copy"},
	{"xclip", "-selection", "clipboard"},
}

func copyWithTool(text string) {
	for _, tool := range clipboardTools {
		path, err := exec.LookPath(tool[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(path, tool[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return
		}
	}
}

// Run opens the TUI on an existing session and returns when the human quits.
func Run(st *store.Store, sess Session, in io.Reader, out io.Writer, opts ...Option) error {
	m, err := newModel(st, sess, terminal{}, opts...)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out)).Run()
	return err
}
