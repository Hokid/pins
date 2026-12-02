# pins

Don't lose track of what matters while you work with a coding agent.

<table>
  <tr>
    <td width="50%"><img src="docs/assets/full-loop.gif" alt="An agent pins a question, an approval and a note into the pins TUI beside it; the user answers the question with a message and resolves the approval, and the agent replies to both"></td>
    <td width="50%"><img src="docs/assets/tui-tour.gif" alt="The pins TUI: pins arrive, a long pin opens in full, two pins are resolved together and restored, and the help opens with its guide to the screen"></td>
  </tr>
</table>

Your agent pins its questions, approvals and notes to a TUI in a separate terminal window or pane, where they stay
in view instead of scrolling away with the chat. There you resolve each pin once it's dealt with, or send the agent a
message back.

pins is built for Linux and macOS, and tested on Linux with Claude Code. Codex and Gemini CLI can use it too, but they
are untested and more limited: nothing tells the agent what you do in the TUI, so your messages and ticked checkboxes
don't reach it, and it learns which pins you resolved only when it checks the list. It's a young project, so expect
changes.

## Quick start

```sh
# Install pins (needs Go 1.27 or newer)
go install github.com/hokid/pins/cmd/pins@latest

# Set it up for your agent: claude, codex or gemini
pins install --agent claude
```

## Using pins with your agent

`pins install` gives your agent the pins skill: instructions that tell it when to pin and how. The skill does nothing
until you turn pins on in a conversation, in your own words:

| Ask your agent | What it does |
|---|---|
| "Use pins" | Creates a session and tells you its session ID |
| "Use pins in a split" | In tmux, also opens the TUI in a pane beside the chat |
| "Use pins session cymbal" | Pins into a session you already have open |
| "Pin that" | Pins what you point to, starting a session if there is none |
| "#3 is done" | Resolves pin #3, unless you already did in the TUI |

Open the session in another pane with `pins -s <id>`, unless the agent opened it for you. From then on, the agent pins
each question, approval and note as its own pin and cites its number in the chat, like **#3**. Resolve each pin in the
TUI once it's dealt with. Inside the TUI, press `?` for the keys and a guide to the screen; `pins help` lists every
command.

## Credits

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and [Glamour](https://github.com/charmbracelet/glamour).
Session IDs are drawn from the [EFF Short Wordlist 2](https://www.eff.org/dice) by the Electronic Frontier
Foundation, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
